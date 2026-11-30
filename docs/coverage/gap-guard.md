# Upstream duplication guard (HFL-933)

CCE uses the shared `krm-ci` validator, with `hack/coverage/run.sh --inventory`
exporting the v1 contract from the pinned **unpatched main commit** in
`UPSTREAM.md`. This is separate from release-based coverage. Run
`task coverage:inventory` locally to produce the ignored `upstream.json`,
`extension.json` and `gaps.yaml` files. The reusable workflow runs the validator
in audit mode; see its job log for findings.

The editable declarations are in `hack/coverage/gaps.yaml`. The original CCE
reference implementation is preserved at commit `ba54716832fd`; its CSV
snapshot in `gap-audit.csv` is historical, not current generated coverage.
The shared validator matched all 203 reference rows exactly. The current
inventory adds one resource gap, leaving 140 unresolved findings.

The coverage matcher is heuristic and currently reports unmapped upstream
kinds separately in the adapter log. Before switching to enforcement, resolve
those identities and the extension findings, compare all relevant served
schemas and verify actual controller ownership. Do not treat a zero-field
candidate as proof that deletion is safe. No overlap is grandfathered.
