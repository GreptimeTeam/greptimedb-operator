# Generated Files — Do Not Hand-Edit

These artifacts are produced by tooling. Editing them by hand is almost always
wrong: your change is either overwritten on regeneration or causes CI to fail
(`make check-code-generation`, `check-client-generation`, `check-api-docs`).
When the underlying source changes, regenerate them with the listed command.

## CRD manifests — `config/crd/resources/*.yaml` and `manifests/{crds,bundle}.yaml`

Generated from the Go API types by `controller-gen`, then rendered through
`kustomize`. **Never edit these by hand.** Change the types in
`apis/v1alpha1/` (struct fields and `+kubebuilder:` markers), then:

```bash
make manifests
```

This rewrites `config/crd/resources/greptime.io_*.yaml` and
`manifests/crds.yaml` / `manifests/bundle.yaml`.

## DeepCopy methods — `apis/v1alpha1/zz_generated.deepcopy.go`

Generated from the API types by `controller-gen`.

```bash
make generate
```

## Typed clients — `pkg/client/{clientset,informers,listers}/...`

Generated from the API types by the `k8s.io/code-generator` tools (via
`hack/client/generate-client.sh`).

```bash
make generate-client
```

## API reference docs — `docs/api-references/docs.md`

Generated from the API types by `crd-ref-docs` (config in
`docs/api-references/config.yaml`).

```bash
make api-docs
```

## Note

`make test` and `make build` already depend on `manifests generate`, so they
regenerate CRDs and deepcopy before compiling. The client generation and API
reference docs are **not** part of those dependencies — regenerate them
explicitly after any API type change.
