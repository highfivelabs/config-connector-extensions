# config-connector-extensions

Kubernetes controllers for platform engineers who run Config Connector and need
Google Cloud kinds or fields it does not yet support. This operator runs beside
Config Connector, in separate `<service>.gcp.hfl.dev` API groups, using its pinned
reconciler framework.

**Pre-1.0:** expect API changes and migrations as upstream fills these gaps.
[UPSTREAM.md](UPSTREAM.md) records the exact Config Connector commit and nearest
release. [Live results](docs/live-runs.md) and [per-kind notes](docs/kinds/)
distinguish passes, failures and skips; many kinds have only fake-cloud evidence.
The default tests use an in-process fake, not replayed recordings.

**No chart or release is published yet,** so install from source, into a cluster
where Config Connector is already configured. You need git, Go,
[ko](https://ko.build), kubectl, and a container registry that you can push to
and the cluster can pull from:

```sh
git clone https://github.com/highfivelabs/config-connector-extensions
cd config-connector-extensions
hack/upstream.sh   # fetch the pinned Config Connector source (about 650 MB)
export KO_DOCKER_REPO=us-central1-docker.pkg.dev/my-project/my-repo   # yours
kubectl kustomize config/default | ko resolve -f - | kubectl apply --server-side -f -
```

`ko` builds `linux/amd64` images by default. If the cluster's nodes are arm64,
add `--platform=linux/arm64` to `ko resolve`.

Complete the [identity binding](#installing-it) before creating cloud objects.
The install adds CRDs, an operator Deployment and Kubernetes RBAC. The operator
starts a manager in `cnrm-system` for cluster mode, or a manager per
`ConfigConnectorContext` for namespaced mode. Each manager has its own Kubernetes
service account by default, using Config Connector's configured Google identity.
See [permissions and removal](#permissions-and-removal) before trying it.

This project is not affiliated with or endorsed by Google.

## Example: Cloud SQL database roles

For an existing Config Connector PostgreSQL `SQLInstance` named `example` in the
same namespace, this creates an IAM database user with `databaseRoles`. The
instance must support IAM database authentication, and the Google service account
`app-runtime@my-project.iam.gserviceaccount.com` must exist. Replace `my-project`
and the instance name for your environment, then apply this manifest:

```yaml
apiVersion: sql.gcp.hfl.dev/v1beta1
kind: SQLUser
metadata:
  name: app-runtime
  annotations:
    cnrm.cloud.google.com/deletion-policy: abandon
spec:
  resourceID: app-runtime@my-project.iam
  type: CLOUD_IAM_SERVICE_ACCOUNT
  instanceRef:
    name: example
  databaseRoles:
  - cloudsqlsuperuser
```

Choose database roles appropriate for your application; `cloudsqlsuperuser` is
privileged. The list replaces the user's database roles: the controller sends it
on create and when it changes, and roles that are not in it are revoked, also on
a user that already existed. It does not detect role changes made outside
Kubernetes while the list stays unchanged. SQLUser's passing live runs are in
[the ledger](docs/live-runs.md).

Every kind has one file in [`docs/kinds/`](docs/kinds): the gap it fills, where
its code comes from, its notes and its live runs. `task kinds` prints them as a
table (kind, API version, the last live result).

## Where it sits

| | Config Connector | config-connector-extensions |
| --- | --- | --- |
| API groups | `<service>.cnrm.cloud.google.com` | `<service>.gcp.hfl.dev` |
| Example | `sql.cnrm.cloud.google.com/v1beta1` `SQLUser` | `sql.gcp.hfl.dev/v1beta1` `SQLUser` |
| Process | KCC's controller manager | our own manager (`cmd/manager`), beside KCC |
| Reconciler | Terraform, DCL or direct, per kind | KCC's direct reconciler (`directbase`), imported unchanged |

The groups never clash with Config Connector's, so both can be installed
on one cluster, and a kind can move from our group to theirs when upstream
fills the gap. Config Connector will not reconcile a kind in its own group
that it does not know (its registration controller skips CRDs missing from
its static table), which is why a gap kind lives in our group, in our
process.

A gap kind references Config Connector kinds the same way KCC kinds
reference each other: `SQLUser.spec.instanceRef.name` names a
`sql.cnrm.cloud.google.com` `SQLInstance` in the same namespace, or
`instanceRef.external` gives `projects/<p>/instances/<i>`.

Some kinds keep Config Connector's name in our group because Config
Connector's kind lacks a field or misbehaves, and ours owns the whole
resource instead (`docs/design.md` decision 19); a workload moves by
acquiring the same resource. `asset.gcp.hfl.dev/v1beta1` `AssetFeed` is
one: Config Connector's compares the project number in a feed's name with
the project ID in its `projectRef` and refuses every reconcile after the
create, so its feed cannot be updated or deleted; ours treats the number
and the ID as one project (`docs/kinds/AssetFeed.md`).

Annotations mean what they mean in Config Connector, because the reconciler
is Config Connector's: `cnrm.cloud.google.com/deletion-policy: abandon`,
`cnrm.cloud.google.com/project-id`, `.../reconcile-interval-in-seconds`,
`.../state-into-spec` and the actuation mode from `ConfigConnector` /
`ConfigConnectorContext`. For removal, explicitly choose which resources to delete or abandon before
stopping the managers; see [removal](#permissions-and-removal).

Two policies on every kind control moving a resource between
clusters (`docs/design.md` 2.5): `krm.hfl.dev/reconcile-policy: observe`
reads the resource, sends no write, and reports drift in `Ready` (False,
reason `Drifted`, naming the fields; True at zero diff); `pause` sends
nothing at all, not even a read. `krm.hfl.dev/deletion-policy: abandon`
releases the object with no call, as Config Connector's does. An unknown
value sends nothing and names itself in `Ready`.

After releasing the source, copy its spec to the destination. For a kind
with a server-assigned ID, set `krm.hfl.dev/adopt-id` to the source's
`status.externalRef`. SQLUser, EndpointsService and
ProjectDefaultServiceAccounts also need status from the source for a
write-free move. The supported kinds and the
`krm.hfl.dev/adopt-state` fields are in [the relocation procedure](docs/design.md#relocation-with-adopt-id-and-adopt-state).

## The copy-upstream rule

> Where the official one already has a resource on master, copy their code
> as the implementation, changing as little as possible.

So:

- Config Connector is pinned to one commit of `master` (`UPSTREAM.md`) and
  used as a Go module from a local checkout. Its framework (the direct
  reconciler, references, identity, config, mockgcp) is imported, never
  edited in this tree.
- Per-kind code is copied from the nearest upstream source with its licence
  header kept and a "Modified by High Five Labs" note saying what changed.
  For `SQLUser`, upstream master reconciles it with Terraform, so there is
  no direct controller to copy: the Go types come from KCC's generated
  `SQLUser` types (same schema), and the controller is KCC's direct
  `SQLSSLCert` controller (the sibling Cloud SQL sub-resource that already
  moved from Terraform to direct) changed for users. See `docs/design.md`.
- Any change to upstream code we need (so far only the mockgcp fake) is a
  numbered patch in `patches/k8s-config-connector/`, applied to the
  checkout by `hack/upstream.sh`, and is meant to go upstream.

## Versions and retiring kinds

A config-connector-extensions release names the Config Connector release it is installed
beside: the two must agree on the API surface (references, annotations,
`ConfigConnector` and `ConfigConnectorContext`). When a Config Connector
release ships a kind or field that config-connector-extensions fills, our
kind is deprecated for a support window, with a documented move to Config
Connector's group (`docs/design.md` section 3.4).

## Installing it

The [commands above](#config-connector-extensions) apply `config/default`: the
CRDs, and the operator in `config-connector-extensions-system`.

The operator (`cmd/operator`, `pkg/operator`) starts the managers where
Config Connector runs its own, so a gap kind acts as the same Google
identity Config Connector would for the same namespace: in cluster mode
one manager in `cnrm-system`; in namespaced mode one per
`ConfigConnectorContext`, watching only that namespace. It holds no
Google credential.

Each manager runs as **its own Kubernetes service account**, next to
Config Connector's, carrying the same Workload Identity annotation and
only this project's rights. With Workload Identity that needs one more
binding per Google service account, the same command you ran for Config
Connector with our service account's name:

```sh
gcloud iam service-accounts add-iam-policy-binding <gsa> \
  --role=roles/iam.workloadIdentityUser \
  --member="serviceAccount:<cluster-project>.svc.id.goog[cnrm-system/config-connector-extensions-manager]"
# namespaced mode: ...[cnrm-system/config-connector-extensions-manager-<namespace>]
```

Without it, gap objects stay not Ready with a 403 from the metadata server
while Config Connector's own objects work. With a key Secret instead of
Workload Identity, the same Secret is mounted the same way and nothing
more is needed.

For a quick trial where you cannot change IAM, the managers can share
Config Connector's own service account instead: `--identity=config-connector`
on the operator, or the annotation `gcp.hfl.dev/identity: config-connector`
on the `ConfigConnector` object or one `ConfigConnectorContext`. The
manager then holds all of Config Connector's Kubernetes rights, including
writing every Secret in cluster mode. `docs/design.md` sections 9.2 and
9.4.

## Permissions and removal

The [RBAC manifests](config/operator/rbac.yaml) are the permission reference.
The extensions read Config Connector's kinds, and only read them (`get`,
`list` and `watch`): a reference from one of our objects to one of Config
Connector's is resolved by reading that object. No role here writes anything of
Config Connector's.

The operator reads Config Connector configuration and manages Deployments,
service accounts and role bindings. Managers can reconcile extension objects,
read referenced Config Connector objects and Secrets, and create or update
Secrets for kinds that return credentials. **In cluster mode a manager can read
every Secret and ConfigMap in the cluster, and create or update every Secret.**
Namespaced mode limits those rights to the namespace of each
`ConfigConnectorContext`, which is the one its manager watches; the manager itself
usually runs in `cnrm-system`. The manager still needs some cluster-scoped reads.
Google Cloud permissions come from the configured Google service account.

Separate API groups prevent registration collisions. They do not prevent two
objects from writing the same cloud resource: give each resource one owner.
Use the [relocation procedure](docs/design.md#relocation-with-adopt-id-and-adopt-state)
when moving ownership.

Before uninstalling, delete the extension objects whose cloud resources you want
deleted and wait for their finalizers to finish. To retain a cloud resource,
set `cnrm.cloud.google.com/deletion-policy: abandon` on its object before deleting
that object. Keep the managers running until these deletions finish. Then remove
the operator, and after it the managers it started:

```sh
kubectl delete -k config/operator
kubectl delete deployments,serviceaccounts,rolebindings --all-namespaces \
  -l app.kubernetes.io/managed-by=config-connector-extensions-operator
kubectl delete clusterrolebindings \
  -l app.kubernetes.io/managed-by=config-connector-extensions-operator
```

This leaves the CRDs. Delete them (`config/crds`) only after confirming that no
extension objects remain, because deleting a CRD deletes all of its objects.
Remove the extra Workload Identity bindings when no manager uses them. Keep
Config Connector's own installation and bindings.

Fake tests do not prove real IAM permissions, quotas, defaults or eventual
consistency. A passing live row proves that recorded case, not every field or
region. See [testing](docs/testing.md) and [fake limitations](docs/fake-cloud.md).

## Developing it

```sh
task upstream   # fetch Config Connector at the pin (~650 MB) and apply patches/
task check      # pin check, generated files current, gofmt, vet, build, tests
task build      # bin/manager, bin/operator, bin/fakegcp, bin/fakecloud
task operator-e2e  # the operator on kind with the fake cloud (tests/operator/run.sh)
task test-live PROJECT=<project>  # the same tests against a real project (docs/live-runs.md)
task test:slot-move  # two managers as two version slots move resources, with the slot guard (docs/design.md 2.5)
task coverage   # regenerate the Coverage section and docs/coverage/ (task coverage:check to verify)
```

`task test` (also `task test-mock`) runs each kind end to end: a real
kube-apiserver (envtest), Config Connector's direct reconciler, our
adapters, and Config Connector's mockgcp as a fake Google Cloud
(`pkg/test/mockenv`); and the operator against envtest. No real Google
Cloud and no recordings. With `E2E_GCP_TARGET=real`, which only
`task test-live` sets, the same tests run against a real project; live results, including failures and skips, are recorded in
[the ledger](docs/live-runs.md) and [per-kind notes](docs/kinds/).

### Run CI locally

Every workflow job's work is a `task` target or a `hack/ci/` script, so
CI runs the same way on a laptop, an offload VM or GitHub's runner:

| Workflow job | Locally |
| --- | --- |
| tools (every job) | `task tools` (its `ci:tools`: task, kind, ko, crane, kubectl, helm and kustomize at `hack/ci/tools.sh`'s pins into `bin/ci`, first on every task's `PATH`) |
| hfl-ci.yml plan (inside `hack/ci/pr.sh`) | `hack/ci/select.sh plan origin/main HEAD` |
| hfl-ci.yml check | `hack/ci/pr.sh check`: `task ci:check MODE=full` (or `MODE=groups GROUPS="..."`); CI splits it over 3 jobs by test package (`hack/ci/select.sh`; one of them by hand: `KRM_SHARD=1 KRM_SHARDS=3 KRM_CI_DIR=<krm-ci checkout>` before the command) |
| hfl-ci.yml e2e | `hack/ci/pr.sh e2e`: `task operator-e2e`; `task operator-e2e:debug` after a failure |
| nightly.yml full | `task tools`, `task check`, `task operator-e2e` |
| release.yml images | `task upstream`, then `task release TAG=v0.1.0` (needs registry write access) |
| hfl-ci.yml's check and e2e, as one | `task ci` (below) |

Go is go.mod's version, as `setup-go` picks it; `task ci` sets
`GOTOOLCHAIN` to it. The GitHub-only step (the nightly issue,
`hack/ci/nightly-report.sh`) has no local counterpart: `task ci`'s exit
status is the result.

Task fetches the krm-ci include (`Taskfile.yml`) into each checkout's
`.task/remote` the first time it reads the Taskfile there, through one
clone directory per user, so two `task` runs started at once in checkouts
with no cache can fail. In a new worktree, run `task ci:remote` once before
starting several tasks at once; `task ci` does it for its own worktree.
`task ci:remote-test` checks it.

### The merge gate

The required `ci` status must pass on the pull request's head. Public GitHub
runners execute `.github/workflows/hfl-ci.yml`, using the public
`highfivelabs/krm-ci` tasks. The optional `task ci` VM wrapper requires maintainer
infrastructure; outside contributors can run the individual local targets above.

## Layout

| Path | What |
| --- | --- |
| `apis/<service>/<version>/` | each kind's types and identity (copied, see headers) |
| `config/crds/` | generated CRDs (`hack/generate.sh`) |
| `config/operator/`, `config/default/` | the operator, its RBAC and the managers' roles; the install |
| `config/fake-cloud/` | tests only: the install with the in-cluster fake cloud |
| `pkg/controller/direct/<service>/` | each kind's adapter and its mockgcp test |
| `pkg/controller/` | registers our kinds on KCC's direct reconciler and deletion defender |
| `pkg/operator/`, `cmd/operator/` | runs the managers beside Config Connector's, as their own service accounts with its identity |
| `pkg/test/mockenv/` | the envtest + mockgcp harness the kinds' tests share |
| `pkg/fakecloud/`, `cmd/fakegcp/` | tests only: mockgcp as a network service, and the manager's `--fake-cloud-url` (compiled in only with `-tags fakecloud`) |
| `cmd/manager/` | the controller manager |
| `cmd/fakecloud/` | Config Connector's manager and ours against mockgcp, on the host (`docs/fake-cloud.md`) |
| `tests/operator/` | the operator on kind |
| `patches/k8s-config-connector/` | our changes to the upstream checkout, in order |
| `hack/` | fetch and check upstream, generate, regenerate mock protos |
| `hack/live/` | live runs against a real project and the sweeper (`docs/live-runs.md`) |
| `UPSTREAM.md` | the pinned commits |
| `docs/design.md` | architecture, sync, testing, choosing gaps, what is left |
| `docs/fake-cloud.md` | Config Connector's manager and ours against mockgcp on kind |
| `docs/live-runs.md` | the mock/live switch, the live-test service account, the ledger of live runs |

## Contributing

See `CONTRIBUTING.md`. Commits are signed off under the Developer
Certificate of Origin.

## Licence

Apache-2.0 (`LICENSE`). Code copied from Config Connector stays under its
Apache-2.0 licence with Google's copyright: each copied file keeps its
header and says how it was changed, and `NOTICE` names the sources. Binaries
also link code that Config Connector depends on, including MPL-2.0
packages from HashiCorp's Terraform plugin SDK (`NOTICE`). Nothing is
copied from the Terraform Google provider; its behaviour is followed, not
its code.

<!-- coverage:start -->
## Coverage

How much of Google Cloud's API can be managed as Kubernetes resources, counted in attributes (writable fields of a resource's create request) across 207 services and 1244 resources. Each field counts once: a message type used in several places (GKE's node config is in the cluster, in its node pools and in the node pool) is counted by the type and field, 21760 attributes in all, where counting every path gives 43589 ([how](docs/coverage/README.md#distinct-attributes)). **Official** is what Config Connector's latest release at or before our pin (`UPSTREAM.md`, Nearest release) covers; **ours beyond official** is what only this repository's kinds cover; **uncovered** is in the API and in neither. The counts come from matching CRD fields to API fields by name, so they are estimates: see [docs/coverage](docs/coverage/README.md) for the method, its error and how to regenerate.

![All services](docs/coverage/bars/_total.svg)

The purple bar under each blue and green one is **Terraform**: the share of the same attributes that a writable attribute of the `google-beta` provider matches (lenient rule, L2), with the strict rule (L1) as a dark tick; `google` differs by under a point and is a column in the tables. It is an estimate from the krm-packages repository's `docs/terraform/` at `13064af34996`, with the error described under "Method and error" in its `docs/terraform-leverage.md` ([source and pin](docs/coverage/README.md#terraform)).

Services do not matter equally, so the total misleads. Everything up through a managed Kubernetes cluster is table stakes for a platform team; security teams need what sits next to it; the rest is application primitives. Each service has a **category** and a **tier** ([`priority.csv`](docs/coverage/priority.csv), editable): **tier 1** is `platform-foundation` (organization, folders, projects, organization policy, IAM, tags, networking, DNS, KMS, log sinks, GKE and Fleet), **tier 2** is `security-adjacent` (Security Command Center, VPC Service Controls, Cloud Asset, Binary Authorization, Secret Manager, CA, Armor) and `application` (Pub/Sub, Storage, Run, SQL, BigQuery, ...), **tier 3** is the rest. The services counted are Google Cloud infrastructure APIs; 116 non-cloud APIs in Discovery (Workspace, Ads, Play, Maps, YouTube, ...) are left out ([how](docs/coverage/README.md#tiers-and-categories)).

By category, counted per resource (Compute Engine's VPC networking is foundation, its machines and load balancers are application):

![Coverage by category](docs/coverage/bars/_categories.svg)

By tier, counted per service:

![Coverage by tier](docs/coverage/bars/_tiers.svg)

<sub>Blue: official. Green: ours beyond official. Grey: uncovered. Each bar reads official / ours beyond / uncovered. Purple: Terraform `google-beta` (L2), the dark tick L1. Rollups: [`categories.csv`](docs/coverage/categories.csv), [`tiers.csv`](docs/coverage/tiers.csv); every service: [`services.csv`](docs/coverage/services.csv). What to build first for the foundation: [`foundation.md`](docs/coverage/foundation.md); then for the application services: [`application.md`](docs/coverage/application.md).</sub>

Tier 1, 16 services, most covered attributes first:

| Tier | Category | Service | Coverage | Official | Ours beyond | Uncovered | Attributes | Paths | Terraform `google-beta` | Terraform `google` |
| ---: | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | foundation | `compute.googleapis.com` | ![compute.googleapis.com](docs/coverage/bars/compute.googleapis.com.svg) | 63.3% | 13.3% | 23.3% | 1598 | 3437 | 56.0% | 53.2% |
| 1 | foundation | `container.googleapis.com` | ![container.googleapis.com](docs/coverage/bars/container.googleapis.com.svg) | 54.5% | 8.9% | 36.6% | 440 | 928 | 68.6% | 68.2% |
| 1 | foundation | `networkconnectivity.googleapis.com` | ![networkconnectivity.googleapis.com](docs/coverage/bars/networkconnectivity.googleapis.com.svg) | 60.1% | 15.0% | 24.8% | 153 | 153 | 74.5% | 73.2% |
| 1 | foundation | `logging.googleapis.com` | ![logging.googleapis.com](docs/coverage/bars/logging.googleapis.com.svg) | 41.8% | 48.0% | 10.2% | 98 | 484 | 37.6% | 37.6% |
| 1 | foundation | `iam.googleapis.com` | ![iam.googleapis.com](docs/coverage/bars/iam.googleapis.com.svg) | 38.7% | 27.4% | 34.0% | 106 | 113 | 78.8% | 78.8% |
| 1 | foundation | `dns.googleapis.com` | ![dns.googleapis.com](docs/coverage/bars/dns.googleapis.com.svg) | 53.3% | 11.1% | 35.6% | 90 | 258 | 33.3% | 32.6% |
| 1 | foundation | `gkehub.googleapis.com` | ![gkehub.googleapis.com](docs/coverage/bars/gkehub.googleapis.com.svg) | 17.1% | 4.7% | 78.2% | 170 | 176 | 54.0% | 54.0% |
| 1 | foundation | `cloudresourcemanager.googleapis.com` | ![cloudresourcemanager.googleapis.com](docs/coverage/bars/cloudresourcemanager.googleapis.com.svg) | 61.0% | 22.0% | 17.1% | 41 | 55 | 65.5% | 65.5% |
| 1 | foundation | `billingbudgets.googleapis.com` | ![billingbudgets.googleapis.com](docs/coverage/bars/billingbudgets.googleapis.com.svg) | 85.7% | 0.0% | 14.3% | 28 | 28 | 78.6% | 78.6% |
| 1 | foundation | `orgpolicy.googleapis.com` | ![orgpolicy.googleapis.com](docs/coverage/bars/orgpolicy.googleapis.com.svg) | 88.0% | 0.0% | 12.0% | 25 | 121 | 92.6% | 92.6% |
| 1 | foundation | `cloudkms.googleapis.com` | ![cloudkms.googleapis.com](docs/coverage/bars/cloudkms.googleapis.com.svg) | 42.9% | 2.4% | 54.8% | 42 | 42 | 52.4% | 50.0% |
| 1 | foundation | `cloudidentity.googleapis.com` | ![cloudidentity.googleapis.com](docs/coverage/bars/cloudidentity.googleapis.com.svg) | 21.3% | 0.0% | 78.7% | 47 | 47 | 31.9% | 21.3% |
| 1 | foundation | `vpcaccess.googleapis.com` | ![vpcaccess.googleapis.com](docs/coverage/bars/vpcaccess.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 10 | 10 | 100.0% | 100.0% |
| 1 | foundation | `servicenetworking.googleapis.com` | ![servicenetworking.googleapis.com](docs/coverage/bars/servicenetworking.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 4 | 4 | 100.0% | 100.0% |
| 1 | foundation | `essentialcontacts.googleapis.com` | ![essentialcontacts.googleapis.com](docs/coverage/bars/essentialcontacts.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 3 | 9 | 100.0% | 100.0% |
| 1 | foundation | `cloudbilling.googleapis.com` | ![cloudbilling.googleapis.com](docs/coverage/bars/cloudbilling.googleapis.com.svg) | 22.2% | 0.0% | 77.8% | 9 | 15 | 0.0% | 0.0% |

<details><summary>Tier 2: 68 services other modules use</summary>

| Tier | Category | Service | Coverage | Official | Ours beyond | Uncovered | Attributes | Paths | Terraform `google-beta` | Terraform `google` |
| ---: | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 2 | application | `aiplatform.googleapis.com` | ![aiplatform.googleapis.com](docs/coverage/bars/aiplatform.googleapis.com.svg) | 55.1% | 10.2% | 34.7% | 1433 | 5625 | 10.0% | 9.8% |
| 2 | application | `dialogflow.googleapis.com` | ![dialogflow.googleapis.com](docs/coverage/bars/dialogflow.googleapis.com.svg) | 58.1% | 14.7% | 27.2% | 599 | 2455 | 33.1% | 32.5% |
| 2 | application | `dlp.googleapis.com` | ![dlp.googleapis.com](docs/coverage/bars/dlp.googleapis.com.svg) | 71.5% | 9.8% | 18.7% | 417 | 3138 | 83.7% | 83.7% |
| 2 | application | `networkservices.googleapis.com` | ![networkservices.googleapis.com](docs/coverage/bars/networkservices.googleapis.com.svg) | 54.5% | 35.0% | 10.5% | 314 | 356 | 75.3% | 74.7% |
| 2 | application | `dataplex.googleapis.com` | ![dataplex.googleapis.com](docs/coverage/bars/dataplex.googleapis.com.svg) | 82.0% | 11.2% | 6.8% | 295 | 308 | 70.1% | 70.1% |
| 2 | application | `dataproc.googleapis.com` | ![dataproc.googleapis.com](docs/coverage/bars/dataproc.googleapis.com.svg) | 74.2% | 0.0% | 25.8% | 326 | 1093 | 70.5% | 70.0% |
| 2 | application | `monitoring.googleapis.com` | ![monitoring.googleapis.com](docs/coverage/bars/monitoring.googleapis.com.svg) | 56.3% | 2.4% | 41.3% | 412 | 2082 | 7.9% | 7.9% |
| 2 | application | `cloudbuild.googleapis.com` | ![cloudbuild.googleapis.com](docs/coverage/bars/cloudbuild.googleapis.com.svg) | 72.0% | 11.4% | 16.7% | 246 | 667 | 45.3% | 45.3% |
| 2 | application | `apigee.googleapis.com` | ![apigee.googleapis.com](docs/coverage/bars/apigee.googleapis.com.svg) | 19.3% | 28.2% | 52.5% | 419 | 478 | 42.7% | 42.7% |
| 2 | security | `networksecurity.googleapis.com` | ![networksecurity.googleapis.com](docs/coverage/bars/networksecurity.googleapis.com.svg) | 79.7% | 3.0% | 17.3% | 237 | 432 | 95.8% | 91.2% |
| 2 | application | `run.googleapis.com` | ![run.googleapis.com](docs/coverage/bars/run.googleapis.com.svg) | 46.1% | 28.3% | 25.6% | 258 | 599 | 71.0% | 69.6% |
| 2 | application | `discoveryengine.googleapis.com` | ![discoveryengine.googleapis.com](docs/coverage/bars/discoveryengine.googleapis.com.svg) | 57.4% | 4.4% | 38.1% | 270 | 573 | 35.8% | 35.8% |
| 2 | application | `bigquery.googleapis.com` | ![bigquery.googleapis.com](docs/coverage/bars/bigquery.googleapis.com.svg) | 37.1% | 3.0% | 59.9% | 394 | 552 | 44.0% | 42.4% |
| 2 | application | `clouddeploy.googleapis.com` | ![clouddeploy.googleapis.com](docs/coverage/bars/clouddeploy.googleapis.com.svg) | 83.9% | 3.6% | 12.5% | 168 | 240 | 90.8% | 90.8% |
| 2 | application | `appengine.googleapis.com` | ![appengine.googleapis.com](docs/coverage/bars/appengine.googleapis.com.svg) | 67.9% | 1.9% | 30.2% | 159 | 169 | 71.6% | 69.2% |
| 2 | application | `sqladmin.googleapis.com` | ![sqladmin.googleapis.com](docs/coverage/bars/sqladmin.googleapis.com.svg) | 42.9% | 0.4% | 56.7% | 245 | 245 | 6.9% | 6.9% |
| 2 | application | `notebooks.googleapis.com` | ![notebooks.googleapis.com](docs/coverage/bars/notebooks.googleapis.com.svg) | 90.5% | 0.0% | 9.5% | 116 | 133 | 30.1% | 30.1% |
| 2 | application | `gkebackup.googleapis.com` | ![gkebackup.googleapis.com](docs/coverage/bars/gkebackup.googleapis.com.svg) | 90.8% | 3.1% | 6.1% | 98 | 98 | 73.5% | 73.5% |
| 2 | security | `privateca.googleapis.com` | ![privateca.googleapis.com](docs/coverage/bars/privateca.googleapis.com.svg) | 73.0% | 15.0% | 12.0% | 100 | 223 | 94.6% | 94.6% |
| 2 | application | `pubsub.googleapis.com` | ![pubsub.googleapis.com](docs/coverage/bars/pubsub.googleapis.com.svg) | 40.2% | 43.1% | 16.7% | 102 | 111 | 90.1% | 90.1% |
| 2 | security | `accesscontextmanager.googleapis.com` | ![accesscontextmanager.googleapis.com](docs/coverage/bars/accesscontextmanager.googleapis.com.svg) | 57.8% | 33.3% | 8.9% | 90 | 131 | 99.2% | 99.2% |
| 2 | application | `composer.googleapis.com` | ![composer.googleapis.com](docs/coverage/bars/composer.googleapis.com.svg) | 95.3% | 0.0% | 4.7% | 86 | 86 | 88.4% | 88.4% |
| 2 | application | `vmwareengine.googleapis.com` | ![vmwareengine.googleapis.com](docs/coverage/bars/vmwareengine.googleapis.com.svg) | 83.8% | 16.2% | 0.0% | 80 | 84 | 65.5% | 65.5% |
| 2 | application | `storage.googleapis.com` | ![storage.googleapis.com](docs/coverage/bars/storage.googleapis.com.svg) | 38.3% | 7.2% | 54.5% | 167 | 202 | 47.0% | 47.0% |
| 2 | application | `chronicle.googleapis.com` | ![chronicle.googleapis.com](docs/coverage/bars/chronicle.googleapis.com.svg) | 18.1% | 0.0% | 81.9% | 409 | 474 | 83.5% | 83.5% |
| 2 | application | `eventarc.googleapis.com` | ![eventarc.googleapis.com](docs/coverage/bars/eventarc.googleapis.com.svg) | 88.5% | 0.0% | 11.5% | 78 | 78 | 79.5% | 79.5% |
| 2 | application | `cloudfunctions.googleapis.com` | ![cloudfunctions.googleapis.com](docs/coverage/bars/cloudfunctions.googleapis.com.svg) | 80.3% | 19.7% | 0.0% | 61 | 61 | 86.9% | 86.9% |
| 2 | application | `artifactregistry.googleapis.com` | ![artifactregistry.googleapis.com](docs/coverage/bars/artifactregistry.googleapis.com.svg) | 68.3% | 27.0% | 4.8% | 63 | 63 | 84.1% | 84.1% |
| 2 | application | `alloydb.googleapis.com` | ![alloydb.googleapis.com](docs/coverage/bars/alloydb.googleapis.com.svg) | 56.7% | 0.0% | 43.3% | 104 | 112 | 68.8% | 62.5% |
| 2 | application | `backupdr.googleapis.com` | ![backupdr.googleapis.com](docs/coverage/bars/backupdr.googleapis.com.svg) | 74.3% | 8.6% | 17.1% | 70 | 70 | 55.7% | 48.6% |
| 2 | application | `redis.googleapis.com` | ![redis.googleapis.com](docs/coverage/bars/redis.googleapis.com.svg) | 73.0% | 0.0% | 27.0% | 74 | 82 | 78.0% | 78.0% |
| 2 | application | `dataform.googleapis.com` | ![dataform.googleapis.com](docs/coverage/bars/dataform.googleapis.com.svg) | 74.6% | 0.0% | 25.4% | 67 | 93 | 47.3% | 19.4% |
| 2 | application | `looker.googleapis.com` | ![looker.googleapis.com](docs/coverage/bars/looker.googleapis.com.svg) | 0.0% | 100.0% | 0.0% | 49 | 57 | 77.2% | 77.2% |
| 2 | application | `workstations.googleapis.com` | ![workstations.googleapis.com](docs/coverage/bars/workstations.googleapis.com.svg) | 52.3% | 0.0% | 47.7% | 88 | 88 | 87.5% | 86.4% |
| 2 | security | `securityposture.googleapis.com` | ![securityposture.googleapis.com](docs/coverage/bars/securityposture.googleapis.com.svg) | 93.2% | 0.0% | 6.8% | 44 | 63 | 87.3% | 87.3% |
| 2 | application | `bigtableadmin.googleapis.com` | ![bigtableadmin.googleapis.com](docs/coverage/bars/bigtableadmin.googleapis.com.svg) | 42.1% | 0.0% | 57.9% | 95 | 135 | 15.6% | 15.6% |
| 2 | application | `tpu.googleapis.com` | ![tpu.googleapis.com](docs/coverage/bars/tpu.googleapis.com.svg) | 95.2% | 0.0% | 4.8% | 42 | 71 | 59.2% | 0.0% |
| 2 | security | `certificatemanager.googleapis.com` | ![certificatemanager.googleapis.com](docs/coverage/bars/certificatemanager.googleapis.com.svg) | 75.0% | 11.4% | 13.6% | 44 | 44 | 86.4% | 86.4% |
| 2 | security | `securitycenter.googleapis.com` | ![securitycenter.googleapis.com](docs/coverage/bars/securitycenter.googleapis.com.svg) | 8.4% | 1.0% | 90.7% | 407 | 503 | 19.5% | 19.5% |
| 2 | application | `spanner.googleapis.com` | ![spanner.googleapis.com](docs/coverage/bars/spanner.googleapis.com.svg) | 56.7% | 5.0% | 38.3% | 60 | 80 | 68.8% | 68.8% |
| 2 | security | `binaryauthorization.googleapis.com` | ![binaryauthorization.googleapis.com](docs/coverage/bars/binaryauthorization.googleapis.com.svg) | 75.7% | 13.5% | 10.8% | 37 | 37 | 18.9% | 18.9% |
| 2 | application | `managedkafka.googleapis.com` | ![managedkafka.googleapis.com](docs/coverage/bars/managedkafka.googleapis.com.svg) | 63.8% | 4.3% | 31.9% | 47 | 55 | 50.9% | 50.9% |
| 2 | application | `analyticshub.googleapis.com` | ![analyticshub.googleapis.com](docs/coverage/bars/analyticshub.googleapis.com.svg) | 66.7% | 0.0% | 33.3% | 42 | 42 | 88.1% | 88.1% |
| 2 | application | `cloudscheduler.googleapis.com` | ![cloudscheduler.googleapis.com](docs/coverage/bars/cloudscheduler.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 28 | 28 | 100.0% | 100.0% |
| 2 | application | `securesourcemanager.googleapis.com` | ![securesourcemanager.googleapis.com](docs/coverage/bars/securesourcemanager.googleapis.com.svg) | 58.3% | 0.0% | 41.7% | 48 | 48 | 25.0% | 25.0% |
| 2 | security | `cloudasset.googleapis.com` | ![cloudasset.googleapis.com](docs/coverage/bars/cloudasset.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 26 | 26 | 34.6% | 34.6% |
| 2 | security | `recaptchaenterprise.googleapis.com` | ![recaptchaenterprise.googleapis.com](docs/coverage/bars/recaptchaenterprise.googleapis.com.svg) | 25.7% | 0.0% | 74.3% | 101 | 101 | 18.8% | 18.8% |
| 2 | application | `cloudtasks.googleapis.com` | ![cloudtasks.googleapis.com](docs/coverage/bars/cloudtasks.googleapis.com.svg) | 26.7% | 28.9% | 44.4% | 45 | 50 | 50.0% | 50.0% |
| 2 | application | `apigateway.googleapis.com` | ![apigateway.googleapis.com](docs/coverage/bars/apigateway.googleapis.com.svg) | 81.0% | 19.0% | 0.0% | 21 | 21 | 76.2% | 0.0% |
| 2 | application | `dataflow.googleapis.com` | ![dataflow.googleapis.com](docs/coverage/bars/dataflow.googleapis.com.svg) | 8.9% | 1.6% | 89.5% | 191 | 409 | 8.3% | 8.3% |
| 2 | application | `firestore.googleapis.com` | ![firestore.googleapis.com](docs/coverage/bars/firestore.googleapis.com.svg) | 39.5% | 10.5% | 50.0% | 38 | 38 | 94.7% | 94.7% |
| 2 | application | `modelarmor.googleapis.com` | ![modelarmor.googleapis.com](docs/coverage/bars/modelarmor.googleapis.com.svg) | 65.5% | 0.0% | 34.5% | 29 | 29 | 89.7% | 89.7% |
| 2 | security | `securitycentermanagement.googleapis.com` | ![securitycentermanagement.googleapis.com](docs/coverage/bars/securitycentermanagement.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 18 | 22 | 86.4% | 86.4% |
| 2 | security | `websecurityscanner.googleapis.com` | ![websecurityscanner.googleapis.com](docs/coverage/bars/websecurityscanner.googleapis.com.svg) | 90.0% | 0.0% | 10.0% | 20 | 20 | 80.0% | 0.0% |
| 2 | application | `bigqueryreservation.googleapis.com` | ![bigqueryreservation.googleapis.com](docs/coverage/bars/bigqueryreservation.googleapis.com.svg) | 53.1% | 0.0% | 46.9% | 32 | 32 | 71.9% | 65.6% |
| 2 | application | `datafusion.googleapis.com` | ![datafusion.googleapis.com](docs/coverage/bars/datafusion.googleapis.com.svg) | 33.3% | 13.9% | 52.8% | 36 | 36 | 69.4% | 69.4% |
| 2 | application | `bigqueryconnection.googleapis.com` | ![bigqueryconnection.googleapis.com](docs/coverage/bars/bigqueryconnection.googleapis.com.svg) | 39.0% | 0.0% | 61.0% | 41 | 46 | 67.4% | 67.4% |
| 2 | application | `memcache.googleapis.com` | ![memcache.googleapis.com](docs/coverage/bars/memcache.googleapis.com.svg) | 76.2% | 0.0% | 23.8% | 21 | 21 | 81.0% | 81.0% |
| 2 | security | `secretmanager.googleapis.com` | ![secretmanager.googleapis.com](docs/coverage/bars/secretmanager.googleapis.com.svg) | 66.7% | 20.0% | 13.3% | 15 | 30 | 100.0% | 100.0% |
| 2 | application | `privilegedaccessmanager.googleapis.com` | ![privilegedaccessmanager.googleapis.com](docs/coverage/bars/privilegedaccessmanager.googleapis.com.svg) | 61.1% | 0.0% | 38.9% | 18 | 18 | 66.7% | 66.7% |
| 2 | application | `biglake.googleapis.com` | ![biglake.googleapis.com](docs/coverage/bars/biglake.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 10 | 10 | 100.0% | 100.0% |
| 2 | application | `workflows.googleapis.com` | ![workflows.googleapis.com](docs/coverage/bars/workflows.googleapis.com.svg) | 70.0% | 30.0% | 0.0% | 10 | 10 | 100.0% | 100.0% |
| 2 | security | `assuredworkloads.googleapis.com` | ![assuredworkloads.googleapis.com](docs/coverage/bars/assuredworkloads.googleapis.com.svg) | 45.0% | 0.0% | 55.0% | 20 | 20 | 90.0% | 90.0% |
| 2 | application | `cloudquotas.googleapis.com` | ![cloudquotas.googleapis.com](docs/coverage/bars/cloudquotas.googleapis.com.svg) | 88.9% | 0.0% | 11.1% | 9 | 9 | 88.9% | 88.9% |
| 2 | application | `datacatalog.googleapis.com` | ![datacatalog.googleapis.com](docs/coverage/bars/datacatalog.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 8 | 8 | 75.0% | 75.0% |
| 2 | application | `servicedirectory.googleapis.com` | ![servicedirectory.googleapis.com](docs/coverage/bars/servicedirectory.googleapis.com.svg) | 77.8% | 0.0% | 22.2% | 9 | 9 | 44.4% | 44.4% |
| 2 | application | `datastore.googleapis.com` | ![datastore.googleapis.com](docs/coverage/bars/datastore.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 3 | 3 | 0.0% | 0.0% |
| 2 | application | `servicemanagement.googleapis.com` | ![servicemanagement.googleapis.com](docs/coverage/bars/servicemanagement.googleapis.com.svg) | 0.0% | 0.0% | 100.0% | 245 | 283 | 0.4% | 0.4% |

</details>

<details><summary>Tier 3: 99 other services where something is covered</summary>

| Tier | Category | Service | Coverage | Official | Ours beyond | Uncovered | Attributes | Paths | Terraform `google-beta` | Terraform `google` |
| ---: | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 3 | other | `oracledatabase.googleapis.com` | ![oracledatabase.googleapis.com](docs/coverage/bars/oracledatabase.googleapis.com.svg) | 24.1% | 74.7% | 1.2% | 518 | 518 | 90.9% | 90.9% |
| 3 | other | `containeranalysis.googleapis.com` | ![containeranalysis.googleapis.com](docs/coverage/bars/containeranalysis.googleapis.com.svg) | 31.9% | 67.2% | 0.9% | 464 | 1204 | 2.3% | 2.3% |
| 3 | other | `ces.googleapis.com` | ![ces.googleapis.com](docs/coverage/bars/ces.googleapis.com.svg) | 76.7% | 6.2% | 17.1% | 484 | 611 | 71.8% | 71.8% |
| 3 | other | `osconfig.googleapis.com` | ![osconfig.googleapis.com](docs/coverage/bars/osconfig.googleapis.com.svg) | 62.1% | 31.8% | 6.2% | 195 | 449 | 98.2% | 98.2% |
| 3 | other | `transcoder.googleapis.com` | ![transcoder.googleapis.com](docs/coverage/bars/transcoder.googleapis.com.svg) | 99.4% | 0.0% | 0.6% | 173 | 334 | 34.4% | 34.4% |
| 3 | other | `datamigration.googleapis.com` | ![datamigration.googleapis.com](docs/coverage/bars/datamigration.googleapis.com.svg) | 67.9% | 0.0% | 32.1% | 252 | 291 | 43.0% | 43.0% |
| 3 | other | `netapp.googleapis.com` | ![netapp.googleapis.com](docs/coverage/bars/netapp.googleapis.com.svg) | 86.0% | 7.3% | 6.7% | 179 | 179 | 94.4% | 94.4% |
| 3 | other | `apihub.googleapis.com` | ![apihub.googleapis.com](docs/coverage/bars/apihub.googleapis.com.svg) | 62.0% | 8.3% | 29.7% | 229 | 342 | 14.6% | 14.6% |
| 3 | other | `contactcenterinsights.googleapis.com` | ![contactcenterinsights.googleapis.com](docs/coverage/bars/contactcenterinsights.googleapis.com.svg) | 44.6% | 37.0% | 18.5% | 184 | 272 | 21.0% | 21.0% |
| 3 | other | `designcenter.googleapis.com` | ![designcenter.googleapis.com](docs/coverage/bars/designcenter.googleapis.com.svg) | 98.6% | 0.0% | 1.4% | 140 | 160 | 0.0% | 0.0% |
| 3 | other | `gkeonprem.googleapis.com` | ![gkeonprem.googleapis.com](docs/coverage/bars/gkeonprem.googleapis.com.svg) | 0.0% | 62.1% | 37.9% | 214 | 280 | 95.7% | 95.7% |
| 3 | other | `workloadmanager.googleapis.com` | ![workloadmanager.googleapis.com](docs/coverage/bars/workloadmanager.googleapis.com.svg) | 11.6% | 86.6% | 1.8% | 112 | 112 | 0.0% | 0.0% |
| 3 | other | `visionai.googleapis.com` | ![visionai.googleapis.com](docs/coverage/bars/visionai.googleapis.com.svg) | 75.7% | 0.0% | 24.3% | 144 | 225 | 0.0% | 0.0% |
| 3 | other | `livestream.googleapis.com` | ![livestream.googleapis.com](docs/coverage/bars/livestream.googleapis.com.svg) | 70.9% | 0.0% | 29.1% | 141 | 141 | 0.0% | 0.0% |
| 3 | other | `retail.googleapis.com` | ![retail.googleapis.com](docs/coverage/bars/retail.googleapis.com.svg) | 54.4% | 40.8% | 4.9% | 103 | 103 | 0.0% | 0.0% |
| 3 | other | `connectors.googleapis.com` | ![connectors.googleapis.com](docs/coverage/bars/connectors.googleapis.com.svg) | 11.4% | 24.7% | 63.9% | 263 | 461 | 36.2% | 36.2% |
| 3 | other | `datastream.googleapis.com` | ![datastream.googleapis.com](docs/coverage/bars/datastream.googleapis.com.svg) | 35.7% | 0.0% | 64.3% | 263 | 399 | 61.4% | 58.6% |
| 3 | other | `gkemulticloud.googleapis.com` | ![gkemulticloud.googleapis.com](docs/coverage/bars/gkemulticloud.googleapis.com.svg) | 57.3% | 0.0% | 42.7% | 164 | 164 | 81.1% | 76.8% |
| 3 | other | `geminidataanalytics.googleapis.com` | ![geminidataanalytics.googleapis.com](docs/coverage/bars/geminidataanalytics.googleapis.com.svg) | 93.8% | 0.0% | 6.2% | 97 | 441 | 78.0% | 78.0% |
| 3 | other | `vmmigration.googleapis.com` | ![vmmigration.googleapis.com](docs/coverage/bars/vmmigration.googleapis.com.svg) | 31.8% | 25.5% | 42.7% | 157 | 184 | 0.0% | 0.0% |
| 3 | other | `batch.googleapis.com` | ![batch.googleapis.com](docs/coverage/bars/batch.googleapis.com.svg) | 89.3% | 0.0% | 10.7% | 84 | 97 | 0.0% | 0.0% |
| 3 | other | `warehouse-visionai.googleapis.com` | ![warehouse-visionai.googleapis.com](docs/coverage/bars/warehouse-visionai.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 74 | 94 | 0.0% | 0.0% |
| 3 | other | `integrations.googleapis.com` | ![integrations.googleapis.com](docs/coverage/bars/integrations.googleapis.com.svg) | 0.0% | 16.3% | 83.7% | 449 | 2353 | 3.0% | 3.0% |
| 3 | other | `commerceproducer.googleapis.com` | ![commerceproducer.googleapis.com](docs/coverage/bars/commerceproducer.googleapis.com.svg) | 93.9% | 0.0% | 6.1% | 66 | 85 | 0.0% | 0.0% |
| 3 | other | `hypercomputecluster.googleapis.com` | ![hypercomputecluster.googleapis.com](docs/coverage/bars/hypercomputecluster.googleapis.com.svg) | 98.4% | 0.0% | 1.6% | 61 | 61 | 98.4% | 98.4% |
| 3 | other | `datapipelines.googleapis.com` | ![datapipelines.googleapis.com](docs/coverage/bars/datapipelines.googleapis.com.svg) | 0.0% | 100.0% | 0.0% | 57 | 57 | 100.0% | 100.0% |
| 3 | other | `jobs.googleapis.com` | ![jobs.googleapis.com](docs/coverage/bars/jobs.googleapis.com.svg) | 20.6% | 61.9% | 17.5% | 63 | 63 | 0.0% | 0.0% |
| 3 | other | `developerconnect.googleapis.com` | ![developerconnect.googleapis.com](docs/coverage/bars/developerconnect.googleapis.com.svg) | 68.1% | 0.0% | 31.9% | 72 | 72 | 88.9% | 88.9% |
| 3 | other | `saasservicemgmt.googleapis.com` | ![saasservicemgmt.googleapis.com](docs/coverage/bars/saasservicemgmt.googleapis.com.svg) | 53.3% | 0.0% | 46.7% | 92 | 92 | 73.9% | 0.0% |
| 3 | other | `cloudsecuritycompliance.googleapis.com` | ![cloudsecuritycompliance.googleapis.com](docs/coverage/bars/cloudsecuritycompliance.googleapis.com.svg) | 94.1% | 0.0% | 5.9% | 51 | 70 | 0.0% | 0.0% |
| 3 | other | `gsuiteaddons.googleapis.com` | ![gsuiteaddons.googleapis.com](docs/coverage/bars/gsuiteaddons.googleapis.com.svg) | 98.0% | 0.0% | 2.0% | 49 | 49 | 0.0% | 0.0% |
| 3 | other | `migrationcenter.googleapis.com` | ![migrationcenter.googleapis.com](docs/coverage/bars/migrationcenter.googleapis.com.svg) | 67.3% | 25.0% | 7.7% | 52 | 52 | 94.2% | 94.2% |
| 3 | other | `storagetransfer.googleapis.com` | ![storagetransfer.googleapis.com](docs/coverage/bars/storagetransfer.googleapis.com.svg) | 48.0% | 0.0% | 52.0% | 100 | 120 | 85.0% | 85.0% |
| 3 | other | `datalabeling.googleapis.com` | ![datalabeling.googleapis.com](docs/coverage/bars/datalabeling.googleapis.com.svg) | 74.6% | 0.0% | 25.4% | 63 | 70 | 0.0% | 0.0% |
| 3 | other | `networkmanagement.googleapis.com` | ![networkmanagement.googleapis.com](docs/coverage/bars/networkmanagement.googleapis.com.svg) | 68.9% | 4.9% | 26.2% | 61 | 76 | 80.3% | 80.3% |
| 3 | other | `healthcare.googleapis.com` | ![healthcare.googleapis.com](docs/coverage/bars/healthcare.googleapis.com.svg) | 19.1% | 6.8% | 74.1% | 162 | 162 | 29.0% | 25.9% |
| 3 | other | `storagebatchoperations.googleapis.com` | ![storagebatchoperations.googleapis.com](docs/coverage/bars/storagebatchoperations.googleapis.com.svg) | 0.0% | 97.6% | 2.4% | 41 | 41 | 43.9% | 43.9% |
| 3 | other | `edgenetwork.googleapis.com` | ![edgenetwork.googleapis.com](docs/coverage/bars/edgenetwork.googleapis.com.svg) | 95.0% | 0.0% | 5.0% | 40 | 40 | 37.5% | 37.5% |
| 3 | other | `firebaseapphosting.googleapis.com` | ![firebaseapphosting.googleapis.com](docs/coverage/bars/firebaseapphosting.googleapis.com.svg) | 0.0% | 84.1% | 15.9% | 44 | 44 | 38.6% | 38.6% |
| 3 | other | `memorystore.googleapis.com` | ![memorystore.googleapis.com](docs/coverage/bars/memorystore.googleapis.com.svg) | 72.5% | 0.0% | 27.5% | 51 | 55 | 56.4% | 56.4% |
| 3 | other | `cloudchannel.googleapis.com` | ![cloudchannel.googleapis.com](docs/coverage/bars/cloudchannel.googleapis.com.svg) | 67.3% | 0.0% | 32.7% | 52 | 85 | 0.0% | 0.0% |
| 3 | other | `contactcenteraiplatform.googleapis.com` | ![contactcenteraiplatform.googleapis.com](docs/coverage/bars/contactcenteraiplatform.googleapis.com.svg) | 0.0% | 100.0% | 0.0% | 35 | 35 | 0.0% | 0.0% |
| 3 | other | `edgecontainer.googleapis.com` | ![edgecontainer.googleapis.com](docs/coverage/bars/edgecontainer.googleapis.com.svg) | 77.8% | 0.0% | 22.2% | 45 | 45 | 84.4% | 84.4% |
| 3 | other | `telcoautomation.googleapis.com` | ![telcoautomation.googleapis.com](docs/coverage/bars/telcoautomation.googleapis.com.svg) | 89.2% | 0.0% | 10.8% | 37 | 41 | 0.0% | 0.0% |
| 3 | other | `agentregistry.googleapis.com` | ![agentregistry.googleapis.com](docs/coverage/bars/agentregistry.googleapis.com.svg) | 87.9% | 9.1% | 3.0% | 33 | 33 | 48.5% | 48.5% |
| 3 | other | `identitytoolkit.googleapis.com` | ![identitytoolkit.googleapis.com](docs/coverage/bars/identitytoolkit.googleapis.com.svg) | 46.9% | 0.0% | 53.1% | 64 | 90 | 51.1% | 51.1% |
| 3 | other | `storageinsights.googleapis.com` | ![storageinsights.googleapis.com](docs/coverage/bars/storageinsights.googleapis.com.svg) | 96.8% | 0.0% | 3.2% | 31 | 31 | 74.2% | 74.2% |
| 3 | other | `config.googleapis.com` | ![config.googleapis.com](docs/coverage/bars/config.googleapis.com.svg) | 87.9% | 0.0% | 12.1% | 33 | 40 | 35.0% | 35.0% |
| 3 | other | `financialservices.googleapis.com` | ![financialservices.googleapis.com](docs/coverage/bars/financialservices.googleapis.com.svg) | 84.8% | 0.0% | 15.2% | 33 | 33 | 0.0% | 0.0% |
| 3 | other | `firebasedataconnect.googleapis.com` | ![firebasedataconnect.googleapis.com](docs/coverage/bars/firebasedataconnect.googleapis.com.svg) | 0.0% | 87.5% | 12.5% | 32 | 46 | 6.5% | 6.5% |
| 3 | other | `cloudiot.googleapis.com` | ![cloudiot.googleapis.com](docs/coverage/bars/cloudiot.googleapis.com.svg) | 59.1% | 0.0% | 40.9% | 44 | 44 | 0.0% | 0.0% |
| 3 | other | `cloudnumberregistry.googleapis.com` | ![cloudnumberregistry.googleapis.com](docs/coverage/bars/cloudnumberregistry.googleapis.com.svg) | 26.9% | 73.1% | 0.0% | 26 | 26 | 0.0% | 0.0% |
| 3 | other | `metastore.googleapis.com` | ![metastore.googleapis.com](docs/coverage/bars/metastore.googleapis.com.svg) | 56.5% | 0.0% | 43.5% | 46 | 46 | 78.3% | 78.3% |
| 3 | other | `translate.googleapis.com` | ![translate.googleapis.com](docs/coverage/bars/translate.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 26 | 26 | 0.0% | 0.0% |
| 3 | other | `translation.googleapis.com` | ![translation.googleapis.com](docs/coverage/bars/translation.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 26 | 26 | 0.0% | 0.0% |
| 3 | other | `documentai.googleapis.com` | ![documentai.googleapis.com](docs/coverage/bars/documentai.googleapis.com.svg) | 11.1% | 81.5% | 7.4% | 27 | 27 | 85.2% | 85.2% |
| 3 | other | `videostitcher.googleapis.com` | ![videostitcher.googleapis.com](docs/coverage/bars/videostitcher.googleapis.com.svg) | 56.1% | 0.0% | 43.9% | 41 | 41 | 0.0% | 0.0% |
| 3 | other | `apphub.googleapis.com` | ![apphub.googleapis.com](docs/coverage/bars/apphub.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 22 | 38 | 89.5% | 89.5% |
| 3 | other | `beyondcorp.googleapis.com` | ![beyondcorp.googleapis.com](docs/coverage/bars/beyondcorp.googleapis.com.svg) | 0.0% | 95.5% | 4.5% | 22 | 31 | 87.1% | 87.1% |
| 3 | other | `configdelivery.googleapis.com` | ![configdelivery.googleapis.com](docs/coverage/bars/configdelivery.googleapis.com.svg) | 76.9% | 0.0% | 23.1% | 26 | 26 | 0.0% | 0.0% |
| 3 | other | `vectorsearch.googleapis.com` | ![vectorsearch.googleapis.com](docs/coverage/bars/vectorsearch.googleapis.com.svg) | 71.4% | 0.0% | 28.6% | 28 | 28 | 89.3% | 89.3% |
| 3 | other | `firebase.googleapis.com` | ![firebase.googleapis.com](docs/coverage/bars/firebase.googleapis.com.svg) | 47.4% | 47.4% | 5.3% | 19 | 19 | 63.2% | 0.0% |
| 3 | other | `bigquerydatatransfer.googleapis.com` | ![bigquerydatatransfer.googleapis.com](docs/coverage/bars/bigquerydatatransfer.googleapis.com.svg) | 73.9% | 0.0% | 26.1% | 23 | 46 | 60.9% | 60.9% |
| 3 | other | `file.googleapis.com` | ![file.googleapis.com](docs/coverage/bars/file.googleapis.com.svg) | 41.5% | 0.0% | 58.5% | 41 | 41 | 90.2% | 90.2% |
| 3 | other | `agentidentity.googleapis.com` | ![agentidentity.googleapis.com](docs/coverage/bars/agentidentity.googleapis.com.svg) | 51.6% | 0.0% | 48.4% | 31 | 31 | 48.4% | 48.4% |
| 3 | other | `contentwarehouse.googleapis.com` | ![contentwarehouse.googleapis.com](docs/coverage/bars/contentwarehouse.googleapis.com.svg) | 5.0% | 0.0% | 95.0% | 323 | 559 | 0.0% | 0.0% |
| 3 | other | `ftp.googleapis.com` | ![ftp.googleapis.com](docs/coverage/bars/ftp.googleapis.com.svg) | 80.0% | 0.0% | 20.0% | 20 | 20 | 80.0% | 80.0% |
| 3 | other | `lustre.googleapis.com` | ![lustre.googleapis.com](docs/coverage/bars/lustre.googleapis.com.svg) | 43.8% | 0.0% | 56.2% | 32 | 32 | 56.2% | 56.2% |
| 3 | other | `blockchainnodeengine.googleapis.com` | ![blockchainnodeengine.googleapis.com](docs/coverage/bars/blockchainnodeengine.googleapis.com.svg) | 92.3% | 0.0% | 7.7% | 13 | 13 | 84.6% | 84.6% |
| 3 | other | `pubsublite.googleapis.com` | ![pubsublite.googleapis.com](docs/coverage/bars/pubsublite.googleapis.com.svg) | 75.0% | 0.0% | 25.0% | 16 | 16 | 75.0% | 75.0% |
| 3 | other | `managedidentities.googleapis.com` | ![managedidentities.googleapis.com](docs/coverage/bars/managedidentities.googleapis.com.svg) | 0.0% | 100.0% | 0.0% | 11 | 11 | 72.7% | 45.5% |
| 3 | other | `parametermanager.googleapis.com` | ![parametermanager.googleapis.com](docs/coverage/bars/parametermanager.googleapis.com.svg) | 53.3% | 20.0% | 26.7% | 15 | 15 | 53.3% | 40.0% |
| 3 | other | `apikeys.googleapis.com` | ![apikeys.googleapis.com](docs/coverage/bars/apikeys.googleapis.com.svg) | 81.8% | 0.0% | 18.2% | 11 | 11 | 90.9% | 90.9% |
| 3 | other | `automl.googleapis.com` | ![automl.googleapis.com](docs/coverage/bars/automl.googleapis.com.svg) | 31.0% | 0.0% | 69.0% | 29 | 29 | 0.0% | 0.0% |
| 3 | other | `parallelstore.googleapis.com` | ![parallelstore.googleapis.com](docs/coverage/bars/parallelstore.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 9 | 9 | 88.9% | 88.9% |
| 3 | other | `devicestreaming.googleapis.com` | ![devicestreaming.googleapis.com](docs/coverage/bars/devicestreaming.googleapis.com.svg) | 77.8% | 0.0% | 22.2% | 9 | 9 | 0.0% | 0.0% |
| 3 | other | `licensemanager.googleapis.com` | ![licensemanager.googleapis.com](docs/coverage/bars/licensemanager.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 7 | 7 | 28.6% | 28.6% |
| 3 | other | `testing.googleapis.com` | ![testing.googleapis.com](docs/coverage/bars/testing.googleapis.com.svg) | 7.4% | 0.0% | 92.6% | 95 | 99 | 0.0% | 0.0% |
| 3 | other | `appoptimize.googleapis.com` | ![appoptimize.googleapis.com](docs/coverage/bars/appoptimize.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 6 | 6 | 0.0% | 0.0% |
| 3 | other | `bigquerymigration.googleapis.com` | ![bigquerymigration.googleapis.com](docs/coverage/bars/bigquerymigration.googleapis.com.svg) | 15.0% | 0.0% | 85.0% | 40 | 40 | 0.0% | 0.0% |
| 3 | other | `firebaseappcheck.googleapis.com` | ![firebaseappcheck.googleapis.com](docs/coverage/bars/firebaseappcheck.googleapis.com.svg) | 0.0% | 100.0% | 0.0% | 6 | 6 | 66.7% | 66.7% |
| 3 | other | `iap.googleapis.com` | ![iap.googleapis.com](docs/coverage/bars/iap.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 6 | 6 | 33.3% | 33.3% |
| 3 | other | `observability.googleapis.com` | ![observability.googleapis.com](docs/coverage/bars/observability.googleapis.com.svg) | 60.0% | 0.0% | 40.0% | 10 | 10 | 70.0% | 70.0% |
| 3 | other | `apim.googleapis.com` | ![apim.googleapis.com](docs/coverage/bars/apim.googleapis.com.svg) | 0.0% | 100.0% | 0.0% | 5 | 5 | 0.0% | 0.0% |
| 3 | other | `datalineage.googleapis.com` | ![datalineage.googleapis.com](docs/coverage/bars/datalineage.googleapis.com.svg) | 26.3% | 0.0% | 73.7% | 19 | 19 | 0.0% | 0.0% |
| 3 | other | `deploymentmanager.googleapis.com` | ![deploymentmanager.googleapis.com](docs/coverage/bars/deploymentmanager.googleapis.com.svg) | 62.5% | 0.0% | 37.5% | 8 | 8 | 100.0% | 100.0% |
| 3 | other | `firebaserules.googleapis.com` | ![firebaserules.googleapis.com](docs/coverage/bars/firebaserules.googleapis.com.svg) | 0.0% | 100.0% | 0.0% | 5 | 5 | 80.0% | 80.0% |
| 3 | other | `ml.googleapis.com` | ![ml.googleapis.com](docs/coverage/bars/ml.googleapis.com.svg) | 2.9% | 0.0% | 97.1% | 171 | 175 | 0.0% | 0.0% |
| 3 | other | `bigquerydatapolicy.googleapis.com` | ![bigquerydatapolicy.googleapis.com](docs/coverage/bars/bigquerydatapolicy.googleapis.com.svg) | 44.4% | 0.0% | 55.6% | 9 | 9 | 77.8% | 77.8% |
| 3 | other | `ids.googleapis.com` | ![ids.googleapis.com](docs/coverage/bars/ids.googleapis.com.svg) | 66.7% | 0.0% | 33.3% | 6 | 6 | 66.7% | 66.7% |
| 3 | other | `speech.googleapis.com` | ![speech.googleapis.com](docs/coverage/bars/speech.googleapis.com.svg) | 50.0% | 0.0% | 50.0% | 8 | 9 | 0.0% | 0.0% |
| 3 | other | `baremetalsolution.googleapis.com` | ![baremetalsolution.googleapis.com](docs/coverage/bars/baremetalsolution.googleapis.com.svg) | 0.0% | 3.9% | 96.1% | 76 | 76 | 0.0% | 0.0% |
| 3 | other | `workflowexecutions.googleapis.com` | ![workflowexecutions.googleapis.com](docs/coverage/bars/workflowexecutions.googleapis.com.svg) | 60.0% | 0.0% | 40.0% | 5 | 5 | 0.0% | 0.0% |
| 3 | other | `cloudcontrolspartner.googleapis.com` | ![cloudcontrolspartner.googleapis.com](docs/coverage/bars/cloudcontrolspartner.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 2 | 2 | 0.0% | 0.0% |
| 3 | other | `cloudsupport.googleapis.com` | ![cloudsupport.googleapis.com](docs/coverage/bars/cloudsupport.googleapis.com.svg) | 11.8% | 0.0% | 88.2% | 17 | 17 | 5.9% | 5.9% |
| 3 | other | `firebaseappdistribution.googleapis.com` | ![firebaseappdistribution.googleapis.com](docs/coverage/bars/firebaseappdistribution.googleapis.com.svg) | 0.0% | 100.0% | 0.0% | 2 | 2 | 0.0% | 0.0% |
| 3 | other | `firebasedatabase.googleapis.com` | ![firebasedatabase.googleapis.com](docs/coverage/bars/firebasedatabase.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 2 | 2 | 50.0% | 0.0% |
| 3 | other | `oslogin.googleapis.com` | ![oslogin.googleapis.com](docs/coverage/bars/oslogin.googleapis.com.svg) | 100.0% | 0.0% | 0.0% | 2 | 2 | 100.0% | 100.0% |
| 3 | other | `firebasestorage.googleapis.com` | ![firebasestorage.googleapis.com](docs/coverage/bars/firebasestorage.googleapis.com.svg) | 33.3% | 0.0% | 66.7% | 3 | 3 | 33.3% | 0.0% |

</details>

Against Crossplane's Upjet provider (v3.2.0): 84 of our kinds have an Upjet resource; of the 148 references Upjet resolves on them, 76 are references here and 20 are plain strings to a kind served here; 2 secret fields are secrets here and 0 are open ([`upjet.md`](docs/coverage/upjet.md)).
<!-- coverage:end -->
