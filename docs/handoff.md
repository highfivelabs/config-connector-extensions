# Contributor handoff

Start with [CONTRIBUTING.md](../CONTRIBUTING.md) for tools, sign-off and checks.
[The design](design.md) records decisions and unresolved technical questions.
[Per-kind notes](kinds/) hold each kind's source, limitations and live results.

## Work on a kind

1. Check the pinned upstream code and open pull requests for an implementation.
   Follow the copy-upstream rule and record copied files in `UPSTREAM.md`.
2. Use `hack/scaffold-kind.sh` for proto-backed kinds or `hack/discokind` for
   standard Discovery collections. Keep generated output reproducible.
3. Add create, resync, update, delete and abandon tests using `pkg/test/mockenv`.
   Read [fake-cloud limitations](fake-cloud.md) before interpreting a pass.
4. Update the kind's file in `docs/kinds/`. Run `go run ./hack/kinddocs -check`
   to verify that documented kinds and API versions match the CRDs.
5. Run the checks in CONTRIBUTING. A live run requires the dedicated VM and
   service account described in [live runs](live-runs.md); record skips and
   missing prerequisites honestly. Outside contributors can submit fake-tested
   changes with live validation explicitly pending a maintainer.

## Conventions

- Patches are numbered in application order; a new patch takes the next
  number from `main`. Do not edit the pinned checkout
  as a substitute for a patch. After a pin or patch change, fetch and apply
  the pin through `task upstream` before building.
- Each worktree needs its own pinned checkout. Do not symlink `third_party`
  to a checkout carrying another branch's patches.
- Cloud resource names come from `mockenv.Name`, labels from `mockenv.Labels`,
  and project identity from `mockenv.Project`. Tests delete everything they
  create, including deliberately abandoned resources. Update the sweeper.
- A forced resync may leave Ready true while a live write is still running.
  Wait for the cloud state or observed status that proves completion.
- Record validation results, limitations and remaining work in the pull request.
  Never treat a fake pass as evidence of live permissions or API defaults.
