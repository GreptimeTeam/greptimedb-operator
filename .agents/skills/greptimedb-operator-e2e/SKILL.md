---
name: greptimedb-operator-e2e
description: >-
  Run or debug the GreptimeDB Operator end-to-end tests: create the kind
  cluster and dependencies via make e2e / tests/e2e/setup/create-cluster.sh,
  run a focused ginkgo spec, and diagnose failures with the diagnostic script
  and cluster logs. Use when asked to run e2e tests or investigate an e2e
  failure.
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
| `E2E_KUBERNETES_VERSION` | `1.35.8` | `kindest/node` image version |
| `E2E_TIMEOUT` | `20m` | `go test` timeout |

`KUBERNETES_VERSION` (`1.35.0`) is for envtest only (envtest publishes just the
`.0` release), while `E2E_KUBERNETES_VERSION` drives the kind cluster.
`tests/e2e/setup/create-cluster.sh` defaults to `v1.35.8` when invoked
directly. The GreptimeDB image is hardcoded as `GREPTIMEDB_IMAGE` inside
`create-cluster.sh`; edit that file to change it.

## 3. Reuse an existing cluster and run only one spec

When the cluster is already up (the slow part is the setup), run the ginkgo
suite directly with a focus regex:

```bash
go test -v ./tests/e2e/... -ginkgo.focus 'drain (scatter|rotate) rolling upgrade'
```

List the top-level specs with `-ginkgo.dry-run -ginkgo.v` and check the spec
name before writing a focus regex (a focus of just `drain rolling upgrade`
matches nothing — the policy sits between `drain` and `rolling`).

The suite's Go client reads `~/.kube/config`, but its `CleanEtcdData` and
`PortForward` helpers shell out to `kubectl` without `--kubeconfig`, so they
honor `$KUBECONFIG`. Export it and assert the context before `go test` in the
same shell, so every `kubectl` call targets the kind cluster:

```bash
export KUBECONFIG="$HOME/.kube/config"
[ "$(kubectl config current-context)" = "kind-${E2E_CLUSTER_NAME:-greptimedb-operator-e2e}" ] || exit 1

go test -v ./tests/e2e/... -ginkgo.focus 'drain (scatter|rotate) rolling upgrade'
```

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
deployment. Run these commands in a shell with
`export KUBECONFIG="$HOME/.kube/config"` set (see section 3). Stop the deployed
operator first so two controllers don't reconcile the same objects:

```bash
kubectl scale deployment/greptimedb-operator -n greptimedb-admin --replicas=0
kubectl rollout status deployment/greptimedb-operator -n greptimedb-admin --timeout=60s
```

Then, in separate terminals, run the host operator and port-forward the metasrv
so drain calls reach it:

```bash
GREPTIMEDB_META_HTTP_SERVICE_URL=http://127.0.0.1:4000 make run
kubectl port-forward -n default svc/<cluster>-meta 4000:4000
```

Stop `make run` before `make test` (both bind `:8080` / `:9494`), then restore
the in-cluster operator:

```bash
kubectl scale deployment/greptimedb-operator -n greptimedb-admin --replicas=1
```
