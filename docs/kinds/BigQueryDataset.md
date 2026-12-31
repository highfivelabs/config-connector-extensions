---
kinds: [BigQueryDataset]
apiVersion: bigquery.gcp.hfl.dev/v1alpha1
---
# BigQueryDataset

`bigquery.gcp.hfl.dev/v1alpha1`

**Gap it fills.** a BigQuery dataset with the fields Config Connector's `BigQueryDataset` cannot express: `externalCatalogDatasetOptions`, `externalDatasetReference` (a federated dataset), `linkedDatasetSource` (a linked dataset), `defaultRoundingMode`, `resourceTags` and an access entry's `condition` (application item 5); a direct kind that owns the whole dataset

**Source.** Config Connector's direct `BigQueryDataset` (opt-in on master), its types, identity and controller; the new fields' types from its generated types, which no field there reaches; the client and mapper written here on the REST client

## Which kind to use

Config Connector's `bigquery.cnrm.cloud.google.com/v1beta1`
`BigQueryDataset` for a dataset that needs none of the fields above; this
one for a dataset that does. The spec is Config Connector's plus those
fields, with the same names; the dataset's labels are `metadata.labels`,
as there. Terraform's update of a dataset (Config Connector's default) is
a `datasets.update` of the whole dataset built from its own schema, which
has none of these fields, so every change it makes would clear them: no
field kind can add them beside Config Connector's object (`docs/design.md`
section 6.6, decision 11's case), and `externalDatasetReference` and
`linkedDatasetSource` are taken only at create anyway. To move a dataset:
create this kind's object with `spec.resourceID` naming it (it is
acquired, then patched to the spec), then delete Config Connector's object
with `cnrm.cloud.google.com/deletion-policy: abandon`. Never manage one
dataset with both kinds.

## Known limits

Changing `replicaOptions.defaultKMSKeyRef` on a replica that already exists is
not detected: on its own it sends nothing to BigQuery, and no condition or error
reports it. The new key is still used in two cases:

- A later change that adds or removes a replica sends the whole replica list,
  keys included. What BigQuery then does with the key is not verified.
- After a failover made outside Kubernetes, with the
  `cnrm.cloud.google.com/bigquerydataset-advanced-dr: enabled` annotation and
  `spec.defaultEncryptionConfiguration` set, the key listed for the new primary
  replica becomes the dataset's default key.

## Notes

2026-11-29: built (application item 5, `docs/design.md` section 6.7). Upstream read first (read-only): master at the pin
(`cfc94312`) has the opt-in direct controller on
`cloud.google.com/go/bigquery`, whose `DatasetMetadata` has no field for
`externalCatalogDatasetOptions`, `linkedDatasetSource`,
`defaultRoundingMode` or `resourceTags`; no open pull request adds them.
So ours keeps upstream's controller's shape (references by
`common.NormalizeReferences`, the identity, labels from
`metadata.labels`, location refused as a change, the
`cnrm.cloud.google.com/delete-contents-on-destroy` annotation) on the
REST client (`google.golang.org/api/bigquery/v2`), whose `Dataset` has
every field. A field the spec leaves unset is not compared or sent, as
upstream's; an update is one `datasets.patch` of only the fields that
differ, which leaves the others as they are. `datasets.patch` merges
labels, so when a label is removed the update is instead one
`datasets.update` of the whole dataset as read with the changes
(upstream sends the removed key as null, which mockgcp's JSON parser
refuses). Access entries are the whole set when `spec.access` is
set, compared as a set with the basic roles' legacy names (`OWNER`,
`WRITER`, `READER`), and every read and write uses access policy version
3, so a conditional entry round-trips. CEL: `projectRef`, `location`,
`resourceID`, `externalDatasetReference` and `linkedDatasetSource` are
immutable, and a dataset is not both linked and external. Unlike
upstream, `spec.resourceID` is not written back after create. Patch 0073
makes mockgcp's `datasets.patch` keep the fields it is not sent (it
dropped the encryption configuration, rounding mode, catalog options and
resource tags), and both patch and update keep the two create-only
fields.

2026-12-30: carried upstream's cross-region replica fields and observed
status, including replication backfill and the primary replica. The
`cnrm.cloud.google.com/bigquerydataset-advanced-dr: enabled` annotation
opts into adopting an out-of-band primary failover. Reconciliation detaches
the failover reservation before removing replicas; deletion checks for
tables, routines and models before detaching replicas from a nonempty
dataset. Removing a label uses a fresh dataset read after detachment so the
whole-dataset update does not restore the reservation. The mock tests cover
label and replica removal, reservation detachment and deletion protection;
real replication, failover, permissions and eventual consistency remain
unverified. Replica creation and failover can incur charges.

Not built: `access[]` entries the real API adds by itself are not
merged in (as upstream: set `spec.access` to the whole list, owner
included); `tags` (output only; `resourceTags` is the writable one);
`catalogSource`, `restrictions` and `linkedDatasetMetadata` (output
only).

The test (`TestBigQueryDataset`) refuses a linked and external dataset,
makes a dataset with a rounding mode, catalog options, resource tags and
a conditional access entry (and checks them in the cloud), a resync with
no patch, one patch that changes the rounding mode, a catalog parameter,
the condition and a label and keeps the description and tags, the
immutable location, a federated dataset whose external source survives a
patch and is immutable, delete and abandon. Live: pending, `task
test-live PROJECT=$GCP_PROJECT KINDS=bigquery` with
`E2E_BIGQUERY_ADMIN=true` (as the IAMMember test's dataset; a dataset
costs nothing without tables). Resource tags and the federated dataset
run only in the fake cloud: they need a tag key in the organization and a
connection to an external catalog. What to look for: entries the API adds
to `access` (which would show as a patch on every resync), whether the
API takes a conditional entry on a special group, and catalog options on
a dataset that is not in an external catalog.

## Live runs

| Date | Commit | Mock | Live | Differences seen | Cost-relevant resources made and deleted |
| --- | --- | --- | --- | --- | --- |
