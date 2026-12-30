# Coverage

How much of Google Cloud's API surface can be managed as Kubernetes
resources: by Config Connector (**official**), and by the kinds in this
repository (**ours**) beyond that. The numbers behind the Coverage section of
the root `README.md` live here.

| File | One row per | What |
| --- | --- | --- |
| [`services.csv`](services.csv) | service | the rollup: resources and attributes, official, ours beyond official, uncovered, with percentages |
| [`resources.csv`](resources.csv) | resource | attributes of the resource, the kinds that cover them (official and ours), and notes on the mapping |
| [`attributes.csv`](attributes.csv) | attribute | the dotted path of a writable field, its type, whether the API requires it, who covers it (`official`, `ours`, `both`, `none`) and the CRD path that does |
| [`tiers.csv`](tiers.csv) | tier | the rollup by tier (see "Tiers and categories"): `tier`, `services`, then the columns of `services.csv` |
| [`categories.csv`](categories.csv) | category | the rollup by category, per resource: `category`, `services`, then the columns of `services.csv` |
| [`priority.csv`](priority.csv) | service (or resource) | `service,tier,category,rationale,source`; hand-edited, read by the generator |
| [`foundation.md`](foundation.md) | | the ranked foundation gap report: the work queue for the kind agents |
| [`application.md`](application.md) | | the ranked application gap report: the queue after the foundation's |
| [`upjet.md`](upjet.md), [`upjet.csv`](upjet.csv) | our kind × Terraform resource | our kinds against Crossplane's Upjet provider: references, secret fields, untested resources, late-init ignores, example fields, ranked gaps (see "Upjet") |
| [`bars/`](bars) | service | `<service>.svg`, `_total.svg`, `_tiers.svg` and `_categories.svg` (one bar per tier or category): blue is official, green is ours beyond official, grey is uncovered; under it, purple is Terraform `google-beta` with a dark tick at its strict figure (see "Terraform") |
| [`inputs/terraform/`](inputs/terraform) | service, resource | `terraform.csv` and `terraform-resources.csv`, the Terraform comparison copied from the krm-packages repository at the pin (see "Terraform"); an input, not generated here |
| [`sources.yaml`](sources.yaml) | | the pinned inputs: commits, dates, digests |

The schema is the same in `config-connector-extensions`, `ack-extensions`
and `aso-extensions`; only the sources differ.

**These are estimates.** Coverage is decided by matching CRD field names to
API field names, not by running anything. "Known error" below says how far to
trust them: about 90% of the CRD fields we checked by hand were classified
correctly, and the misses are almost all fields the CRD renames or
restructures, which count as uncovered.

## Definitions

- **service**: a Google Cloud service API, named by its host
  (`run.googleapis.com`).
- **resource**: one resource type of that API that has a create operation,
  `<service>/<Name>` (`run.googleapis.com/Service`).
- **attribute**: a writable (input) field of the resource, as a dotted path,
  arrays as `[]`, maps as `{}`: `template.containers[].image`,
  `labels{}`. Only leaves count (a message with fields counts through its
  fields; a free-form object, or a message cut off at a recursive reference,
  counts as one). Output-only and read-only fields are not attributes (see
  "The denominator").
- **official**: covered by a Config Connector kind, from the CRDs of
  Config Connector's release named as the nearest release in `UPSTREAM.md`
  (decision 40: upstream counts what it has released).
- **ours**: covered by a kind in this repository's `config/crds/`. **Ours
  beyond official** is an attribute (or a whole resource) that ours covers
  and official does not.
- **uncovered**: in the API, in neither.
- **outside the denominator**: a kind of ours that fills a gap with no
  resource in the denominator to count it against (see below). Reported
  separately, never in the percentages.

Percentages are shares of `attributes_distinct_total` (below), to one decimal.
The per-path figures (`attributes_total` and the columns after it) are kept
beside them. `attributes_official` counts every attribute official covers, including the
ones ours also covers; `attributes_ours_beyond` counts only the ones official
does not; `attributes_uncovered` is the rest, so the three add up to
`attributes_total`; the `attributes_distinct_*` columns add up the same way.
A resource is counted official when an official kind maps
to it, and "ours beyond" in `services.csv` when only our kinds do.

## Distinct attributes

