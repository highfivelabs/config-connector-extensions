# What Config Connector does when a field changes

Measured at the Config Connector pin in `UPSTREAM.md` (`cfc94312`), with the
test in `pkg/controller/direct/kccmatrix` (its README says how to run it).
This is about upstream Config Connector, not this project's kinds.

## Short answer

* **Most create-only changes, and every cloud name change, are refused at
  admission** on Terraform-based and DCL-based kinds.
* **The admission check does not cover direct-only kinds.** It returns
  "allowed" for them; what protects a field then is a CRD rule, the
  controller, or the cloud.
* **It knows only what the Terraform or DCL schema marks.** A create-only
  field the schema does not mark is accepted.
* **`Ready=True` (`UpToDate`) means the last update call returned, not that
  a re-read matched the spec.** Where the call is accepted and the field is
  not changed, the object reports success forever.
* Two silent false successes, on the fake cloud and on Google Cloud:
  `StorageBucket.spec.location` and `SQLInstance.spec.region`.
* Google Cloud accepts a change of a firewall's network, and grows a subnet's
  range. Reverting the growth then fails for good: a range cannot shrink.
* No delete and recreate was seen. A name change on a direct kind
  (`SQLInstance`) created a second resource and left the first.

## Source

Paths are under `pkg/` of Config Connector at the pin.

### Admission

One webhook, `deny-immutable-field-updates`
(`webhook/immutable_fields_validator.go`). It ignores the controller
manager's own service account (line 83).

* **Direct-only kinds are allowed outright** (line 129, `IsDirectByGVK`).
  Of 505 kinds that have only a direct controller, 157 have any
  `oldSelf` rule in their CRD; `SQLInstance` has none.
* **Terraform-based kinds** (line 298): `spec.resourceID`, `spec.location`
  on located kinds, the container annotations (project, folder,
  organization), and every field the Terraform schema marks `ForceNew`
  (line 527). Fields inside a list with more than one item are not checked
  (line 586). This also applies to a Terraform-default kind switched to its
  direct controller by annotation, so it refuses changes the direct
  controller could make (`ComputeNetwork.spec.description`).
* **DCL-based kinds** (line 149): `spec.resourceID`, container annotations,
  and fields the DCL schema marks immutable. Fields inside lists of objects
  are left to DCL (line 278).

### Controllers

| Family | Reads and writes | A create-only change that gets past admission | `Ready=True` set by |
| --- | --- | --- | --- |
| Terraform (`controller/tf/controller.go`) | reads live state (343), diffs (380), applies (433) | `diff.RequiresNew` on a live resource is `UpdateFailed`, never a replace (384). A field with no `ForceNew` is applied like any other | an empty diff (391), or a successful apply (438). Nothing compares the result with the spec until the next reconcile |
| DCL (`controller/dcl/controller.go`) | `HasDiff` (346), `Apply` (384) | applied with `BlockDestruction` (80), so no replace | no diff, or a successful apply (535) |
| Direct (`controller/direct/`) | each kind's own `Find` and `Update` | per kind. `ComputeNetwork` refuses some by name (`computenetwork_controller.go:250`); `ComputeFirewall` sends the whole desired object | `Update` returning without an error (`directbase_controller.go:554-566`) |

Status is filled from the GET after an update where the controller does one
(`SQLInstance`, `sql/sqlinstance_controller.go:955`; `ComputeFirewall`,
`compute/computefirewall_controller.go:196`). The condition does not depend
on what that GET returns.

`StorageBucket.location` shows the gap on the Terraform side. The provider
does not mark it `ForceNew`
(`resource_storage_bucket.go:96`), its update never sends it
(`resourceStorageBucketUpdate`, line 748), and its read puts the real value
back (line 1852). So each reconcile finds the same diff, patches the bucket
again, succeeds, and reports `UpToDate`. This does not depend on the fake
cloud.

## The matrix

"Refused" is at admission. Each accepted change was watched across periodic
reconciles, then reverted. The first three columns are the fake cloud
(mockgcp), where every revert returned to `Ready` with the old value. The
last is the same test against Google Cloud.

| Kind (controller) | In place | Create-only | Name (`resourceID`) | Live, Google Cloud (2026-12-13) |
| --- | --- | --- | --- | --- |
| ComputeNetwork (terraform and direct) | `routingMode` applied | `autoCreateSubnetworks`, `description` refused | refused | same |
| ComputeSubnetwork (terraform) | `privateIpGoogleAccess` applied; growing `ipCidrRange` not testable (below) | `region`, `networkRef` refused; moving `ipCidrRange` accepted, then `UpdateFailed` | refused | same, and **growing `ipCidrRange` applied; reverting it stays `UpdateFailed`** |
| ComputeFirewall (terraform and direct) | `priority` applied | `direction` refused; `networkRef` **accepted and applied by the fake** | refused | same: **the network change is applied**, `Ready`, and reverts |
| ComputeRouterNAT (terraform and direct) | `minPortsPerVm` applied | `type`, `region` refused | refused | same |
| StorageBucket (terraform) | `versioning` applied | `location`: **silent false success** (patched again on every reconcile) | refused | same: **silent false success** |
| IAMServiceAccount (terraform) | `displayName` applied | project annotation refused | refused | same; the project change is not run live |
| SQLInstance (direct) | `settings.tier` applied | `region`: **silent false success**; `settings.diskType`, `databaseVersion` **accepted and applied by the fake** | **second instance created, first left** | tier, `region` (**silent false success**) and name the same; **`diskType` and `databaseVersion` refused by Cloud SQL (400), `UpdateFailed`**, and revert |
| ContainerCluster (terraform) | `loggingService` applied | `defaultMaxPodsPerNode`, `networkingMode`, `location` refused | refused | same |
| LoggingLogBucket (dcl) | `description` applied | `location` refused | refused | same |
| PrivateCACAPool (dcl) | `publishingOptions.publishCrl` applied | `tier` refused | refused | same |

`SQLInstance` is the one direct-only kind here. Admission accepted all its
changes on Google Cloud too.

### Where the fake cloud is wrong

* It applies a Cloud SQL disk type change and a Postgres to MySQL change.
  Cloud SQL refuses both ("Storage type ... cannot be changed", "Database
  type cannot be changed").
* It does not implement `subnetworks.expandIpCidrRange` (501), so growing a
  subnet's range is measured live only.

It agrees with Google Cloud on the firewall network change and on the
accepted-and-ignored Cloud SQL `region`.

## The live runs

2026-12-13, through `task test-live`, at the same pin. The fake cloud half of
each run passed.

| Run | Kinds | Commit | Result |
| --- | --- | --- | --- |
| `cce-12130745-ed19` | all | `5567145` | 11 of 13 cases ran; the SQL instance and the bucket were never created |
| `cce-12130843-146d` | `StorageBucket` | `654ff91` | measured |
| `cce-12130855-fe6c` | `SQLInstance` | `654ff91` | measured |

* The first run's two failures were organization policies refusing the test's
  objects: `constraints/sql.restrictPublicIp` and
  `constraints/storage.uniformBucketLevelAccess`. The test's instance is now
  Private Service Connect only and its bucket has uniform access.
* Each run swept to `0 live-test resource(s)`. A check by run ID afterwards
  found one thing: the first run's log bucket, `DELETE_REQUESTED`, which
  Cloud Logging removes after 7 days.
* The sweeper cannot list uptime checks or alert policies: the live-test
  account lacks `monitoring.uptimeCheckConfigs.list` and permission to list
  alert policies. These runs make neither (`docs/design.md` section 10,
  question 16).
