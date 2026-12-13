# The mutation matrix

What Config Connector does when a field of a live object changes: in place,
create-only, or the cloud name (`spec.resourceID`). It runs Config
Connector's full manager (Terraform, DCL and direct controllers) and its
admission webhooks at the pin in `UPSTREAM.md`. It tests upstream, not this
project's kinds. Findings: `docs/kcc-mutation-matrix.md`.

It runs only with `KCC_MATRIX=1`, so `task check` skips it.

```sh
task upstream
pkg/controller/direct/kccmatrix/run.sh   # a fresh kind cluster, against mockgcp
```

`KCC_MATRIX_ONLY=<name part>` runs some kinds. The same test runs against a
real project through `task test-live` (`docs/live-runs.md`):

```sh
env KCC_MATRIX=1 E2E_GKE=true E2E_SERVICE_ACCOUNT_ADMIN=true \
  E2E_LOG_BUCKETS=true E2E_PRIVATECA=true LIVE_TIMEOUT=150m \
  task test-live PROJECT="$GCP_PROJECT" KINDS=kccmatrix
```

Live, a kind that needs a role the live-test account may lack is skipped
unless its variable is `true`: `E2E_GKE` (ContainerCluster),
`E2E_SERVICE_ACCOUNT_ADMIN` (IAMServiceAccount), `E2E_LOG_BUCKETS`
(LoggingLogBucket), `E2E_PRIVATECA` (PrivateCACAPool). A live run never
moves a resource to another project.
