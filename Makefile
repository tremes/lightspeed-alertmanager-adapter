ADAPTER_IMG ?= lightspeed-alertmanager-adapter:latest
NAMESPACE ?= openshift-lightspeed
CONTAINER_ENGINE ?= podman

.PHONY: build
build:
	CGO_ENABLED=0 go build -o bin/alertmanager-adapter .

.PHONY: image-build
image-build:
	$(CONTAINER_ENGINE) build --platform linux/amd64 -t $(ADAPTER_IMG) -f Containerfile .

.PHONY: image-push
image-push:
	$(CONTAINER_ENGINE) push $(ADAPTER_IMG)

.PHONY: deploy
deploy:
	cd deploy/overlays/openshift && kustomize edit set image "lightspeed-alertmanager-adapter=$(ADAPTER_IMG)"
	oc apply -k deploy/overlays/openshift
	oc rollout status deployment/lightspeed-alertmanager-adapter -n $(NAMESPACE) --timeout=120s
	@CONSOLE_URL="https://$$(oc get route console -n openshift-console -o jsonpath='{.spec.host}' 2>/dev/null || echo '')"; \
	if [ -n "$$CONSOLE_URL" ] && [ "$$CONSOLE_URL" != "https://" ]; then \
		oc set env deployment/lightspeed-alertmanager-adapter -n $(NAMESPACE) CONSOLE_URL="$$CONSOLE_URL"; \
	fi
	NAMESPACE=$(NAMESPACE) bash hack/configure-alertmanager.sh

.PHONY: undeploy
undeploy:
	NAMESPACE=$(NAMESPACE) bash hack/unconfigure-alertmanager.sh
	oc delete -k deploy/overlays/openshift --ignore-not-found

.PHONY: install
install: image-build image-push deploy
	@echo "Installation complete."

.PHONY: uninstall
uninstall: undeploy
	@echo "Uninstallation complete."
