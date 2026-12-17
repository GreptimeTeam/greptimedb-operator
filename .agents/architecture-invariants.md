# Architecture Invariants

Repo-wide rules that are easy to violate and expensive to get wrong. They are
**not** general best practices — each one is specific to this operator and is
not caught by `go vet` or the unit tests alone.

Paths below are relative to the repo root.

## 1. CRD fields are a persisted, compatibility-sensitive contract

`spec` and `status` fields of the `GreptimeDBCluster` / `GreptimeDBStandalone`
types (in `apis/v1alpha1/`) are stored in etcd and read by every released
operator. An old operator may read objects written by a new one and vice versa.

- Keep existing JSON field names, types, and `omitempty` semantics stable.
- Add new fields as optional (pointer / `+optional` / `omitempty`); never
  silently change the meaning of an existing field.
- Run `make manifests generate generate-client api-docs` after any type change
  and commit the regenerated files together with the change.

## 2. Status updates go through `UpdateStatus`, never through a plain Update

`controllers/greptimedbcluster/deployers/common.go` provides `UpdateStatus`,
which reads-modifies-writes the `status` subresource with `RetryOnConflict`.
Status mutations that bypass it can stomp concurrent reconciles or touch fields
owned by another component. Use `UpdateStatus` for `status.datanode.*`,
`status.meta.*`, `status.clusterPhase`, and any `status` write.

## 3. Every deployer implements the same lifecycle contract

`pkg/deployer/deployer.go` defines the `Deployer` interface:

```go
Sync(ctx, crdObject, operator) error
Generate(crdObject) ([]client.Object, error)
Apply(ctx, crdObject, objects) error
CleanUp(ctx, crdObject) error
CheckAndUpdateStatus(ctx, crdObject) (bool, error)
PreSyncHooks() []Hook
PostSyncHooks() []Hook
```

`Sync` is the entry point; `Generate` produces the desired objects; `Apply`
reconciles them. A deployer that returns `deployer.ErrSyncNotReady` or
`deployer.ErrMigrateInProgress` is telling the controller to requeue without
marking the cluster `Error` — preserve those semantics when adding new
deployers or error paths.

## 4. Component resources share one naming scheme

Resource names are built with `common.ResourceName(clusterName, roleKind,
extraNames...)`, producing `<cluster>-<kind>` (and `<cluster>-<kind>-<name>` for
named components / datanode groups). PVCs are selected by the
`app.greptime.io/component` label carrying that same name. Don't hand-roll
names or labels — a mismatch between the generated name and the label breaks
`Apply`, `CleanUp`, and migrate tracking.

## 5. Migrate and rolling upgrade move one node at a time

The datanode migrate flow (scatter / rotate) migrates leader regions off exactly
one node before restarting that pod, so metasrv always has a schedulable
target. `status.datanode.migrateRegion` and `status.datanode.migrating` are the
persisted progress: the region-migration phase and per-node migrate procedure IDs
are the keys that make a reconcile idempotent. Changing how those keys are
computed (e.g. re-bucketing the rotate temp-group stages) silently re-triggers
work on upgrade — keep the keys stable or migrate them explicitly.

## 6. Generated code and manifests are not hand-edited

See [`generated-files.md`](generated-files.md). If a regeneration produces a
diff you did not expect, investigate the tool version (the `Makefile` pins
`controller-gen`, `kustomize`, `setup-envtest`, `crd-ref-docs`, `golangci-lint`)
before reverting the output.
