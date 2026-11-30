# Upstream duplication guard (HFL-933)

The invariant is that each extension must cover functionality upstream does not, or have an explicit migration plan. The guard is separate from the release-based coverage figures: it fetches the **unpatched main commit** named by `UPSTREAM.md`, not the nearest release.

Run `task coverage:guard` (or `hack/coverage/run.sh --guard`). The command writes a CSV inventory to stdout and exits nonzero on unresolved findings. To refresh the audit: `hack/coverage/run.sh --guard > docs/coverage/gap-audit.csv`. A nonzero exit is expected until the initial audit is resolved.

Declarations in `hack/coverage/gaps.yaml` are a list, keyed by kind and canonical API resource ID. The first reviewed declaration is:

```yaml
- kind: ComputeServiceAttachmentFields
  resource: compute.googleapis.com/ServiceAttachment
  classification: field-gap
  fields:
    - reconcileConnections
    - propagatedConnectionLimit
```

The fields are cloud attribute paths as emitted in the audit, not CRD property paths. Field gaps must be present in the extension's mapped schema and absent from upstream's mapped schema. Whole-object replacements additionally require `justification` describing why separate ownership is necessary. Stability gaps require exclusively alpha upstream kinds. Retiring declarations require `migration` documenting the migration. Resource gaps can be inferred without a declaration; explicitly declaring one additionally detects a subsequent upstream match as a retirement candidate. Stale declarations are rejected.

## Initial audit

On the pin `cfc94312852c056b52ee86bc2d30efdf0a8166db`, the first audit records 203 kind/resource rows: 62 inferred resource gaps, 114 undeclared overlaps, one verified field gap, 4 duplicate candidates, and 22 unmapped kinds. These are per-kind mapping rows, not the release coverage report's aggregate resource rows. See `gap-audit.csv` for the evidence. No overlap is automatically grandfathered.

## Remaining rollout

The inherited coverage matcher is heuristic, and its storage-version schema and API denominator may omit fields or resources. Before making the guard mandatory, review the mappings (including association/action kinds and upstream unmapped kinds), compare all relevant served schemas, verify each declared field against controller behavior, and resolve or retire the existing overlaps. Do not treat a zero-field candidate as proof that deletion is safe. Then wire the guard into mandatory CI and pin updates, regenerate the report in the normal coverage pipeline, and port the contract through krm-ci for ACK, ASO and vendor extensions. DCL is a coverage reference only, not a reconciliation engine.
