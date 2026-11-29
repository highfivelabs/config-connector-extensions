---
kinds: [StorageBucketFields]
apiVersion: storage.gcp.hfl.dev/v1alpha1
---
# StorageBucketFields

`storage.gcp.hfl.dev/v1alpha1`

**Gap it fills.** a Cloud Storage bucket's `rpo` (turbo replication) and its encryption enforcement configs (whether new objects may use Google-managed, customer-managed or customer-supplied keys), which Config Connector's `StorageBucket` has no field for (application queue item 2, `docs/coverage/application.md`)

**Source.** a field kind written here (decision 37); its fields are those of Config Connector pull requests #13713 and #15145, not merged

## Usage

The bucket stays Config Connector's `StorageBucket`; this object names it
and sets only the fields it holds.

```yaml
apiVersion: storage.gcp.hfl.dev/v1alpha1
kind: StorageBucketFields
metadata:
  name: assets-fields
spec:
  resourceRef:
    name: assets          # a StorageBucket, or external: projects/{{projectID}}/buckets/assets
  rpo: ASYNC_TURBO        # dual-region buckets only
  encryption:
    customerSuppliedEncryptionEnforcementConfig:
      restrictionMode: FullyRestricted
    googleManagedEncryptionEnforcementConfig:
      restrictionMode: NotRestricted
```

A field the spec sets is owned: it is compared on every reconcile and
patched back when it differs. A field the spec leaves out is not sent;
taking one off the spec leaves it on the bucket as it is. One object per
bucket. The bucket's default KMS key stays Config Connector's
(`spec.encryption.kmsKeyRef` on its `StorageBucket`).

## Notes

2026-11-29: built (HFL-910). Upstream read first (read-only, master at the
pin `cfc94312` and open pull requests): #13713 (`rpo`, head `de307ee2`)
and #15145 (encryption enforcement, head `0db38f4d`) add the fields to
Config Connector's Terraform-based `StorageBucket`; #11533 (a direct
controller) has neither. None is merged; decision 39 builds them now. The
field names and allowed values are the pull requests'; mockgcp patch 0071
takes their mock changes.

The controller reads the bucket with `buckets.get` and writes it with
`buckets.patch`, which changes only what a request sends. `rpo` is sent
alone. Encryption is the partial case: the API takes `encryption` as one
object, so ours sends it as read (the default KMS key and any enforcement
config it does not own) with its own configs set. Config Connector's
Terraform update (read at the pin's fork) never sends `rpo` (its schema
has none) and sends `encryption` only when its own KMS key changes, then
with the key alone; that change can reset our enforcement configs until
our next reconcile, as Terraform's kubelet update can for
`ContainerNodePoolFields`. The patch carries `ifMetagenerationMatch` of the
bucket as read, so a KMS key Config Connector changed in between is never
written over (the next reconcile reads again). To be confirmed live.

**Encryption needs a default KMS key on Config Connector's bucket.**
Terraform's `encryption` is not a computed field at the pin: whenever the
API answers an encryption object, Terraform records one with an empty key,
which differs from a `StorageBucket` that sets no `encryption.kmsKeyRef`,
and its update then sends `encryption` as null and clears our configs, on
every resync (found in review, from the code). So `spec.encryption` is
refused (not Ready, with that reason) on a bucket named by a
`StorageBucket` with no `kmsKeyRef`. A bucket named by `external` is not
checked: if Config Connector manages it without a key, the same fight
follows. Upstream #15145 makes the field computed, which ends the fight
once it ships.

Delete turns turbo replication back to `DEFAULT` where the object owns
`rpo`, and leaves the enforcement configs: lifting a restriction because a
Kubernetes object went away would widen what the bucket accepts without
anyone asking (recorded on the pull request; the review agreed).
Abandon keeps everything. The bucket is never made or deleted: a missing
one is waited for.

Not built here (application queue item 2): `hierarchicalNamespace` and
`objectRetention` (taken only at insert, so a whole-object bucket kind of
ours is needed), the lifecycle conditions `sizeAboveBytes` and
`sizeBelowBytes` (inside the rule list Config Connector owns), and
`softDeletePolicy.hardDeletePause` (the Go client has it now, mockgcp's
storage protos do not).

The test (`TestStorageBucketFields`) makes a dual-region bucket, names it
through a Config Connector `StorageBucket` object, turns turbo replication
on, checks that a resync writes nothing, sets two enforcement configs (and checks the default KMS key survives),
checks that a patch like Terraform's keeps them and that changes from
outside are put back, checks the CRD's refusals, the refusal of encryption on a `StorageBucket`
with no KMS key, and the one-object rule (also through a `gs://` reference),
waits for a missing bucket, turns turbo off on delete and keeps the
enforcement configs, keeps everything on abandon, and (fake only) shows
the API's refusal of turbo replication on a single-region bucket.

Live: pending. `task test-live PROJECT=$GCP_PROJECT KINDS=storage
LIVE_RUN=TestStorageBucketFields` (one empty dual-region bucket in NAM4
with a default KMS key, `E2E_STORAGE_KMS_KEY`, or the test skips; deleted
at the end; turbo replication bills per GB written, and nothing is
written). To be seen live: whether the API merges or replaces `encryption`
on a patch, what it answers for unset enforcement configs, and that
Terraform's patch leaves the fields alone.

## Live runs

One row per run.

| Date | Commit | Mock | Live | Differences seen | Cost-relevant resources made and deleted |
| --- | --- | --- | --- | --- | --- |
