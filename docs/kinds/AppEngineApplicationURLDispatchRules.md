---
kinds: [AppEngineApplicationURLDispatchRules]
apiVersion: appengine.gcp.hfl.dev/v1alpha1
---
# AppEngineApplicationURLDispatchRules

`appengine.gcp.hfl.dev/v1alpha1`

**Gap it fills.** the URL dispatch rules of a project's App Engine application (`google_app_engine_application_url_dispatch_rules`); Config Connector has no App Engine application kind, in its code or a pull request (read 2026-11-29)

**Source.** written here after the API (`apps.get`, `apps.patch` with the mask `dispatch_rules`), following `pkg/fieldkind`; upstream mockgcp serves App Engine applications and patch 0080 retains the rule limit

## Notes

Built 2026-11-29 (HFL-909, from `docs/coverage/upjet-gaps.csv`). The
kind owns the application's dispatch rules and nothing else: it never
makes the application, and waits (not Ready, "does not exist yet")
while the project has none. One object per application; a second is
refused until the first goes. Rules are kept in order, since the first
rule whose domain and path match routes the request; at most 20, as the
API allows. Delete sets no rules and leaves the application, as
Terraform does; an abandoned object leaves the rules.

What the fake cannot show: that a rule's service exists (the API refuses
a rule to a missing service), the API's checks of a rule's domain and
path patterns, and that an application cannot be deleted.

## Live runs

| Date | Commit | Mock | Live | Differences seen | Cost-relevant resources made and deleted |
| --- | --- | --- | --- | --- | --- |
| 2026-11-29 | pending | PASS | not run: an App Engine application cannot be deleted once made, so the live test may not make one, and the live-test project has none | not run | none |
