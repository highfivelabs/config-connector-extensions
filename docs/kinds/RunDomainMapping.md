---
kinds: [RunDomainMapping]
apiVersion: run.gcp.hfl.dev/v1alpha1
---
# RunDomainMapping

`run.gcp.hfl.dev/v1alpha1`

**Gap it fills.** a Cloud Run domain mapping: a custom domain (or subdomain) served by a Cloud Run service, with Google-managed HTTPS. Config Connector has no kind for it (its Cloud Run kinds are on the v2 API, which has no domain mappings). Terraform's `google_cloud_run_domain_mapping`, a row of `docs/coverage/upjet-gaps.csv` (HFL-909). Named in Config Connector's `Run*` family on Terraform's name (decision 18), at `v1alpha1` (decision 26's last sentence).

**Source.** hand-written, not generated: the API is Cloud Run Admin v1's Knative-shaped `domains.cloudrun.com/v1` `DomainMapping` (metadata, spec and status in one object), served per region at `https://<region>-run.googleapis.com/`, which `hack/discokind` cannot express. Written on Config Connector's direct reconciler after `EndpointsService`'s controller, with the API's Go client (`google.golang.org/api/run/v1`).

## Notes

The spec: `projectRef` (the mapping's Knative namespace), `location` (its
region and its service's), `resourceID` (the domain; else
`metadata.name`), `routeName` or `routeRef` (a Config Connector
`RunService` in the same project and region, exactly one), and
`certificateMode` (`AUTOMATIC` or `NONE`), `forceOverride`, `labels` and
`annotations`. The API has no update, so every field is immutable (CEL).
`status.externalRef` is
`projects/{project}/locations/{location}/domainmappings/{domain}`.

The object is Ready once the mapping exists. The mapping itself serves
only once the DNS records in `status.observedState.resourceRecords` are
at the domain's registrar and its certificate is issued, which can take
hours; `status.observedState.conditions` carries the API's own `Ready`,
`CertificateProvisioned` and `DomainRoutable`.

A mapping that exists already (acquired by its domain) must have the
spec's route and certificate mode, or the object is not Ready and says
which differs; labels and annotations are sent on create only. The slot
guard's label is written on create, and cannot be added to an acquired
mapping.

The domain must be verified (Search Console) by the caller, the
manager's service account; the API refuses a mapping of any other. That
is why it skips live (`docs/live-runs.md`, `E2E_RUN_DOMAIN`).
