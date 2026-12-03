---
name: greptimedb-operator-e2e
description: Run or debug the GreptimeDB Operator end-to-end tests: create the kind cluster and dependencies via make e2e / tests/e2e/setup/create-cluster.sh, run a focused ginkgo spec, and diagnose failures with the diagnostic script and cluster logs. Use when asked to run e2e tests or investigate an e2e failure.
---

# GreptimeDB Operator E2E Tests

E2E tests live in `tests/e2e/` and run as a ginkgo suite against a real kind
cluster, exercising the operator from a user's perspective (create a
`GreptimeDBCluster`, wait for `Running`, query through the frontend, delete).

## 1. Run the full suite

```bash
make e2e
```

This first runs `create-e2e-cluster` (`tests/e2e/setup/create-cluster.sh`), which:

1. starts a local Docker registry and builds/pushes the operator + initializer images,
2. creates a `kind` cluster (`kindest/node:v${E2E_KUBERNETES_VERSION}`) with a
   local registry mirror and dual-stack networking,
3. deploys the operator plus the dependencies it needs (etcd, postgresql,
   mysql, kafka, rustfs),
4. waits for everything to be Ready and creates the rustfs bucket.

Then it runs `go test -timeout ${E2E_TIMEOUT} -v ./tests/e2e/...`.

Prerequisites on the control node: `docker`, `kind`, `kubectl`, `helm`.

## 2. Useful env vars

| Var | Default | Meaning |
|-----|---------|---------|
| `E2E_CLUSTER_NAME` | `greptimedb-operator-e2e` | kind cluster name |
| `E2E_KUBERNETES_VERSION` | Makefile default | `kindest/node` image version |
| `E2E_TIMEOUT` | `20m` | `go test` timeout |
| `GREPTIMEDB_IMAGE` | in `create-cluster.sh` | greptimedb image the tests deploy |

## 3. Reuse an existing cluster and run only one spec

When the cluster is already up (the slow part is the setup), run the ginkgo
suite directly with a focus regex:

```bash
go test -v ./tests/e2e/... -ginkgo.focus 'drain rolling upgrade'
```

List the top-level specs with `-ginkgo.dry-run -ginkgo.v`. The suite connects
to the current kubeconfig context, so make sure `kubectl` points at the kind
cluster (`kubectl config current-context` should be `kind-<cluster>`).

## 4. Diagnose a failure

- The workflow / local run runs `tests/e2e/setup/diagnostic-cluster.sh` on
  failure; run it manually to dump cluster info.
- Setup-phase failures (before any ginkgo spec) are usually in
  `create-cluster.sh`'s `wait_all_service_ready` step — the log says which pod
  timed out (e.g. a Kafka broker). Check that pod:
  ```bash
  kubectl get pod -n <ns> -l <selector> -o wide
  kubectl logs -n <ns> <pod>
  ```
- Test-phase failures print the failing ginkgo spec and the cluster/namespace.
  Inspect the operator and the `GreptimeDBCluster` status:
  ```bash
  kubectl get gtc -A
  kubectl logs -n greptimedb-admin deployment/greptimedb-operator
  kubectl describe gtc <name> -n default
  ```
- Flaky dependency (Kafka/etcd/rustfs not Ready in time) is usually an infra
  timeout, not a code change: re-run `gh run rerun --failed` in CI rather than
  changing code.

## 5. Local operator against an existing cluster

For fast iteration, run the operator from the host instead of the in-cluster
deployment, and port-forward the metasrv so drain calls reach it:

```bash
GREPTIMEDB_META_HTTP_SERVICE_URL=http://127.0.0.1:4000 make run
kubectl port-forward -n default svc/<cluster>-meta 4000:4000
```

Stop `make run` before `make test` (both bind `:8080` / `:9494`).
