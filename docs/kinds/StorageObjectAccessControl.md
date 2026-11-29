---
kinds: [StorageObjectAccessControl]
apiVersion: storage.gcp.hfl.dev/v1alpha1
---
# StorageObjectAccessControl

`storage.gcp.hfl.dev/v1alpha1`

**Gap it fills.** one entity's entry in a Cloud Storage object's ACL (`google_storage_object_access_control`); Config Connector has bucket and default object ACL kinds but nothing per object, on master or in a pull request (read 2026-11-29)

**Source.** written here from the Cloud Storage JSON API (`objectAccessControls`), beside `StorageBucketObject`

## Notes

2026-11-29 (HFL-909, from `docs/coverage/upjet-gaps.csv`): built and
tested on the fake (`storageobjectaccesscontrol_mockgcp_test.go`, patch
0074). The object is `object` or `objectRef` to a `StorageBucketObject`;
`entity` is the entry's ID and cannot change, `role` (`OWNER` or
`READER`) is patched in place. A bucket with uniform bucket-level access
refuses object ACLs, and the object stays not Ready with the API's
refusal. A new upload of the object starts with the bucket's default
object ACL, so a changed `StorageBucketObject` loses the entry until this
kind's next reconcile writes it again. Live pending: the test runs on the
fake only so far (an entity that exists in the live-test project, such as
its own `project-viewers-NUMBER`, is needed).

## Live runs

| Date | Commit | Mock | Live | Differences seen | Cost-relevant resources made and deleted |
| --- | --- | --- | --- | --- | --- |