Since 2026-11-29  the README tables, the bars and the rollup tables of
the reports count each field **once**, not once per path (an item's "Measured" in `foundation.md` and `application.md` is still per path). `attributes.csv` still
has one row per path; two columns say how the row is counted:

- **`identity`**: the schema that declares the field and its path inside it,
  `v1:NodeConfig.machineType` (the Discovery document version and `$ref`), or
  `google.cloud.edgecontainer.v1.Cluster.name` (the proto message). GKE's
  `NodeConfig` is `Cluster.nodeConfig`, `Cluster.nodePools[].config` and
  `NodePool.config`: three paths, one identity, so one attribute. A small
  schema, one with at most three leaves wherever it is used (a `Duration`, a
  `Date`, a reference), is a value, not a record: its fields count at each
  place it is used, under the schema around it, so two timeouts stay two
  attributes. So does a schema its parent uses for more than one field
  (siblings: a Disk's four `*EncryptionKey` fields, a ServicePerimeter's
  `spec` and `status`, Dataproc's master and worker configs): two settings,
  not one field reached twice. The same schema under different parents still
  counts once.
- **`counted`**: `true` on the one row per identity and service that is
  counted. It is the row in the resource where the field sits at the fewest
  path segments (then the first resource by ID). A path inside an **embedded
  child collection** never counts: an array or map whose items are the body of
  another resource of the service (`Cluster.nodePools[]` is a `NodePool`, the
  body of `ClusterNodePool`), so the field counts under the child, not also
  under the parent. `resources.csv` notes these as
  `embedded-child=<resource>:<paths>`.

An identity is **official** when an official kind covers it at any of its
paths, else **ours beyond official** when one of ours does, else
**uncovered**. `services.csv`, `tiers.csv` and `categories.csv` have the
distinct figures in `attributes_distinct_*` and `pct_distinct_*` columns,
`resources.csv` in `attributes_distinct_*`; the per-path columns before them
are unchanged. Resource counts do not change.

Before and after, at the pins above (2026-11-29):

| | Resources (official / ours beyond) | Attributes | Official | Ours beyond | Uncovered |
| --- | --- | ---: | ---: | ---: | ---: |
| Per path (before) | 1244 (786 / 51) | 43589 | 37.9% | 2.5% | 59.6% |
| Distinct (after) | 1244 (786 / 51) | 21760 | 46.2% | 2.7% | 51.1% |

The services that move most, by attributes (per path → distinct; uncovered):

| Service | Attributes | Official | Uncovered |
| --- | --- | --- | --- |
| `aiplatform.googleapis.com` | 5625 → 1433 | 22.5% → 53.5% | 77.5% → 46.5% |
| `dlp.googleapis.com` | 3138 → 417 | 59.7% → 71.5% | 40.3% → 28.5% |
| `integrations.googleapis.com` | 2353 → 449 | 0.0% → 0.0% | 100.0% → 100.0% |
| `dialogflow.googleapis.com` | 2455 → 599 | 44.8% → 47.1% | 55.2% → 52.9% |
| `compute.googleapis.com` | 3437 → 1598 | 53.1% → 61.4% | 37.9% → 25.1% |
| `monitoring.googleapis.com` | 2082 → 412 | 45.7% → 56.3% | 54.3% → 43.7% |
| `dataproc.googleapis.com` | 1093 → 326 | 47.5% → 74.2% | 52.5% → 25.8% |
| `containeranalysis.googleapis.com` | 1204 → 464 | 13.1% → 31.9% | 86.9% → 68.1% |
| `container.googleapis.com` | 928 → 440 | 43.3% → 49.3% | 56.7% → 50.7% (526 → 223 attributes) |
| `dns.googleapis.com` | 258 → 90 | 30.6% → 53.3% | 65.9% → 36.7% |

GKE drops further than the 88 node-config fields counted three times suggest:
`NodeKubeletConfig` is also `nodePoolAutoConfig.nodeKubeletConfig` and
`nodePoolDefaults.nodeConfigDefaults.nodeKubeletConfig`.

Limits of the rule:

- **One type, two meanings, under different parents.** A record type used
  for different settings by different parents still counts once. Siblings
  (above) are split; other cases are not, so the distinct count is a floor.
- **Covered anywhere is covered.** A field a kind covers at one of its paths
  counts covered even where another path of it is not (a cluster's default
  node config versus a node pool's). A resource's distinct columns in
  `resources.csv` can therefore credit a field to it that only another
  resource's kind covers (Cluster with what `ContainerNodePool` covers); the
  service and rollup totals are right.
- **Only collections are embedded children.** An array or map whose items
  are another resource's body is detected; a single embedded body is not.
- **The three-leaf line is a judgement.** It keeps values (`Duration`,
  `Date`, `Money`, references) per use and dedupes records; a small record is
  counted per use.

## Pinned sources

Fetched 2026-11-09. `sources.yaml` holds the same, with a digest of the
files read from each; the generator refuses to run when an input differs.

| Input | Pin | Used for |
| --- | --- | --- |
| [Google API Discovery documents](https://github.com/googleapis/discovery-artifact-manager) (`discoveries/*.json`) | `9f8a165ecc629ec648b3bf96353eceb9d7e1ed88`, committed 2026-11-09T11:43:52Z | the denominator for REST APIs |
| [googleapis protos](https://github.com/googleapis/googleapis) (`google/**/*.proto`) | `855217a6b3054992d6d0cb58370312bda024af04`, committed 2026-11-09T18:22:51Z | the denominator for gRPC-only APIs Discovery does not describe |
| [Config Connector](https://github.com/GoogleCloudPlatform/k8s-config-connector) `config/crds/resources/`, `config/servicemappings/`, `apis/*/*/*_types.go` | `672414b8191fc2d2c12fff53f6faccf5ae291eef` (a `master` commit, committed 2026-11-07T03:04:32Z; nearest release `v1.160.0`), the pin of `UPSTREAM.md` | official |
| this repository's `config/crds/` | the working tree | ours |
| [krm-packages](https://github.com/highfivelabs/krm-packages) `docs/terraform/config-connector-extensions/` (`terraform.csv`, `terraform-resources.csv`), vendored in `inputs/terraform/` | `13064af34996c47f1a5498bb17aca16194c4574e`, committed 2026-11-09T22:36:38-06:00, copied 2026-11-10; a sha256 per file | the Terraform bar (see "Terraform") |

"Official" is a release (decision 40, 2026-11-24): kinds on upstream's
`master` that no release carries yet count as ours where our build ships
them, not as official. A CRD existing does not mean a controller
reconciles it well; the count is of what the schema exposes.

## Tiers and categories

Services do not matter in the same way, and the total is dominated by the
biggest schemas (here `aiplatform`, `dlp`, `compute`; in the AWS repository
QuickSight alone is 60% of the attributes). So every service has a **category**
and a **tier**, the README shows a bar for each next to the total, and its table
is sorted by tier. The rule: everything up through a managed
Kubernetes cluster is table stakes for a platform team establishing a target;
security teams need what sits next to it; the rest is application primitives.

| Category | Tier | What |
| --- | :-: | --- |
| `platform-foundation` | 1 | organization, folders, projects (creation, billing association, labels, API enablement, liens), organization policy, IAM at every level (bindings, members, custom roles, deny policies, principal access boundary), tags, essential contacts, Shared VPC, VPC networking (networks, subnets, routes, firewall and hierarchical firewall policies, NAT, routers, VPN, interconnect, DNS), KMS, log sinks and buckets, billing, Cloud Identity groups, and everything to a managed GKE cluster (cluster, node pools, Autopilot, Workload Identity, Fleet) |
| `security-adjacent` | 2 | Security Command Center, VPC Service Controls (Access Context Manager), Cloud Asset, Binary Authorization, Secret Manager, Private CA and Certificate Manager, Cloud Armor and network security, IAP, Privileged Access Manager, Assured Workloads |
| `application` | 2 | Pub/Sub, Storage, Run, Functions, SQL, Spanner, BigQuery, Artifact Registry and the other services a tracked module creates |
| `other` | 3 | everything else, and data that is not configuration (Container Analysis notes and occurrences, Security Command Center findings, reCAPTCHA assessments, policy simulation) |

[`priority.csv`](priority.csv) (`service,tier,category,rationale,source`) holds
both, and is what the generator reads: it never recomputes it, so a tier or a
category is changed by editing the file and running `task coverage`. A service
missing from it is tier 3, `other`. A row whose first column is a resource
(`compute.googleapis.com/Instance`, or a prefix with a `*`) sets the category of
that resource, overriding its service's; the longest match wins. That is how
Compute Engine is split: its VPC networking, interconnect and network firewall
policies are `platform-foundation`, its security and SSL policies and packet
mirroring are `security-adjacent`, and every other resource (machines, disks,
images, load balancers) is `application`. The per-category rollup
([`categories.csv`](categories.csv), `bars/_categories.svg`) therefore counts
each resource in its own category, while the per-tier rollup
([`tiers.csv`](tiers.csv), `bars/_tiers.svg`) counts whole services.

The file was first written by the generator's binary with
`-derive-priority <catalog checkout>` from `docs/gcp-inventory.md` of the
krm-packages repository (Cloud Foundation Fabric v60.0.0 modules, their Terraform
resource types, the module ranks): each Terraform resource type is mapped to its
service by prefix (`tfService` in `hack/coverage/priority.go`), a `*_iam_*`
resource of another service's resource does not count as using that service, the
category comes from the tables in that file (by hand), and the module usage (the
foundational modules, ranked 1 to 19 in the inventory, first) is kept as the
rationale. A service a module uses and no table names is `application`.

Limits:

- **Usage by modules is a proxy for what teams need.** A service no module uses
  may still be what a team needs, and a service a module uses in a corner is not
  as important as its category suggests.
- **The categories are a judgement**, written down in `priority.go` and the
  file. The line between security-adjacent and application, and which
  resources are data (`other`), can be argued.
- **Compute Engine's split is by resource name** (the lists in `priority.go`);
  a new Compute resource is `application` until someone moves it.
- Categories and tiers say which services matter; they do not weight resources
  or attributes within a service.
- The inventory is of Cloud Foundation Fabric only, and of Terraform resource
  types, so a service reached through a type the prefix table does not know is
  `other` until someone adds it.

**What to build.** [`foundation.md`](foundation.md) is the ranked gap report for
the two categories above `application`: for each item the measured coverage, what
is missing, what upstream (Config Connector `master` and open pull requests,
read-only) already has, how many Cloud Foundation Fabric modules need it, a size,
and the kinds to build. It is generated from the coverage data and from
`hack/coverage/foundation.yaml`, which holds the ranking and the judgement by
hand and which the generator checks is in rank order. After it,
[`application.md`](application.md) is the same report for the `application`
category, from `hack/coverage/application.yaml` (added 2026-11-23): its
importance A is a resource the Fabric foundational modules create, B one
other tracked modules create, C the rest; the rest of the rank is the
foundation's (gap, modules, size).

**What is counted.** The services are Google Cloud infrastructure APIs. The
Discovery directory also holds Workspace, advertising, Play, Android, YouTube,
Maps and other consumer APIs: 116 of its APIs at the pins above (the exact
names are under Statistics). They are left out by name (`exclude_services` in
`hack/coverage/overrides.yaml`, plus the directories skipped for protos), so
they do not inflate the uncovered share. That cut is made by hand, and moving
a service in or out changes only the totals, not any other service's row.

## The denominator

**Discovery services.** Each `discoveries/<name>.<version>.json` is an API.
Its service is the host of its `rootUrl` (`<name>.googleapis.com` when the
root is `www.googleapis.com`). A service with a stable version (`vN`) reads
all its stable versions, newest first; a service with none reads its newest
pre-release. A resource of an older version is dropped when a newer one has
the same path or the same short name (Cloud Run's v1 `namespaces.services` is
v2's `projects.locations.services`), and the legacy zonal surface of Kubernetes
Engine (`projects.zones.clusters`) is dropped for the same reason. Resources
that exist only in a beta or alpha version of a service that also has a stable
one are not in the denominator.

**Resources.** A REST resource with an `insert` or `create` method that takes a
request body. Its name is the last path segment, singular, with the parents
joined on when the name would repeat (`LakeTask`, `LocationSecret`); the
`api=` note in `resources.csv` gives the exact Discovery path. Resources
created by other verbs (`addVersion`, `import`, `upload`, a `set...`) are not
resources here. A resource whose body has no writable field (a key ring) is a
resource with zero attributes.

**Attributes.** The writable fields of the request body, walking `$ref`s.
A request wrapper (`CreateInstanceRequest{instanceId, instance}`) is looked
through: paths are relative to the one message-typed property that is the
resource. Excluded as not writable:

- a field Discovery marks `readOnly`, or whose description starts with
  "Output only" or "[Output Only]" (also after a short first sentence, as in
  "Immutable. Output only.");
- the fields every API assigns itself, which some documents do not mark
  (`kind`, `etag`, `selfLink`, `creationTimestamp`, `timeCreated`, `updated`,
  `generation`, `metageneration`, `fingerprint`, `labelFingerprint`,
  `projectNumber`) and `selfLinkWithId`.

A recursive message is cut where it recurs (counted once, `recursive-cut=N` in
`notes`). `required` is true when the description starts with "Required".
Query and path parameters (`parent`, `requestId`, `fooId`) are not
attributes.

**Services Discovery does not describe** (gRPC-only: Vision AI, Chronicle,
Live Stream, ...) are read from googleapis: every proto service with a
`google.api.default_host` not already in Discovery, at its newest stable
package. A resource is the message an AIP-133 `Create<Name>` RPC creates (the
request field whose message is `<Name>`, or its one message field); its
attributes are that message's fields without `OUTPUT_ONLY` in
`google.api.field_behavior`, `REQUIRED` marking `required`, names as JSON
(`lowerCamelCase`). Well-known types (`Timestamp`, `Duration`, `Struct`,
`FieldMask`, ...) are one leaf. Only the services Discovery lacks come from
protos; a REST API that Discovery has is never read from protos.

**Not Google Cloud.** Discovery also describes Workspace, advertising, Play,
Android, YouTube, Maps and other consumer APIs. They are not cloud
infrastructure and are left out by name (`exclude_services` in
`hack/coverage/overrides.yaml`, and the directories skipped in
`hack/coverage/protos.go`). This cut is made by hand; the list is under
"Statistics" below.

## Official and ours

Each CRD is read at its storage version (else the last served), `spec` only.
Its fields are flattened the same way as the API's:

- scalars, arrays (`[]`) and maps (`{}`) are leaves; messages are walked;
- a reference (`{name, external, namespace}`) is one leaf, and a `{value,
  valueFrom}` secret field is one leaf;
- an object with `x-kubernetes-preserve-unknown-fields` or no properties is
  free-form and covers everything under the matching API field.

**CRD to resource.** For a CRD of group `<g>.cnrm.cloud.google.com` (official)
or `<g>.gcp.hfl.dev` (ours):

1. the services of the group: Config Connector's own service mapping
   (`serviceHostName`) where it names one, a Discovery or proto service named
   `<g>`, or `cloud<g>` or `<g>admin` (`kms`, `cloudkms`; `sql`, `sqladmin`);
   `group_hosts` in `overrides.yaml` for the rest (`tags`, `filestore`,
   `dialogflowcx`, `visionai`, ...);
2. the kind without its group prefix (`RunService` is `service`,
   `PubSubTopic` is `topic`), singular, lower-case, against the resource's
   name by its last segment, then by last segments joined with their parents
   (`workloadidentitypoolnamespace`). A kind's proto names (from `+kcc:proto=`
   in its `_types.go`) are tried only when its own name finds nothing;
3. where several resources of one service have the same short name
   (`projects.secrets` and `projects.locations.secrets`), a kind with a
   `location` field covers both when each overlaps the CRD at least half as
   much as the other, otherwise the one it overlaps most (a kind without one
   covers the global one);
4. Compute's twins (`addresses` and `globalAddresses`): a kind with a
   `location`, `region` or `zone` field also covers `region<Name>`,
   `global<Name>` and `zone<Name>`, as Config Connector's do;
5. a last resort when nothing matched: a name that ends with the other (at
   least four characters: `logsink` and `sink`).

A kind may cover several resources and a resource may have several kinds. A
CRD that matches nothing is **unmapped** (listed under "Statistics").
`overrides.yaml` can name a resource for a kind (`kinds`) or say a kind is not
a resource (`no_resource`); it holds only what the rules cannot find, and each
entry is a decision to review.

**Resources that cannot be a kind.** `overrides.yaml` (`no_kind`) records why
for a run of a job, a measurement, a session or anything else that is no
desired state. The resource stays in every total as uncovered, so a reason
never raises a percentage; "Statistics" lists them, and `resources.csv` has
the reason in `notes`. A resource with no kind and no reason is an open gap.

**CRD field to API attribute.** For a CRD mapped to a resource, in order, each
step only for what the earlier ones left:

1. the same path after lower-casing, dropping `[]`/`{}` and singularising
   each segment (`lifecycleRule[]` and `lifecycle.rule[]` do not match;
   `networkInterface[]` and `networkInterfaces[]` do), with a reference's
   `Ref` dropped;
2. a reference to a thing the API names by a string (`kmsKeyRef` and
   `kmsKeyName`, `serviceAccountRef` and `serviceAccountEmail`; suffixes
   `name`, `id`, `email`, `uri`, `link`, `url`);
3. a flag the CRD flattens (`x` for `x.enabled`);
4. a free-form object covers every API field under it;
5. the CRD is more detailed than the API leaf (`password.value`);
6. the same tail under another head: one path a suffix of the other, at least
   two segments (`properties.machineType`, `machineType`);
7. the same leaf under a similar parent chain: leaf and each parent equal or
   one a prefix or suffix of the other, at most one level apart
   (`disks[].autoDelete` and `bootDisk.autoDelete`, `acceleratorCount` and
   `count`), list wrappers (`items`, `value`) ignored;
8. a leaf name of eight characters or more that only one unmatched API field
   and one unused CRD path have (`billing.requesterPays` and `requesterPays`).

Four things cover more than field names do, each kept in `overrides.yaml`
or in the matcher:

- **A kind that fills one list of another resource's body** (`subresources`):
  Config Connector splits a router's NATs, peers and interfaces, a firewall
  policy's rules and associations, a perimeter's resources and a dataset's
  access into kinds of their own. Their fields are matched against the parent's
  attributes under that path (`nats[]`), and the kind is listed with the parent.
  `also` does the same for a kind that has its own resource as well (a
  `ContainerNodePool` is also the cluster's `nodePools[]`).
- **A kind with `folderRef`, `organizationRef` or `billingAccountRef`** covers
  the folder, organization and billing account variants of the resource it maps
  to (`LoggingLogSink`, `OrgPolicyPolicy`, `EssentialContactsContact`), and a
  `projectRef` the project one; a kind without the ref does not, which is how a
  missing parent (Security Command Center at project level) shows as a gap.
- **Aliases** (`aliases`): per resource, an API path prefix to the name the
  kinds give it, for Terraform's renames the rules cannot connect. Only
  Kubernetes Engine has any (`autoscaling` is `clusterAutoscaling`,
  `shieldedNodes.enabled` is `enableShieldedNodes`, a node pool's `config` is
  `nodeConfig`), added because a managed cluster is the end of the foundation.
- **`parent`**: an attribute `parent` is covered by a kind's `folderRef`,
  `organizationRef` or `projectRef`.

Two more rules count as covered without a spec field: an API attribute `name`
by `metadata.name` (every kind is named by its object), and a top-level
`labels{}` by `metadata.labels` for a Terraform-based kind whose service
mapping has a `metadataMapping.labels` (the `official_path` says
`metadata.labels`). Direct kinds count labels only when their spec has
`labels`, except our kinds listed in `overrides.yaml`'s
`ours_metadata_labels`, which write `metadata.labels` to the resource's
labels as the Terraform kinds do (the slot guard's `slotguard.Metadata`
kinds).

**`ours_from_upstream_pr`** is true when any file of one of the resource's
kinds is listed in `UPSTREAM.md` as copied from a pull request that is not in
the pin ("PR #..." in the From column), the kind's types or its controller or
mapper. It is per resource: for a kind that mixes PR code and our own (the
Artifact Registry repository), the whole row is flagged.

**Outside the denominator.** A kind of ours that no resource accounts for gets a
row with `attributes_total` 0 and `notes` starting `outside-denominator`, and
is not in `services.csv`. These are kinds for what the API does with other
verbs than create (a route policy is patched into a router; an item is merged
into a project's metadata; a secret version is added) or that are not an API
resource (`IAMRoleBinding`). They are listed under "Statistics", and their
coverage is real but not measured here.

## Known error and caveats

- **Matching is by name.** The hand check below puts the share of CRD fields
  classified correctly at 91.5%. The misses are not spread evenly: a CRD that
  keeps the API's shape (Cloud Scheduler, BigQuery, Cloud Run) is matched
  almost perfectly; a Terraform-derived CRD that renames or flattens (Compute
  Engine instances, Kubernetes Engine clusters) loses 14 to 15% of its fields to
  "uncovered" (`bootDisk`/`attachedDisk` for `disks[]`, `enableShieldedNodes` for
  `shieldedNodes.enabled`, `numNodes` for `nodeCount`). So official coverage is
  slightly **under**counted, most for the big older services (`compute`,
  `container`, `sqladmin`, `bigtableadmin`). A false match is rarer (about 2%
  of the fuzzy matches checked).
- **A field in the CRD is counted covered whether or not the controller
  honours it.** Nothing here runs a reconcile.
- **The denominator is a count of leaves.** A service with a few huge messages
  (`dlp`, `aiplatform`, `dialogflow`) is weighted by them, and the same message
  reached from two places counts once (see "Distinct attributes"; the per-path
  columns count it twice). Percentages by resource or by kind would read
  differently.
- **Official kinds that map to no resource** are listed under "Statistics".
  About half are not creates (associations, rules, policies, IAM members, which
  the API changes with `add...`, `set...` or `patch`); the rest are gRPC-only
  services with a Discovery or proto mismatch, or kinds whose name the rules do
  not connect to a resource. Their fields are in the official column of no row,
  so official is undercounted by them.
- **Beta-only resources** of services that also have a stable version, and
  resources created by verbs other than insert or create, are not counted.
- **Services Discovery and the protos both lack** (some new or private APIs)
  are not counted, whatever Config Connector has for them.
- **The output-only rule depends on the document.** A field the API assigns but
  the document does not mark is counted as uncovered (the `serverNames` list in
  `discovery.go` catches the common ones); a field wrongly marked output-only is
  missed. Both move a service by a point or two.
- **The cut of non-cloud services is a judgement.** Moving a service between
  `exclude_services` and the denominator changes the totals; it does not change
  any other service.
- **`ours_from_upstream_pr` is per resource**, not per attribute.
- The percentages are as of the pins above; they move when any pin does.

## Spot checks

Fifteen resources checked by hand against the real CRDs and the API,
2026-11-09. For each, the CRD's spec fields except identity and placement
(`resourceID`, `projectRef`, `location`, `region`, `zone`) were counted, and
every field the generator left unmatched was judged against the API's field
list: does the API have a field for it (a miss) or not (right to leave it).
Every fuzzy match (steps 2 to 8) was judged too; the exact-name matches
(step 1) were not re-read.

| Official kind | Resource | CRD fields | Matched | Unmatched, no API field | Unmatched, API field exists (misses) |
| --- | --- | ---: | ---: | ---: | ---: |
| `PubSubTopic` | `pubsub/Topic` | 6 | 6 | 0 | 0 |
| `StorageBucket` | `storage/Bucket` | 41 | 39 | 0 | 2 (`encryption.kmsKeyRef`, `lifecycleRule[].condition.withState`) |
| `ComputeFirewall` | `compute/Firewall` | 17 | 16 | 0 | 1 (`enableLogging` for `logConfig.enable`) |
| `SQLUser` | `sqladmin/User` | 10 | 8 | 2 | 0 |
| `CloudSchedulerJob` | `cloudscheduler/Job` | 27 | 27 | 0 | 0 |
| `DNSManagedZone` | `dns/ManagedZone` | 18 | 15 | 2 | 1 (`reverseLookup` for `reverseLookupConfig`) |
| `BigQueryDataset` | `bigquery/Dataset` | 24 | 24 | 0 | 0 |
| `RedisInstance` | `redis/Instance` | 33 | 25 | 8 | 0 |
| `SecretManagerSecret` | `secretmanager/Secret` | 12 | 10 | 1 | 1 (`topics[].topicRef`) |
| `SpannerInstance` | `spanner/Instance` | 13 | 12 | 0 | 1 (`numNodes` for `nodeCount`) |
| `KMSCryptoKey` | `cloudkms/KeyRingCryptoKey` | 8 | 6 | 2 | 0 |
| `PubSubSubscription` | `pubsub/Subscription` | 28 | 27 | 1 | 0 |
| `RunJob` | `run/Job` | 67 | 67 | 0 | 0 |
| `ComputeInstance` | `compute/Instance` | 84 | 61 | 11 | about 12 |
| `ContainerCluster` | `container/Cluster` | 233 | 163 | about 35 | about 35 |
| **Total** | | 621 | 506 | about 62 | about 53 |

Agreement: (506 matched + 62 correctly unmatched) / 621 = 91.5%. Counting only
the thirteen resources whose CRDs keep the API's shape, the misses are 6 of 304
fields (2.0%). The two large Terraform-derived CRDs hold 47 of the 53 misses
(14 to 15% of their fields); their unmatched lists were judged by reading, and
the counts are approximate. Of about 55 fuzzy matches judged, one was wrong
(Kubernetes Engine's `nodePools[].autoscaling.enabled` matched
`clusterAutoscaling.enabled`).

The Kubernetes Engine rows were measured before the aliases above were added
for them; with the aliases `container/Cluster` is 294 of 715 attributes covered
(it was 165) and `container/ClusterNodePool` 108 of 213. The nested `nodePools[]`
attributes are counted against both the cluster and the node pool.

Also checked: our own kinds. `RunService` covers 20 attributes beyond the
Terraform-based official kind (`invokerIamDisabled`, the GPU fields, the scaling
block); `SQLUser` adds `databaseRoles`; `SecretManagerSecret` covers the
regional `LocationSecret` resource as a whole (10 attributes) that official
does not, and no attribute of the global one beyond official (its `location` is
a parameter, not a body field); the
`ArtifactRegistryRepository` additions (`customRepository.uri`, upstream
credentials) show as 7 beyond; the IAM workload identity kinds and the Artifact
Registry tag, which have no official kind, show as whole resources.

## Terraform

Each bar has a purple bar under it: how much of the same denominator the
Terraform provider [`google-beta`](https://registry.terraform.io/providers/hashicorp/google-beta)
covers, so that official (blue) and ours (green) can be read against what a
Terraform user gets. It is the K9 decision and follows the Recommendation of
the krm-packages repository's `docs/terraform-leverage.md` ("Dashboard integration,
without changing the shared CSV schemas").

- **The figure** is `pct_terraform_l2` of the catalog's `terraform.csv`: the
  attributes that a writable attribute of a mapped Terraform resource
  matches, by the lenient rule (L2), over `attributes_total`. The dark tick is
  `pct_terraform_l1`, the strict rule and the floor. Totals, tiers and
  categories are sums of `attributes_terraform_l1`, `attributes_terraform_l2`
  and `attributes_total` over the rows (`terraform.csv` has a row per service,
  provider and category; Compute Engine has one per category its resources
  fall in), so the category bars count per resource like the blue and green
  ones.
- **`google-beta` is the bar; `google`** is the last column of the README's
  tables and the total's caption. They differ by under a point overall.
- **It is an estimate**, with its own error: a resource mapping (Magic
  Modules' base URLs, a hand list, name tokens) and a name match of attributes.
  How far to trust it is under "Method and error" in the catalog's
  `docs/terraform-leverage.md`. It is not the same method as official and
  ours (CRD fields matched to API fields), so compare the bars, not single
  attributes.
- **It is as of the catalog pin**, computed against this dashboard at the
  time; its denominator is the catalog's `attributes_total`, which moves with
  the Discovery and googleapis pins here only when the catalog is rerun. A
  service with no row in `terraform.csv` has no purple bar and `—` in the
  tables. `terraform-resources.csv` (one row per resource and provider) lists
  the Terraform resources each figure relied on; the generator does not read
  it, it is kept for the reader.
- **Source and pin.** The krm-packages repository is private, so the two files are
  vendored byte for byte in `inputs/terraform/`; the `terraform` section of
  `sources.yaml` names the krm-packages commit and path and holds a sha256 per
  file, and the generator refuses to run when a file differs from it. To
  move the pin: change `commit`, `commit_date` and `fetched` there, run
  `CATALOG_DIR=<catalog checkout with that commit> hack/coverage/run.sh --update-sources`
  (it copies the two files with `git show` and records their digests;
  `CATALOG_DIR` defaults to `../krm-packages`), then `hack/coverage/run.sh`, and
  commit the result.

## Upjet

[`upjet.md`](upjet.md) folds the facts in
[`hack/upjet/provider-upjet-gcp.json`](../../hack/upjet/provider-upjet-gcp.json)
onto our kinds. The schema inventory reads those facts from Crossplane's Upjet
provider for Google Cloud and the repository takes them in a pull request
(`hack/upjet/README.md`). Each of our kinds is paired with each Terraform
resource Upjet serves for the same API resource. Pairs joined only by the
API resource count when the kind has no better join, so a kind
that shares a resource with several Terraform resources (the firewall
policy rules) is counted against each. The checks are by name: a
reference is a `*Ref` here when its normalized path matches, and a secret
field is a value/valueFrom (Config Connector's secret.Legacy) or has a
`<field>From.secretKeyRef` beside it. The secret rule is the one
`hack/discokind/secrets_test.go` enforces in `go test ./...`. The
identifier format is copied to `upjet.csv` but not compared: Upjet's is
Terraform's import ID, which is often a short form of the name.

## Regenerating

```sh
hack/coverage/run.sh                    # fetch the inputs if missing, regenerate everything
hack/coverage/run.sh --check            # fail if the committed outputs differ from a regeneration
hack/coverage/run.sh --update-sources   # after changing a pin in sources.yaml: refetch, record the digests
```

`task coverage` and `task coverage:check` run the first two. Inputs are cached
in `.cache/coverage/` (gitignored); Config Connector is read from
`third_party/k8s-config-connector` when that checkout is at the pin, else
fetched sparsely (about 50 MB). The run takes a few seconds. Output is
deterministic: no timestamps, sorted everywhere, and the fetch dates are the
ones in `sources.yaml`.

Regenerate and commit when `config/crds/` changes (a new or changed kind),
when `UPSTREAM.md` moves the Config Connector pin, or when a pin in
`sources.yaml` moves (the Terraform comparison included, see "Terraform"). `--check` is the test that you did.

To move a pin: change `commit`, `commit_date` and `fetched` in `sources.yaml`
(Config Connector's commit must equal `UPSTREAM.md`'s), run
`hack/coverage/run.sh --update-sources`, then `hack/coverage/run.sh`, and look
at the diff of `services.csv` before committing. A mapping the rules get wrong
is fixed in `hack/coverage/overrides.yaml` (a group's services, a kind's
resources, a kind that is not a resource); a rule that is wrong is fixed in
the Go.

## Statistics

<!-- stats:start -->
Generated by `hack/coverage`; do not edit between the markers.

| | |
| --- | --- |
| Services in the denominator (with at least one resource) | 207 |
| Resources (REST resources with an insert or create method) | 1244 |
| Attributes (writable fields), distinct: each field once | 21760 |
| Attributes, per path (attributes.csv rows) | 43589 |
| Resources with an official kind | 829 |
| Resources covered only by our kinds | 203 |
| Resources with no kind: a reason recorded / still open | 84 / 128 |
| Attributes, distinct: official / ours beyond official / uncovered | 10613 / 3035 / 8112 |
| Attributes, per path: official / ours beyond official / uncovered | 17610 / 5213 / 20766 |
| Official kinds (Config Connector CRDs in `*.cnrm.cloud.google.com`) | 878 |
| Official kinds mapped to at least one resource | 783 |
| Official kinds **unmapped** | 95 |
| Our kinds | 324 |
| Our kinds mapped to at least one resource | 302 |
| Our kinds outside the denominator | 22 |
| Discovery APIs excluded as not Google Cloud | 116 |
| Cloud services with no creatable resource (not rows) | 56 |

### Our kinds outside the denominator

- `ChronicleRuleDeployment` (chronicle.gcp.hfl.dev): no API resource named like ruledeployment/chronicleruledeployment in chronicle.googleapis.com
- `ComputeDiskResourcePolicyAttachment` (compute.gcp.hfl.dev): no API resource named like diskresourcepolicyattachment/computediskresourcepolicyattachment in compute.googleapis.com
- `ComputeNetworkEndpoint` (compute.gcp.hfl.dev): no API resource named like networkendpoint/computenetworkendpoint in compute.googleapis.com
- `ComputePerInstanceConfig` (compute.gcp.hfl.dev): no API resource named like perinstanceconfig/computeperinstanceconfig in compute.googleapis.com
- `ComputeProjectDefaultNetworkTier` (compute.gcp.hfl.dev): a project's default network tier, written with projects.setDefaultNetworkTier (it always exists)
- `ComputeProjectMetadataItem` (compute.gcp.hfl.dev): one key of a project's common instance metadata, written with projects.setCommonInstanceMetadata (no create method)
- `ComputeRegionDiskResourcePolicyAttachment` (compute.gcp.hfl.dev): no API resource named like regiondiskresourcepolicyattachment/computeregiondiskresourcepolicyattachment in compute.googleapis.com
- `ComputeRegionNetworkEndpoint` (compute.gcp.hfl.dev): an endpoint of a regional network endpoint group, written with regionNetworkEndpointGroups.attachNetworkEndpoints
- `ComputeRegionPerInstanceConfig` (compute.gcp.hfl.dev): no API resource named like regionperinstanceconfig/computeregionperinstanceconfig in compute.googleapis.com
- `ComputeRouterRoutePolicy` (compute.gcp.hfl.dev): a route policy of a Cloud Router, written with routers.patchRoutePolicy
- `DataCatalogTag` (datacatalog.gcp.hfl.dev): no API resource named like tag/datacatalogtag in datacatalog.googleapis.com
- `DiscoveryEngineCmekConfig` (discoveryengine.gcp.hfl.dev): a Vertex AI Search CMEK config, made and changed with cmekConfigs.patch (no create method)
- `IAMAccessPolicy` (iam.gcp.hfl.dev): no API resource named like accesspolicy/iamaccesspolicy in iam.googleapis.com
- `IAMBinding` (iam.gcp.hfl.dev): one role binding in another resource's IAM policy, written with setIamPolicy
- `IAMDenyPolicy` (iam.gcp.hfl.dev): an IAM v2 deny policy on a project, folder or organization, made with policies.createPolicy (IAM v2 is not in the Discovery documents counted)
- `IAMMember` (iam.gcp.hfl.dev): one member of one role in another resource's IAM policy, written with setIamPolicy
- `IAMPolicyBinding` (iam.gcp.hfl.dev): an IAM v3 policy binding of a project, folder or organization, made with policyBindings.create (IAM v3 is not in the Discovery documents counted)
- `IAMPrincipalAccessBoundaryPolicy` (iam.gcp.hfl.dev): no API resource named like principalaccessboundarypolicy/iamprincipalaccessboundarypolicy in iam.googleapis.com
- `LoggingSettings` (logging.gcp.hfl.dev): the Log Router settings of an organization or folder, written with updateSettings (they always exist)
- `ProjectDefaultServiceAccounts` (resourcemanager.gcp.hfl.dev): what a project does to its default service accounts, written with serviceAccounts.delete, disable and the project's setIamPolicy (no create method)
- `SecretManagerSecretVersion` (secretmanager.gcp.hfl.dev): a secret version, written with secrets.addVersion
- `ServiceIdentity` (serviceusage.gcp.hfl.dev): a folder's or organization's service agent, made with services.generateServiceIdentity (nothing reads or deletes it)

### Resources that cannot be a kind

Each is still counted as uncovered in every total: the reason (`no_kind` in `overrides.yaml`) explains the gap and does not shrink it.

- One run of a build, job, test, query, export or simulation: its create starts the work, it ends by itself, and the API has no delete, so there is no state to keep and making the object again would run it again (18): `apigee.googleapis.com/EnvironmentAnalyticExport`, `apigee.googleapis.com/EnvironmentApiRevisionDebugsession`, `apigee.googleapis.com/EnvironmentQuery`, `apigee.googleapis.com/EnvironmentSecurityReport`, `apigee.googleapis.com/HostQuery`, `apigee.googleapis.com/HostSecurityReport`, `apigee.googleapis.com/InstanceCanaryevaluation`, `dataform.googleapis.com/RepositoryCompilationResult`, `dialogflow.googleapis.com/ConversationModelEvaluation`, `metastore.googleapis.com/ServiceMetadataImport`, `ml.googleapis.com/Job`, `policysimulator.googleapis.com/OrgPolicyViolationsPreview`, `policysimulator.googleapis.com/Replay`, `policysimulator.googleapis.com/organizations.locations.replays`, `policysimulator.googleapis.com/projects.locations.replays`, `testing.googleapis.com/TestMatrice`, `vmmigration.googleapis.com/SourceMigratingVmCloneJob`, `vmmigration.googleapis.com/SourceMigratingVmCutoverJob`
- One run, like the ones above, whose record the API can also delete: deleting it forgets the run and undoes nothing (5): `contactcenterinsights.googleapis.com/ConversationAnalyse`, `dataform.googleapis.com/RepositoryWorkflowInvocation`, `dlp.googleapis.com/DlpJob`, `dlp.googleapis.com/LocationDlpJob`, `enterpriseknowledgegraph.googleapis.com/EntityReconciliationJob`
- A set of record changes applied at once, with no delete; the DNSRecordSet kind declares the records themselves (1): `dns.googleapis.com/Change`
- A request to a person or another service for a decision, or a report sent to one: it has no delete and declares no state (7): `alertcenter.googleapis.com/AlertFeedback`, `cloudsupport.googleapis.com/Case`, `cloudsupport.googleapis.com/CaseComment`, `networksecurity.googleapis.com/FirewallEndpointWildfireVerdictChangeRequest`, `networksecurity.googleapis.com/projects.locations.firewallEndpoints.wildfireVerdictChangeRequests`, `recaptchaenterprise.googleapis.com/Assessment`, `webrisk.googleapis.com/Submission`
- Measurements, events and findings a program writes as it runs, many a minute; they describe what happened and are not a desired state (9): `aiplatform.googleapis.com/TensorboardExperimentRunTimeSery`, `cloudprofiler.googleapis.com/Profile`, `datalineage.googleapis.com/ProcessRun`, `datalineage.googleapis.com/ProcessRunLineageEvent`, `health.googleapis.com/UserDataTypeDataPoint`, `jobs.googleapis.com/TenantClientEvent`, `monitoring.googleapis.com/CollectdTimeSery`, `monitoring.googleapis.com/TimeSery`, `securitycenter.googleapis.com/SourceFinding`
- The record of a test or build run, written by the tool that ran it (11): `resultstore.googleapis.com/Action`, `resultstore.googleapis.com/Configuration`, `resultstore.googleapis.com/ConfiguredTarget`, `resultstore.googleapis.com/FileSet`, `resultstore.googleapis.com/Invocation`, `resultstore.googleapis.com/Target`, `toolresults.googleapis.com/History`, `toolresults.googleapis.com/HistoryExecution`, `toolresults.googleapis.com/HistoryExecutionStep`, `toolresults.googleapis.com/HistoryExecutionStepPerfMetricsSummary`, `toolresults.googleapis.com/HistoryExecutionStepPerfSampleSery`
- A session, or something that lives only inside one: a client opens it while it works, and the service ends it (13): `bigquerystorage.googleapis.com/ReadSession`, `bigquerystorage.googleapis.com/WriteStream`, `confidentialcomputing.googleapis.com/Challenge`, `dialogflow.googleapis.com/AgentEnvironmentSessionEntityType`, `dialogflow.googleapis.com/AgentEnvironmentUserSessionContext`, `dialogflow.googleapis.com/AgentSessionContext`, `dialogflow.googleapis.com/AgentSessionEntityType`, `dialogflow.googleapis.com/LocationAgentEnvironmentUserSessionContext`, `dialogflow.googleapis.com/LocationAgentSessionContext`, `remoteworkers.googleapis.com/BotSession`, `spanner.googleapis.com/InstanceDatabaseSession`, `videostitcher.googleapis.com/LiveSession`, `videostitcher.googleapis.com/VodSession`
- One conversation or model call with an end user, and who took part in it: an application makes it as it runs (6): `aiplatform.googleapis.com/Interaction`, `aiplatform.googleapis.com/InteractionsHttp`, `dialogflow.googleapis.com/Conversation`, `dialogflow.googleapis.com/ConversationParticipant`, `dialogflow.googleapis.com/LocationConversation`, `dialogflow.googleapis.com/LocationConversationParticipant`
- An application's data (a patient record, a message, a queued task, a row of the connected system), not the store that holds it, which has a kind or can have one (4): `cloudtasks.googleapis.com/QueueTask`, `connectors.googleapis.com/ConnectionEntityTypeEntity`, `healthcare.googleapis.com/DatasetFhirStoreFhir`, `healthcare.googleapis.com/DatasetHl7V2StoreMessage`
- A discussion between people about code: an issue, a pull request or a comment on one (4): `securesourcemanager.googleapis.com/RepositoryIssue`, `securesourcemanager.googleapis.com/RepositoryIssueIssueComment`, `securesourcemanager.googleapis.com/RepositoryPullRequest`, `securesourcemanager.googleapis.com/RepositoryPullRequestPullRequestComment`
- A credential the create returns once: the API can neither read nor delete it, so an object could not be reconciled (1): `publicca.googleapis.com/ExternalAccountKey`
- Its service has been shut down (Document AI Warehouse, AI Platform Data Labeling and legacy AI Platform Prediction, all in 2025); the API's description is still published (3): `contentwarehouse.googleapis.com/DocumentLink`, `datalabeling.googleapis.com/Dataset`, `ml.googleapis.com/ModelVersion`
- Google's sample API, which shows how to design one; no service runs behind it (2): `library-example.googleapis.com/Book`, `library-example.googleapis.com/Shelf`

### Official kinds that could not be mapped to a resource

These are in the official column of no row, so the official percentages undercount them. By reason:

- a folder's or organization's service agent, made with services.generateServiceIdentity (nothing reads or deletes it) (1): `ServiceIdentity`
- a secret version, written with secrets.addVersion (1): `SecretManagerSecretVersion`
- an IAM policy of another resource, written with setIamPolicy (1): `IAMPolicy`
- an IAM v2 deny policy on a project, folder or organization, made with policies.createPolicy (IAM v2 is not in the Discovery documents counted) (1): `IAMDenyPolicy`
- an IAM v3 policy binding of a project, folder or organization, made with policyBindings.create (IAM v3 is not in the Discovery documents counted) (1): `IAMPolicyBinding`
- audit configs of another resource's IAM policy, written with setIamPolicy (1): `IAMAuditConfig`
- no Discovery service for the group (gRPC-only API, not in Discovery, or excluded) (14): `APIQuotaAdjusterSettings`, `AnalyticsAccount`, `ApigeeRegistryAPI`, `ApigeeRegistryArtifact`, `ApigeeRegistryInstance`, `ApigeeregistryAPIDeployment`, `ApigeeregistryAPISpec`, `ColabRuntime`, `ColabRuntimeTemplate`, `ConfigControllerInstance`, `MapManagementMapConfig`, `MapManagementStyleConfig`, `MapmanagementMapContextConfig`, `SourceRepoRepository`
- one member in another resource's IAM policy, written with setIamPolicy (1): `IAMPolicyMember`
- part of another resource's IAM policy, written with setIamPolicy (1): `IAMPartialPolicy`
- service found, no creatable resource with a matching name (73): `AIPlatformModel`, `AIPlatformModelMonitor`, `ApigeeAddonsConfig`, `ApigeeSyncAuthorization`, `AppEngineServiceSplitTraffic`, `ArtifactRegistryVPCSCConfig`, `BatchTask`, `BeyondCorpAppConnection`, `BeyondCorpAppConnector`, `BeyondCorpAppGateway`, `BeyondCorpClientConnectorService`, `BigLakeIcebergNamespace`, `BigtableGCPolicy`, `BigtableMemoryLayer`, `CloudBatchResourceAllowance`, `ComputeBackendBucketSignedURLKey`, `ComputeBackendServiceSignedURLKey`, `ComputeDiskResourcePolicyAttachment`, `ComputeGlobalNetworkEndpoint`, `ComputeNetworkEndpoint`, `ComputeNetworkPeering`, `ComputeNetworkPeeringRoutesConfig`, `ComputePerInstanceConfig`, `ComputeProjectMetadata`, `ComputeRegionDiskResourcePolicyAttachment`, `ComputeRegionPerInstanceConfig`, `ComputeSharedVPCServiceProject`, `DataCatalogEntry`, `DataCatalogEntryGroup`, `DataCatalogTag`, `DataCatalogTagTemplate`, `DataflowFlexTemplateJob`, `DataplexContent`, `DataplexEnvironment`, `DataprocJob`, `DialogflowFulfillment`, `DiscoveryEngineACLConfig`, `DiscoveryEngineCMEKConfig`, `DiscoveryEngineSampleQuerySet`, `DiscoveryEngineUserStore`, `DiscoveryEngineWidgetConfig`, `DocumentAIProcessorDefaultVersion`, `DocumentAIProcessorVersion`, `EdgeContainerMachine`, `EventarcGoogleChannelConfig`, `FirebaseHostingChannel`, `FirebaseHostingSite`, `FirebaseProject`, `FirestoreDocument`, `FirestoreField`, `IAMAccessBoundaryPolicy`, `IAMAccessPolicy`, `IAMPrincipalAccessBoundaryPolicy`, `IAPSettings`, `IdentityPlatformProjectDefaultConfig`, `KMSAutokeyConfig`, `KMSSecretCiphertext`, `ManagedKafkaConsumerGroup`, `ModelArmorFloorSetting`, `NetworkSecurityPartnerSSEGateway`, `NetworkSecurityPartnerSSERealm`, `NetworkServicesEdgeCacheKeyset`, `NetworkServicesEdgeCacheOrigin`, `NetworkServicesEdgeCacheService`, `OSConfigGuestPolicy`, `RedisClusterEndpoint`, `ResourceManagerPolicy`, `RetailCatalog`, `Service`, `ServiceUsageConsumerQuotaOverride`, `SpeechRecognizer`, `StorageHMACKey`, `VertexAIExampleStore`

### Discovery APIs excluded as not Google Cloud

`abusiveexperiencereport`, `acceleratedmobilepageurl`, `addressvalidation`, `adexchangebuyer2`, `adexperiencereport`, `admin`, `admob`, `adsense`, `adsenseplatform`, `agenciesandbrands`, `airquality`, `analyticsadmin`, `analyticsdata`, `androiddeveloperidstatus`, `androiddeviceprovisioning`, `androidenterprise`, `androidmanagement`, `androidpublisher`, `appsmarket`, `areainsights`, `authorizedbuyersmarketplace`, `blogger`, `books`, `businessprofileperformance`, `calendar`, `chat`, `checks`, `chromemanagement`, `chromepolicy`, `chromeuxreport`, `chromewebstore`, `civicinfo`, `classroom`, `cloudsearch`, `css`, `curationpartners`, `customsearch`, `datamanager`, `dataportability`, `deepreview`, `devicerun`, `dfareporting`, `digitalassetlinks`, `discovery`, `displayvideo`, `docs`, `doubleclickbidmanager`, `doubleclicksearch`, `drive`, `driveactivity`, `drivelabels`, `factchecktools`, `fitness`, `forms`, `games`, `gamesConfiguration`, `gamesManagement`, `gmail`, `gmailpostmastertools`, `groupsmigration`, `groupssettings`, `homegraph`, `indexing`, `keep`, `kgsearch`, `libraryagent`, `licensing`, `localservices`, `manufacturers`, `marketingplatformadmin`, `meet`, `merchantapi`, `mybusinessaccountmanagement`, `mybusinessbusinessinformation`, `mybusinesslodging`, `mybusinessnotifications`, `mybusinessplaceactions`, `mybusinessverifications`, `oauth2`, `pagespeedonline`, `paymentsresellersubscription`, `people`, `places`, `playcustomapp`, `playdeveloperreporting`, `playgrouping`, `playintegrity`, `pollen`, `prod_tt_sasportal`, `readerrevenuesubscriptionlinking`, `realtimebidding`, `reseller`, `safebrowsing`, `sasportal`, `script`, `searchads360`, `searchconsole`, `sheets`, `siteVerification`, `slides`, `smartdevicemanagement`, `solar`, `streetviewpublish`, `tagmanager`, `tasks`, `travelimpactmodel`, `vault`, `verifiedaccess`, `versionhistory`, `walletobjects`, `webcontentpublisher`, `webfonts`, `workspaceevents`, `youtube`, `youtubeAnalytics`, `youtubereporting`

### Cloud services with no creatable resource

`accessapproval.googleapis.com`, `advisorynotifications.googleapis.com`, `agentidentitycredentials.googleapis.com`, `apigeeconnect.googleapis.com`, `apptopology.googleapis.com`, `bigtable.googleapis.com`, `buildeventservice.googleapis.com`, `capacityplanner.googleapis.com`, `cel.googleapis.com`, `cloudapiregistry.googleapis.com`, `cloudcommerceconsumerprocurement.googleapis.com`, `cloudcommerceprocurement.googleapis.com`, `clouderrorreporting.googleapis.com`, `cloudlocationfinder.googleapis.com`, `cloudoptimization.googleapis.com`, `cloudprivatecatalog.googleapis.com`, `cloudproductregistry.googleapis.com`, `cloudshell.googleapis.com`, `cloudtrace.googleapis.com`, `colaboratory.googleapis.com`, `connectgateway.googleapis.com`, `databasecenter.googleapis.com`, `developerknowledge.googleapis.com`, `domains.googleapis.com`, `eventarcpublishing.googleapis.com`, `fcmdata.googleapis.com`, `firebasehosting.googleapis.com`, `firebaseml.googleapis.com`, `generativelanguage.googleapis.com`, `gkerecommender.googleapis.com`, `iam-meta-api.googleapis.com`, `iamconnectorcredentials.googleapis.com`, `iamcredentials.googleapis.com`, `kmsinventory.googleapis.com`, `language.googleapis.com`, `lifesciences.googleapis.com`, `maintenance.googleapis.com`, `mediatranslation.googleapis.com`, `ondemandscanning.googleapis.com`, `phishingprotection.googleapis.com`, `policyanalyzer.googleapis.com`, `policytroubleshooter.googleapis.com`, `recommender.googleapis.com`, `runtimeconfig.googleapis.com`, `safebrowsingohttpgateway.googleapis.com`, `servicecontrol.googleapis.com`, `servicehealth.googleapis.com`, `serviceusage.googleapis.com`, `spanner-cloud-executor.googleapis.com`, `sts.googleapis.com`, `texttospeech.googleapis.com`, `threatintelligence.googleapis.com`, `trafficdirector.googleapis.com`, `universalledger.googleapis.com`, `videointelligence.googleapis.com`, `workloadidentity.googleapis.com`
<!-- stats:end -->
