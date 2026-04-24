package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	corev1 "k8s.io/api/core/v1"
	//olsv1alpha1 "github.com/openshift/lightspeed-operator/api/v1alpha1"
)

type alertmanagerPayload struct {
	Status string  `json:"status"`
	Alerts []alert `json:"alerts"`
}

type alert struct {
	Status      string            `json:"status"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	StartsAt    string            `json:"startsAt"`
	Fingerprint string            `json:"fingerprint"`
}

func (a alert) name() string      { return a.Labels["alertname"] }
func (a alert) severity() string  { return a.Labels["severity"] }
func (a alert) namespace() string { return a.Labels["namespace"] }

type handler struct {
	client            client.Client
	namespace         string
	defaultWorkflow   string
	gitopsWorkflow    string
	gitopsAnnotation  string
	workflowOverrides map[string]string
	alertmanagerURL   string
	consoleURL        string
	logger            *slog.Logger
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	var payload alertmanagerPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	created := 0
	for _, a := range payload.Alerts {
		if a.Status != "firing" {
			continue
		}

		h.logger.Info("received alert data", "alert", a)
		dedupKey := dedupLabel(a.name(), a.namespace())
		if h.hasActiveProposal(ctx, dedupKey) {
			h.logger.Info("skipped: active proposal exists", "alert", a.name(), "dedup", dedupKey)
			continue
		}

		if err := h.createProposal(ctx, a, dedupKey); err != nil {
			h.logger.Error("failed to create proposal", "alert", a.name(), "error", err)
			continue
		}
		created++
	}

	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, `{"created": %d}`, created)
}

func (h *handler) createProposal(ctx context.Context, a alert, dedupKey string) error {
	//workflow := h.selectWorkflow(ctx, a.namespace(), a.name())

	var b strings.Builder
	fmt.Fprintf(&b, "Alert: %s (severity: %s)\n", a.name(), a.severity())
	if a.namespace() != "" {
		fmt.Fprintf(&b, "Namespace: %s\n", a.namespace())
	}
	if pod := a.Labels["pod"]; pod != "" {
		fmt.Fprintf(&b, "Pod: %s\n", pod)
	}
	if container := a.Labels["container"]; container != "" {
		fmt.Fprintf(&b, "Container: %s\n", container)
	}
	if desc := a.Annotations["description"]; desc != "" {
		fmt.Fprintf(&b, "Description: %s\n", desc)
	} else if summary := a.Annotations["summary"]; summary != "" {
		fmt.Fprintf(&b, "Summary: %s\n", summary)
	}
	if runbook := a.Annotations["runbook_url"]; runbook != "" {
		fmt.Fprintf(&b, "Runbook: %s\n", runbook)
	}

	sourceURL := ""
	if h.consoleURL != "" {
		sourceURL = fmt.Sprintf("%s/monitoring/alerts?alertname=%s", h.consoleURL, a.name())
	} else if h.alertmanagerURL != "" {
		sourceURL = h.alertmanagerURL + "/#/alerts"
	}

	/* 	proposal := &olsv1alpha1.LightspeedProposal{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: fmt.Sprintf("alert-%s-", sanitize(a.name())),
			Namespace:    h.namespace,
			Labels: map[string]string{
				"ols.openshift.io/source":    "alertmanager",
				"ols.openshift.io/alertname": sanitize(a.name()),
				"ols.openshift.io/dedup-key": dedupKey,
			},
		},
		Spec: olsv1alpha1.LightspeedProposalSpec{
			Workflow: workflow,
			Request:  b.String(),
		},
	} */

	annotations := map[string]string{}
	if sourceURL != "" {
		annotations["ols.openshift.io/source-url"] = sourceURL
		annotations["ols.openshift.io/source-name"] = "View alert in Console"
	}
	if pool := a.Labels["pool"]; pool != "" {
		annotations["ols.openshift.io/target-resource"] = "machineconfigpool/" + pool
	}
	/* 	if len(annotations) > 0 {
	   		proposal.Annotations = annotations
	   	}

	   	if a.namespace() != "" {
	   		proposal.Spec.TargetNamespaces = []string{a.namespace()}
	   	}

	   	if err := h.client.Create(ctx, proposal); err != nil {
	   		return err
	   	}

	   	proposal.Status.Phase = olsv1alpha1.ProposalPhasePending
	   	if err := h.client.Status().Update(ctx, proposal); err != nil {
	   		h.logger.Warn("created proposal but failed to set Pending phase", "proposal", proposal.Name, "error", err)
	   	}

	   	if pool := a.Labels["pool"]; pool != "" {
	   		h.annotateTargetResource(ctx, "machineconfigpool", pool, proposal.Name)
	   	}

	   	h.logger.Info("created proposal", "proposal", proposal.Name, "alert", a.name(), "workflow", workflow) */
	return nil
}

func (h *handler) annotateTargetResource(ctx context.Context, kind, name, proposalName string) {
	var obj unstructured.Unstructured
	obj.SetGroupVersionKind(gvrForKind(kind))
	obj.SetName(name)

	patch := map[string]interface{}{
		"metadata": map[string]interface{}{
			"annotations": map[string]interface{}{
				"lightspeed.openshift.io/status":       "investigating",
				"lightspeed.openshift.io/proposal-ref": h.namespace + "/" + proposalName,
			},
		},
	}
	patchBytes, _ := json.Marshal(patch)
	if err := h.client.Patch(ctx, &obj, client.RawPatch(types.MergePatchType, patchBytes)); err != nil {
		h.logger.Warn("failed to annotate target resource", "kind", kind, "name", name, "error", err)
	} else {
		h.logger.Info("annotated target resource", "kind", kind, "name", name)
	}
}

func gvrForKind(kind string) schema.GroupVersionKind {
	switch kind {
	case "machineconfigpool":
		return schema.GroupVersionKind{Group: "machineconfiguration.openshift.io", Version: "v1", Kind: "MachineConfigPool"}
	default:
		return schema.GroupVersionKind{Version: "v1", Kind: kind}
	}
}

func (h *handler) selectWorkflow(ctx context.Context, namespace string, alertname string) string {
	if wf, ok := h.workflowOverrides[alertname]; ok {
		return wf
	}

	if namespace == "" || h.gitopsAnnotation == "" {
		return h.defaultWorkflow
	}

	ns := &corev1.Namespace{}
	if err := h.client.Get(ctx, types.NamespacedName{Name: namespace}, ns); err != nil {
		return h.defaultWorkflow
	}

	for key := range ns.Labels {
		if key == h.gitopsAnnotation {
			return h.gitopsWorkflow
		}
	}
	for key := range ns.Annotations {
		if key == h.gitopsAnnotation {
			return h.gitopsWorkflow
		}
	}

	return h.defaultWorkflow
}

// Dedup by alertname+namespace only — AlertManager sends multiple alerts per
// pod/label combination for the same underlying issue.
func dedupLabel(alertname, namespace string) string {
	key := fmt.Sprintf("%s/%s", alertname, namespace)
	h := sha256.Sum256([]byte(key))
	return fmt.Sprintf("%x", h[:8])
}

func (h *handler) hasActiveProposal(ctx context.Context, dedupKey string) bool {
	/* 	var proposals olsv1alpha1.LightspeedProposalList
	   	if err := h.client.List(ctx, &proposals,
	   		client.InNamespace(h.namespace),
	   		client.MatchingLabels{"ols.openshift.io/dedup-key": dedupKey},
	   	); err != nil {
	   		h.logger.Warn("dedup check failed", "error", err)
	   		return false
	   	}

	   	for _, p := range proposals.Items {
	   		switch p.Status.Phase {
	   		case olsv1alpha1.ProposalPhaseCompleted,
	   			olsv1alpha1.ProposalPhaseFailed,
	   			olsv1alpha1.ProposalPhaseDenied,
	   			olsv1alpha1.ProposalPhaseEscalated:
	   			continue
	   		default:
	   			return true
	   		}
	   	} */
	return false
}

func sanitize(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '.' {
			b.WriteRune(c)
		} else if c == ' ' || c == '_' {
			b.WriteRune('-')
		}
	}
	s = b.String()
	s = strings.Trim(s, "-.")
	if len(s) > 50 {
		s = s[:50]
	}
	return s
}

func (h *handler) watchProposals(ctx context.Context) {
	/*
		 	seen := make(map[string]bool)
			for {
				select {
				case <-ctx.Done():
					return
				case <-time.After(15 * time.Second):
				}

				if len(seen) > 100 {
					seen = make(map[string]bool)
				}

				var proposals olsv1alpha1.LightspeedProposalList
				if err := h.client.List(ctx, &proposals,
					client.InNamespace(h.namespace),
					client.MatchingLabels{"ols.openshift.io/source": "alertmanager"},
				); err != nil {
					continue
				}

				for i := range proposals.Items {
					p := &proposals.Items[i]
					if seen[p.Name] {
						continue
					}
					if p.Status.Phase != olsv1alpha1.ProposalPhaseProposed &&
						p.Status.Phase != olsv1alpha1.ProposalPhaseCompleted {
						continue
					}

					target := p.Annotations["ols.openshift.io/target-resource"]
					if target == "" {
						seen[p.Name] = true
						continue
					}

					parts := strings.SplitN(target, "/", 2)
					if len(parts) != 2 {
						seen[p.Name] = true
						continue
					}
					kind, name := parts[0], parts[1]

					diagnosis := "Analysis complete — see proposal for details"
					proposal := ""
					if len(p.Status.Steps.Analysis.Options) > 0 {
						opt := p.Status.Steps.Analysis.Options[0]
						diagnosis = opt.Diagnosis.RootCause
						proposal = opt.Proposal.Description
					}

					var obj unstructured.Unstructured
					obj.SetGroupVersionKind(gvrForKind(kind))
					obj.SetName(name)

					patch := map[string]interface{}{
						"metadata": map[string]interface{}{
							"annotations": map[string]interface{}{
								"lightspeed.openshift.io/status":    "proposed",
								"lightspeed.openshift.io/diagnosis": diagnosis,
								"lightspeed.openshift.io/proposal":  proposal,
							},
						},
					}
					patchBytes, _ := json.Marshal(patch)
					if err := h.client.Patch(ctx, &obj, client.RawPatch(types.MergePatchType, patchBytes)); err != nil {
						h.logger.Warn("failed to update target annotation", "kind", kind, "name", name, "error", err)
					} else {
						h.logger.Info("updated target annotations with diagnosis", "kind", kind, "name", name)
					}
					seen[p.Name] = true
				}
			}
	*/
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}

func readyz(c client.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var ns corev1.NamespaceList
		if err := c.List(r.Context(), &ns, client.Limit(1)); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	}
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	//	_ = olsv1alpha1.AddToScheme(scheme)

	cfg, err := config.GetConfig()
	if err != nil {
		logger.Error("failed to get kubeconfig", "error", err)
		os.Exit(1)
	}

	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		logger.Error("failed to create client", "error", err)
		os.Exit(1)
	}

	namespace := envOrDefault("NAMESPACE", "openshift-lightspeed")
	port := envOrDefault("PORT", "9095")

	overrides := make(map[string]string)
	if v := os.Getenv("WORKFLOW_OVERRIDES"); v != "" {
		for _, pair := range strings.Split(v, ",") {
			parts := strings.SplitN(pair, "=", 2)
			if len(parts) == 2 {
				overrides[parts[0]] = parts[1]
			}
		}
	}

	h := &handler{
		client:            c,
		namespace:         namespace,
		defaultWorkflow:   envOrDefault("DEFAULT_WORKFLOW", "alertmanager-remediation"),
		gitopsWorkflow:    envOrDefault("GITOPS_WORKFLOW", "gitops-remediation"),
		gitopsAnnotation:  envOrDefault("GITOPS_ANNOTATION", "argocd.argoproj.io/managed-by"),
		workflowOverrides: overrides,
		alertmanagerURL:   os.Getenv("ALERTMANAGER_URL"),
		consoleURL:        os.Getenv("CONSOLE_URL"),
		logger:            logger,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	go h.watchProposals(ctx)

	mux := http.NewServeMux()
	mux.Handle("/api/v1/alerts", h)
	mux.HandleFunc("/healthz", healthz)
	mux.HandleFunc("/readyz", readyz(c))

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		<-ctx.Done()
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	logger.Info("starting alertmanager adapter", "port", port, "namespace", namespace)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("server error", "error", err)
		os.Exit(1)
	}
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
