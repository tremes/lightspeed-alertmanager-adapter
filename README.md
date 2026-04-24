# Lightspeed AlertManager Adapter

A webhook receiver that bridges OpenShift AlertManager alerts to OpenShift Lightspeed for automated analysis and remediation.

The adapter listens for AlertManager webhook payloads and creates `LightspeedProposal` custom resources that trigger Lightspeed workflows to analyze and remediate alerts.

## Prerequisites

- OpenShift cluster with `oc` CLI configured
- `podman` (or `docker`)
- `kustomize`
- Access to a container image registry

## Quick Start

Build, push, deploy, and configure AlertManager in one step:

```bash
make install ADAPTER_IMG=quay.io/<your-namespace>/lightspeed-alertmanager-adapter:latest
```

## Makefile Targets

| Target | Description |
|--------|-------------|
| `build` | Compile the Go binary to `bin/alertmanager-adapter` |
| `image-build` | Build the container image |
| `image-push` | Push the container image to a registry |
| `deploy` | Deploy to OpenShift, wait for rollout, and configure AlertManager |
| `undeploy` | Remove AlertManager configuration and delete all resources |
| `install` | Full install: `image-build` + `image-push` + `deploy` |
| `uninstall` | Full uninstall: `undeploy` |

## Configuration

Override these variables when calling `make`:

| Variable | Default | Description |
|----------|---------|-------------|
| `ADAPTER_IMG` | `lightspeed-alertmanager-adapter:latest` | Container image reference |
| `NAMESPACE` | `openshift-lightspeed` | Target namespace for deployment |
| `CONTAINER_ENGINE` | `podman` | Container engine (`podman` or `docker`) |

Example:

```bash
make install \
  ADAPTER_IMG=quay.io/myuser/lightspeed-alertmanager-adapter:latest \
  NAMESPACE=my-namespace \
  CONTAINER_ENGINE=docker
```

## Uninstall

```bash
make uninstall
```
