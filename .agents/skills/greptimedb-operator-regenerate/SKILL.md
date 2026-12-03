---
name: greptimedb-operator-regenerate
description: Regenerate all tool-generated artifacts (CRDs, deepcopy, typed clients, API reference docs, manifests bundle) after changing the API types in apis/v1alpha1, and run the CI generation checks. Use when you have edited Go API types, kubebuilder markers, or when a CI generation check fails.
---

# GreptimeDB Operator Regenerate Generated Files

After any change to `apis/v1alpha1/` (struct fields, `+kubebuilder:` markers,
comments that feed the API reference), regenerate every generated artifact and
commit them with the change. See `.agents/generated-files.md` for what each
target produces.

## 1. Regenerate all four outputs

```bash
make manifests          # config/crd/resources/*.yaml + manifests/{crds,bundle}.yaml
make generate           # apis/v1alpha1/zz_generated.deepcopy.go
make generate-client    # pkg/client/{clientset,informers,listers}
make api-docs           # docs/api-references/docs.md
```

`make manifests` and `make generate` require the pinned tools
(`controller-gen`, `kustomize`) in `bin/`; `make generate-client` uses the
code-generator tools; `make api-docs` uses `crd-ref-docs`. The Makefile
installs them on first use.

## 2. Review the diff

```bash
git diff --stat
git diff -- config/crd apis/v1alpha1/zz_generated.deepcopy.go pkg/client docs/api-references manifests
```

- The CRD diff should only reflect the intended API change.
- A large, unrelated diff usually means the tool version drifted from the
  pinned `Makefile` version (e.g. an old `controller-gen` or `kustomize` in
  `bin/`). Reinstall the tool at the pinned version and regenerate.

## 3. Run the same checks CI runs

Stage or commit the intended changes first and leave no unrelated unstaged
extras: `check-client-generation` and `check-api-docs` use an unscoped
`git diff --quiet`, so they fail on any unstaged file — the API source edit and
its regenerated outputs alike — unless everything is already staged. CI runs
from a clean commit for the same reason.

```bash
git add apis/v1alpha1 config manifests pkg/client docs/api-references
make check-code-generation
make check-client-generation
make check-api-docs
```

Each regenerates its target and fails on any remaining diff. Run them until all
three are clean; a newly appearing unstaged diff then means the generators are
out of date, not the edit you just made.

## 4. Commit everything together

The API change and its generated files belong in one commit; a separate
"regenerate" commit is fine only when the previous commit forgot them.
