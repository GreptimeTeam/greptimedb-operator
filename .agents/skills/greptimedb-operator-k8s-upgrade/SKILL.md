---
name: greptimedb-operator-k8s-upgrade
description: Bump the Kubernetes API dependencies (k8s.io/* and sigs.k8s.io/controller-runtime) plus the Makefile tool versions (controller-gen, setup-envtest, kustomize, envtest/kind), migrate the code for controller-runtime API changes, regenerate CRDs/deepcopy/clients/api docs, and verify build/vet/lint/tests. Use when asked to upgrade the operator's Kubernetes version.
---

# GreptimeDB Operator Kubernetes Version Upgrade

Upgrade the operator from one Kubernetes minor version to another. The main
work is: pick a consistent dependency set, apply the controller-runtime code
migrations, bump the pinned tools, regenerate, and run the full checks.

## 1. Pick consistent versions

Kubernetes client libraries (`k8s.io/api`, `k8s.io/apimachinery`,
`k8s.io/client-go`, `k8s.io/apiextensions-apiserver`, `k8s.io/code-generator`,
`k8s.io/metrics`) all share one patch series. `controller-runtime` and
`controller-gen` each track a Kubernetes minor independently.

Known pairs (verify against each module's `go.mod`, which pins `k8s.io/api`):

| k8s | controller-runtime | controller-gen |
|-----|--------------------|----------------|
| 1.32 | v0.20.x | v0.17.x |
| 1.35 | v0.23.x | v0.20.x |

Confirm with:

```bash
curl -s https://proxy.golang.org/sigs.k8s.io/controller-runtime/@v/<v>.mod | grep 'k8s.io/api '
curl -s https://proxy.golang.org/sigs.k8s.io/controller-tools/@v/<v>.mod | grep 'k8s.io/api '
```

Also decide the `setup-envtest` branch (`release-0.<minor>` matching
controller-runtime) and the envtest / kind node versions. **envtest only
publishes the `.0` release** for most minors (check with `bin/setup-envtest
list`), while `kindest/node` ships later patch releases — keep the two separate
in the Makefile (`KUBERNETES_VERSION` for envtest, `E2E_KUBERNETES_VERSION` for
kind) when they diverge.

## 2. Bump Go dependencies

```bash
go get \
  k8s.io/api@vX.Y.Z \
  k8s.io/apiextensions-apiserver@vX.Y.Z \
  k8s.io/apimachinery@vX.Y.Z \
  k8s.io/client-go@vX.Y.Z \
  k8s.io/code-generator@vX.Y.Z \
  k8s.io/metrics@vX.Y.Z
go get sigs.k8s.io/controller-runtime@vX.Y.Z
go mod tidy
```

`go mod tidy` also moves transitive deps such as `go.etcd.io/etcd/client/v3`.

## 3. Fix compilation / migrations

`go build ./...` surfaces the controller-runtime breaking changes. The usual
ones per major jump:

- **Webhooks** move to the generic `admission.Validator[T]` /
  `admission.Defaulter[T]` API: `ctrl.NewWebhookManagedBy(mgr, obj)` (no
  `.For`), register with `.WithValidator(r)` / `.WithDefaulter(r)`, and the
  methods take the concrete type (`ValidateCreate(ctx, obj *T)`), not
  `runtime.Object`. See `apis/v1alpha1/*_webhook.go`.
- **`client.Client.Apply` ambiguity**: newer client-go adds a server-side
  `Apply` method to `client.Client`. Deployers that embed both
  `client.Client` and `deployer.DefaultDeployer` become ambiguous; add an
  explicit forwarding method on the deployer:
  `func (d *X) Apply(ctx, obj, objects) error { return d.DefaultDeployer.Apply(ctx, obj, objects) }`.
- **Event recorder**: `mgr.GetEventRecorderFor` is deprecated; switch to
  `mgr.GetEventRecorder` and the `events.EventRecorder.Eventf(regarding,
  related, eventtype, reason, action, note, ...)` signature (see the
  `controllers/*/controller.go` `Recorder` field and call sites).
- **etcd client mock**: a client/v3 bump adds `Maintenance` methods (e.g.
  `SnapshotWithVersion`, `Downgrade`); update the test mocks to keep the
  interface assertion compiling.

## 4. Bump Makefile tool versions

Update in `Makefile`:

- `KUBERNETES_VERSION` — envtest (`.0` only for most minors).
- `E2E_KUBERNETES_VERSION` — `kindest/node` (latest available patch).
- `CONTROLLER_TOOLS_VERSION` — controller-gen (from the table above).
- `SETUP_ENVTEST_VERSION` — `release-0.<minor>` matching controller-runtime.
- Optionally `KUSTOMIZE_VERSION` (renders manifests; upgrading is optional but
  pin the same version everywhere).

Reinstall the changed tools locally (the Makefile only installs when the binary
is missing):

```bash
GOBIN="$(pwd)/bin" go install sigs.k8s.io/controller-tools/cmd/controller-gen@vX.Y.Z
GOBIN="$(pwd)/bin" go install sigs.k8s.io/controller-runtime/tools/setup-envtest@release-0.<minor>
```

## 5. Regenerate

```bash
make manifests generate generate-client api-docs
```

Commit the regenerated CRDs, deepcopy, clients, and API docs together with the
upgrade.

## 6. Verify

```bash
go build ./...
go vet ./...
./bin/golangci-lint run ./...            # or make lint
make test                                # includes envtest-based controller tests
```

`make test` downloads the envtest binaries for `KUBERNETES_VERSION` on first
run. The e2e job (`make e2e`) additionally creates a kind cluster at
`E2E_KUBERNETES_VERSION` — run it locally or rely on CI.
