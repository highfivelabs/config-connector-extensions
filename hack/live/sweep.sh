#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# Delete what live test runs left in a real project (docs/live-runs.md).
# A live run names everything it makes with its run ID (cce-<time>-<rand>)
# and labels what takes labels cce-e2e=true and cce-run=<run ID>.
#
#   hack/live/sweep.sh --project P              leftovers older than 2h
#   hack/live/sweep.sh --project P --run ID     everything of run ID, any age
#   hack/live/sweep.sh --project P --list       list every live-test resource, delete nothing
#   ... --dry-run                               say what would be deleted
#   ... --max-age-hours N                       instead of 2
#
# It refuses any project not in LIVE_PROJECTS (hack/live/projects.sh).
# Swept: Artifact Registry repositories (every location), Secret Manager
# secrets (global and the regions in SECRET_REGIONS), Cloud SQL instances
# (their users and backups go with them), and Compute Engine network
# firewall policies (their associations are removed first), service
# attachments, forwarding rules, backend services and health checks, network endpoint groups (their endpoints go with
# them), VPN tunnels, HA and external VPN gateways, addresses, Cloud Routers
# (their route policies go with them), subnets and VPC
# networks and firewall rules, which take no labels and are found by name, Cloud Storage
# buckets (their managed folders go with them), by name, keys of the project's common instance metadata, by
# name and aged by the run ID in them, and workload identity pools (with
# what is in them) and Cloud Run services, jobs and worker pools, by name, and Network Security
# address groups (global and the regions in ADDRESS_GROUP_REGIONS), by
# label or name, after the firewall policies that may use them, and
# security profile groups and security profiles, by name, and IAM deny
# policies on the project, by name, where the account may list them
# (E2E_IAM_DENY_ADMIN=true), IAM v3 policy bindings on the project, by
# name, where E2E_IAM_POLICY_BINDING_POLICY is set, log sinks of the
# project, by name, and of the test folder in E2E_LOGGING_FOLDER, where it
# is set, log sinks of the billing account in
# E2E_BILLING_ACCOUNT, by name, where it is set, Security Command
# Center mute configs of the project, by name, where it is active
# (E2E_SECURITY_CENTER=true), Cloud DNS response policies, by name,
# where the project has Cloud DNS (E2E_DNS_ADMIN=true), gateway security
# policy rules in the project's us-central1 policies, by name, Network
# Services gateways (us-central1 and global) and the Cloud Routers a Secure
# Web Proxy makes in a run's network, by name, and the discokind
# kinds in hack/live/discokinds.tsv (their global collection in the
# project, or its sweepLocation's), by name, through the API, API Gateway
# gateways, APIs and configs and BigLake catalogs, by name, and the project's GKE Hub fleet
# when a test made it, by label, global log buckets (with their links), by
# name, where the account may list them, and BigQuery datasets, by name,
# where the account has BigQuery (E2E_BIGQUERY_ADMIN=true), Cloud
# Endpoints services, by name, where the project has Service Management,
# CA pools and certificate templates in us-central1, by name, where the
# account has Private CA (E2E_PRIVATECA=true), and global Cloud Armor
# security policies, by name, where E2E_CLOUD_ARMOR=true.
# A failed list or delete fails the sweep.
set -o errexit -o nounset -o pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=hack/live/projects.sh
source "${HERE}/projects.sh"

PREFIX="cce-"
SECRET_REGIONS="${SECRET_REGIONS:-us-central1 europe-west1}"
ADDRESS_GROUP_REGIONS="${ADDRESS_GROUP_REGIONS:-us-central1}"
project="" run="" mode="sweep" dry=0 max_age_hours=2 folder_only=0
[[ "${LIVE_FOLDER_ONLY:-}" == true ]] && folder_only=1
while [[ $# -gt 0 ]]; do
  case "$1" in
    --project) project="$2"; shift 2 ;;
    --run) run="$2"; shift 2 ;;
    --list) mode="list"; shift ;;
    --dry-run) dry=1; shift ;;
    --max-age-hours) max_age_hours="$2"; shift 2 ;;
    --folder-only) folder_only=1; shift ;;
    *) echo "sweep: unknown argument $1" >&2; exit 2 ;;
  esac
done
live_project_allowed "${project}" || exit 2
if [[ -n "${run}" && ! "${run}" =~ ^${PREFIX}[a-z0-9-]+$ ]]; then
  echo "sweep: run ID ${run} does not start with ${PREFIX}" >&2
  exit 2
fi

G_BASE=(gcloud --quiet)
if [[ -n "${LIVE_ACCOUNT:-}" ]]; then G_BASE+=(--account "${LIVE_ACCOUNT}"); fi
G=("${G_BASE[@]}" --project "${project}")

cutoff="$(date -u -d "-${max_age_hours} hours" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null \
  || date -u -v "-${max_age_hours}H" +%Y-%m-%dT%H:%M:%SZ)"

# filter LABELS NAME_REGEX_PREFIX: what this sweep matches, by label or
# by name, and in the default mode only what is older than the cutoff.
filter() {
  local labels="$1" anchor="$2" f
  if [[ -n "${run}" ]]; then
    f="${labels}.cce-run=${run} OR name~${anchor}${run}-"
  else
    f="${labels}.cce-e2e=true OR name~${anchor}${PREFIX}"
  fi
  if [[ "${mode}" == "sweep" && -z "${run}" ]]; then
    f="(${f}) AND createTime<${cutoff}"
  fi
  echo "${f}"
}

found=0 failed=0
act() { # act KIND NAME CMD...
  local kind="$1" name="$2"; shift 2
  found=$((found + 1))
  if [[ "${mode}" == "list" ]]; then echo "  ${kind} ${name}"; return; fi
  if [[ ${dry} -eq 1 ]]; then echo "  would delete ${kind} ${name}"; return; fi
  if "$@" </dev/null >/dev/null; then
    echo "  deleted ${kind} ${name}"
  else
    echo "  FAILED to delete ${kind} ${name}" >&2
    failed=$((failed + 1))
  fi
}

case "${mode}" in
  list) echo "sweep: live-test resources in ${project}" ;;
  *)
    if [[ -n "${run}" ]]; then
      echo "sweep: everything of run ${run} in ${project}"
    else
      echo "sweep: leftovers older than ${max_age_hours}h (created before ${cutoff}) in ${project}"
    fi ;;
esac

# by_run NAME [CREATED]: whether this sweep takes NAME: the run's own, or,
# with no run given, any live-test name made before the cutoff, by CREATED
# (an RFC 3339 time) or else by the time in the run ID (cce-MMDDhhmm-...,
# UTC, this year).
by_run() {
  local name="$1" made="${2:-}"
  if [[ -n "${run}" ]]; then [[ "${name}" == "${run}-"* ]]; return; fi
  [[ "${name}" =~ ^${PREFIX}([0-9]{2})([0-9]{2})([0-9]{2})([0-9]{2})-[0-9a-f]+- ]] || return 1
  [[ "${mode}" == "sweep" ]] || return 0
  if [[ -z "${made}" ]]; then
    made="$(date -u +%Y)-${BASH_REMATCH[1]}-${BASH_REMATCH[2]}T${BASH_REMATCH[3]}:${BASH_REMATCH[4]}:00Z"
  fi
  [[ "${made:0:19}Z" < "${cutoff}" ]]
}

dns_rp_delete() { # dns_rp_delete NAME
  local rules r
  rules="$("${G[@]}" dns response-policies rules list "$1" --verbosity=error --format='value(ruleName)')" || return 1
  for r in ${rules}; do
    "${G[@]}" dns response-policies rules delete "${r}" --response-policy="$1" || return 1
  done
  "${G[@]}" dns response-policies update "$1" --networks="" &&
    "${G[@]}" dns response-policies delete "$1"
}
# Folder-only runs (impersonating live-tests@, which has folder roles and
# not the project's admin roles) cannot list project-level resources;
# sweep only the logging test folder's sinks.
if [[ ${folder_only} -eq 1 ]]; then
  if [[ -n "${E2E_LOGGING_FOLDER:-}" ]]; then
    folder="${E2E_LOGGING_FOLDER#folders/}"
    rows="$("${G_BASE[@]}" logging sinks list --folder="${folder}" --verbosity=error --format='value(name,createTime)')"
    while read -r id made; do
      [[ -n "${id}" ]] || continue
      if [[ -n "${run}" ]]; then
        [[ "${id}" == "${run}-"* ]] || continue
      else
        [[ "${id}" =~ ^${PREFIX}([0-9]{2})([0-9]{2})([0-9]{2})([0-9]{2})-[0-9a-f]+- ]] || continue
        if [[ "${mode}" == "sweep" ]]; then
          made_cmp="${made:-$(date -u +%Y)-${BASH_REMATCH[1]}-${BASH_REMATCH[2]}T${BASH_REMATCH[3]}:${BASH_REMATCH[4]}:00Z}"
          [[ "${made_cmp:0:19}Z" < "${cutoff}" ]] || continue
        fi
      fi
      act "folder log sink" "${id}" "${G_BASE[@]}" logging sinks delete "${id}" --folder="${folder}"
    done <<<"${rows}"
  fi
  # What live-tests@ may also list in the project and on the billing
  # account, where the run's switches say it holds the roles: deny policies
  # (E2E_IAM_DENY_ADMIN, Deny Admin on the organization), the billing
  # account's log sinks (E2E_BILLING_ACCOUNT), the project's log sinks
  # (logging.viewer) and Cloud DNS response policies (E2E_DNS_ADMIN).
  if [[ "${E2E_IAM_DENY_ADMIN:-}" == true ]]; then
    attachment="cloudresourcemanager.googleapis.com/projects/${project}"
    rows="$("${G[@]}" iam policies list --attachment-point="${attachment}" --kind=denypolicies \
      --verbosity=error --format='value(name.basename(),createTime)')"
    while read -r id made; do
      [[ -n "${id}" ]] || continue
      by_run "${id}" "${made}" || continue
      act "deny policy" "${id}" "${G[@]}" iam policies delete "${id}" --attachment-point="${attachment}" --kind=denypolicies
    done <<<"${rows}"
  fi
  if [[ -n "${E2E_BILLING_ACCOUNT:-}" ]]; then
    billing="${E2E_BILLING_ACCOUNT#billingAccounts/}"
    rows="$("${G_BASE[@]}" logging sinks list --billing-account="${billing}" --verbosity=error --format='value(name,createTime)')"
    while read -r id made; do
      [[ -n "${id}" ]] || continue
      by_run "${id}" "${made}" || continue
      act "billing account log sink" "${id}" "${G_BASE[@]}" logging sinks delete "${id}" --billing-account="${billing}"
    done <<<"${rows}"
  fi
  rows="$("${G[@]}" logging sinks list --verbosity=error --format='value(name,createTime)')"
  while read -r id made; do
    [[ -n "${id}" ]] || continue
    by_run "${id}" "${made}" || continue
    act "log sink" "${id}" "${G[@]}" logging sinks delete "${id}"
  done <<<"${rows}"
  if [[ "${E2E_DNS_ADMIN:-}" == true ]]; then
    rows="$("${G[@]}" dns response-policies list --verbosity=error --format='value(responsePolicyName)')"
    for name in ${rows}; do
      by_run "${name}" || continue
      act "DNS response policy" "${name}" dns_rp_delete "${name}"
    done
  fi
  if [[ "${mode}" == "list" ]]; then
    echo "sweep: ${found} live-test resource(s) in ${project}"
  else
    echo "sweep: ${found} matched, ${failed} failed"
  fi
  [[ ${failed} -eq 0 ]]
  exit $?
fi

# Artifact Registry: names are projects/P/locations/L/repositories/R.
names="$("${G[@]}" artifacts repositories list --location=all --verbosity=error \
  --filter="$(filter labels /)" --format='value(name)')"
for name in ${names}; do
  loc="$(cut -d/ -f4 <<<"${name}")"
  act "Artifact Registry repository" "${name}" "${G[@]}" artifacts repositories delete "${name##*/}" --location "${loc}"
done

# Secret Manager: a regional secret is listed and deleted only through its
# regional endpoint.
for loc in global ${SECRET_REGIONS}; do
  if [[ "${loc}" == "global" ]]; then
    S=("${G[@]}" secrets)
    L=()
  else
    S=(env "CLOUDSDK_API_ENDPOINT_OVERRIDES_SECRETMANAGER=https://secretmanager.${loc}.rep.googleapis.com/" "${G[@]}" secrets)
    L=(--location "${loc}")
  fi
  names="$("${S[@]}" list ${L[@]+"${L[@]}"} --verbosity=error --filter="$(filter labels /)" --format='value(name)')"
  for name in ${names}; do
    act "Secret Manager secret" "${name}" "${S[@]}" delete "${name##*/}" ${L[@]+"${L[@]}"}
  done
done

# Cloud SQL: names are bare instance names.
names="$("${G[@]}" sql instances list --verbosity=error \
  --filter="$(filter settings.userLabels ^)" --format='value(name)')"
for name in ${names}; do
  act "Cloud SQL instance" "${name}" "${G[@]}" sql instances delete "${name}"
done

# IAM service accounts: by the run's name only (no labels, no creation
# time). Listed only where the account may manage them.
if [[ "${E2E_SERVICE_ACCOUNT_ADMIN:-}" == true ]]; then
  emails="$("${G[@]}" iam service-accounts list --verbosity=error --format='value(email)')"
  for email in ${emails}; do
    by_run "${email%%@*}" || continue
    act "service account" "${email}" "${G[@]}" iam service-accounts delete "${email}"
  done
fi

# Compute Engine: by name only (these take no labels), and by
# creationTimestamp; what is in a network goes before the network.
cfilter() {
  local f
  if [[ -n "${run}" ]]; then f="name~^${run}-"; else f="name~^${PREFIX}"; fi
  if [[ "${mode}" == "sweep" && -z "${run}" ]]; then
    f="(${f}) AND creationTimestamp<${cutoff}"
  fi
  echo "${f}"
}
# scope REGION ZONE: the location flag for a regional, zonal or global one.
scope() {
  if [[ -n "$1" ]]; then echo "--region=$1"
  elif [[ -n "$2" ]]; then echo "--zone=$2"
  else echo "--global"; fi
}
# assoc_scope REGION: the policy-location flag of the associations commands.
assoc_scope() {
  if [[ -n "$1" ]]; then echo "--firewall-policy-region=$1"; else echo "--global-firewall-policy"; fi
}
rows="$("${G[@]}" compute network-firewall-policies list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  # A policy with a network attached cannot be deleted: remove its
  # associations first (the describe output lists them).
  if [[ "${mode}" != "list" && ${dry} -eq 0 ]]; then
    attached="$("${G[@]}" compute network-firewall-policies describe "${name}" "$(scope "${region}" "")" --verbosity=error \
      --flatten='associations[]' --format='value(associations.name)' </dev/null)"
    while read -r assoc; do
      [[ -n "${assoc}" ]] || continue
      act "firewall policy association" "${name}/${assoc} ${region:-global}" "${G[@]}" compute network-firewall-policies associations delete \
        --firewall-policy="${name}" --name="${assoc}" "$(assoc_scope "${region}")"
    done <<<"${attached}"
  fi
  act "network firewall policy" "${name} ${region:-global}" "${G[@]}" compute network-firewall-policies delete "${name}" "$(scope "${region}" "")"
done <<<"${rows}"

# Network Security address groups (a project's; an organization's are never
# made live): names are projects/P/locations/L/addressGroups/A.
for loc in global ${ADDRESS_GROUP_REGIONS}; do
  names="$("${G[@]}" network-security address-groups list --location="${loc}" --verbosity=error \
    --filter="$(filter labels /)" --format='value(name)')"
  for name in ${names}; do
    act "address group" "${name}" "${G[@]}" network-security address-groups delete "${name##*/}" --location="${loc}"
  done
done

# Network Security security profile groups, then the security profiles
# they hold (a project's; an organization's are never made live), by the
# run's name: gcloud knows only an organization's, so through the API.
# Names are projects/P/locations/global/securityProfile{Group}s/S.
ns_api() { # ns_api METHOD NAME
  local body
  body="$(curl -sS --fail-with-body -X "$1" -H "Authorization: Bearer $("${G[@]}" auth print-access-token)" \
    "https://networksecurity.googleapis.com/v1/$2")" || { echo "sweep: $1 $2 failed: ${body}" >&2; return 1; }
  printf '%s\n' "${body}"
}
ns_delete() { # ns_delete NAME: delete and wait for the operation (a group
  # must be gone before its profiles can go).
  local op fin
  op="$(ns_api DELETE "$1" | jq -r '.name')" || return 1
  for _ in $(seq 1 60); do
    fin="$(ns_api GET "${op}" | jq -r '.done // false')" || return 1
    if [[ "${fin}" == true ]]; then
      ns_api GET "${op}" | jq -e 'has("error") | not' >/dev/null
      return
    fi
    sleep 5
  done
  return 1
}
for kind in securityProfileGroups securityProfiles; do
  rows="$(ns_api GET "projects/${project}/locations/global/${kind}?pageSize=1000" \
    | jq -r --arg k "${kind}" '.[$k][]? | "\(.name) \(.createTime)"')"
  while read -r name made; do
    [[ -n "${name}" ]] || continue
    by_run "${name##*/}" "${made}" || continue
    act "${kind%s}" "${name}" ns_delete "${name}"
  done <<<"${rows}"
done
# Gateway security policy rules (NetworkSecurityGatewaySecurityPolicyRule,
# a discokind kind under a policy, so not in discokinds.tsv): a run's
# rules in every policy in us-central1 (gateway security policies have no
# global location), before the discokind loop below deletes the run's
# policies (a policy with rules cannot go).
rows="$(ns_api GET "projects/${project}/locations/us-central1/gatewaySecurityPolicies?pageSize=1000" \
  | jq -r '.gatewaySecurityPolicies[]?.name')"
while read -r policy; do
  [[ -n "${policy}" ]] || continue
  rules="$(ns_api GET "${policy}/rules?pageSize=1000" | jq -r '.gatewaySecurityPolicyRules[]? | "\(.name) \(.createTime)"')"
  while read -r name made; do
    [[ -n "${name}" ]] || continue
    by_run "${name##*/}" "${made}" || continue
    act "gateway security policy rule" "${name}" ns_delete "${name}"
  done <<<"${rules}"
done <<<"${rows}"
# The discokind kinds (hack/live/discokinds.tsv, generated): each
# collection under the project, by the run's name; an ID that takes no
# dashes (cce11091530a3f2...) is read as the run's name with them. A
# soft-deleted resource is already gone.
disco_api() { # disco_api METHOD URL [JSON]
  local body data=()
  [[ -z "${3:-}" ]] || data=(-H "Content-Type: application/json" -d "$3")
  body="$(curl -sS --fail-with-body -X "$1" -H "Authorization: Bearer $("${G[@]}" auth print-access-token)" ${data[@]+"${data[@]}"} "$2")" \
    || { printf '%s\n' "${body}"; echo "sweep: $1 $2 failed: ${body}" >&2; return 22; }
  printf '%s\n' "${body}"
}
disco_delete() { # disco_delete BASE NAME [VERB]: delete, and wait if it answers an operation
  local op name self fin verb="${3:--}"
  case "${verb}" in
    -) op="$(disco_api DELETE "$1$2")" || return 1 ;;
    *'[]') op="$(disco_api POST "$1${2%/*}:${verb%\[\]}" "$(jq -nc --arg n "$2" '{names: [$n]}')")" || return 1 ;;
    *) op="$(disco_api POST "$1$2:${verb}" '{}')" || return 1 ;;
  esac
  # A Compute Engine operation: status until DONE, at its selfLink.
  self="$(jq -r 'if (.kind == "compute#operation" and .status != "DONE") then .selfLink else "" end' <<<"${op}")"
  if [[ -n "${self}" ]]; then
    for _ in $(seq 1 60); do
      fin="$(disco_api GET "${self}" | jq -r '.status')" || return 1
      [[ "${fin}" == DONE ]] && return 0
      sleep 5
    done
    return 1
  fi
  name="$(jq -r 'if (.done == false and (.name // "" | test("/operations/|^operations/"))) then .name else "" end' <<<"${op}")"
  [[ -n "${name}" ]] || return 0
  for _ in $(seq 1 60); do
    fin="$(disco_api GET "$1${name}" | jq -r '.done // false')" || return 1
    [[ "${fin}" == true ]] && return 0
    sleep 5
  done
  return 1
}
# Network Services gateways (NetworkServicesGateway) before the loop
# deletes the gateway security policies a Secure Web Proxy uses (a policy
# in use cannot go), in us-central1 (a Secure Web Proxy's) and global (an
# OPEN_MESH gateway's), by the run's name. While the kind's test skips
# live (its live-skip: the API is off in the project, and listing is then
# a 403), no test made one: left alone, as the discokind loop does.
gw_locs="us-central1 global"
if compgen -G "${HERE}/../../pkg/controller/direct/networkservices/discokindtest/testdata/discokind/NetworkServicesGateway/live-skip" >/dev/null; then
  gw_locs=""
fi
for loc in ${gw_locs}; do
  rows="$(disco_api GET "https://networkservices.googleapis.com/v1/projects/${project}/locations/${loc}/gateways?pageSize=1000" \
    | jq -r '.gateways[]? | "\(.name) \(.createTime // "-")"')"
  while read -r name made; do
    [[ -n "${name}" ]] || continue
    [[ "${made}" != "-" ]] || made=""
    by_run "${name##*/}" "${made}" || continue
    act "Network Services gateway" "${name}" disco_delete "https://networkservices.googleapis.com/v1/" "${name}"
  done <<<"${rows}"
done
# Dataplex zones and their assets (DataplexZone, DataplexAsset, under a
# lake, so not in discokinds.tsv) before the loop below deletes the run's
# lakes (a lake with zones cannot go): every zone of a run's lake in
# us-central1, the tests' region, its assets first.
dp="https://dataplex.googleapis.com/v1/"
if ! compgen -G "${HERE}/../../pkg/controller/direct/dataplex/discokindtest/testdata/discokind/DataplexLake/live-skip" >/dev/null; then
  lakes="$(disco_api GET "${dp}projects/${project}/locations/us-central1/lakes?pageSize=1000" \
    | jq -r '.lakes[]? | "\(.name) \(.createTime // "-")"')"
  while read -r lake made; do
    [[ -n "${lake}" ]] || continue
    [[ "${made}" != "-" ]] || made=""
    by_run "${lake##*/}" "${made}" || continue
    zones="$(disco_api GET "${dp}${lake}/zones?pageSize=1000" | jq -r '.zones[]?.name')"
    while read -r zone; do
      [[ -n "${zone}" ]] || continue
      assets="$(disco_api GET "${dp}${zone}/assets?pageSize=1000" | jq -r '.assets[]?.name')"
      while read -r asset; do
        [[ -n "${asset}" ]] || continue
        act "Dataplex asset" "${asset}" disco_delete "${dp}" "${asset}"
      done <<<"${assets}"
      act "Dataplex zone" "${zone}" disco_delete "${dp}" "${zone}"
    done <<<"${zones}"
  done <<<"${lakes}"
fi
# Binary Authorization platform policies (BinaryAuthorizationPlatformPolicy,
# under a platform, so not in discokinds.tsv): GKE's, by the run's name,
# unless the kind's test skips live.
bina="https://binaryauthorization.googleapis.com/v1/"
if ! compgen -G "${HERE}/../../pkg/controller/direct/binaryauthorization/discokindtest/testdata/discokind/BinaryAuthorizationPlatformPolicy/live-skip" >/dev/null; then
  rows="$(disco_api GET "${bina}projects/${project}/platforms/gke/policies?pageSize=1000" \
    | jq -r '.platformPolicies[]? | "\(.name) \(.updateTime // "-")"')"
  while read -r name made; do
    [[ -n "${name}" ]] || continue
    [[ "${made}" != "-" ]] || made=""
    by_run "${name##*/}" "${made}" || continue
    act "Binary Authorization platform policy" "${name}" disco_delete "${bina}" "${name}"
  done <<<"${rows}"
fi
while IFS=$'\t' read -r dkind base coll field soft verb; do
  [[ -n "${dkind}" && "${dkind}" != \#* ]] || continue
  # A kind whose test never runs live (its fixtures' live-skip) makes
  # nothing to sweep, and listing its collection may need a permission the
  # live-test account is not given (a preview API's, BYOIP's): left alone,
  # as the deny policies and mute configs are.
  if compgen -G "${HERE}/../../pkg/controller/direct/*/discokindtest/testdata/discokind/${dkind}/live-skip" >/dev/null; then
    continue
  fi
  coll="${coll//\{project\}/${project}}"
  softf="${soft%%=*}" softv="${soft#*=}"
  rows="$(disco_api GET "${base}${coll}?pageSize=1000" \
    | jq -r --arg f "${field}" --arg s "${softf}" '.[$f][]? | "\(.name) \(.createTime // "-") \(if $s == "-" then "-" else (getpath($s | split(".")) // "-") end)"')"
  while read -r name made state; do
    [[ -n "${name}" ]] || continue
    [[ "${soft}" == "-" || "${state}" != "${softv}" ]] || continue
    [[ "${made}" != "-" ]] || made=""
    id="$(sed -E 's/^cce([0-9]{8})([0-9a-f]{4})/cce-\1-\2-/' <<<"${name##*/}")"
    by_run "${id}" "${made}" || continue
    # A Compute Engine name is the bare ID; the item's path is its collection's.
    # (Its creationTimestamp has a local offset, so its age is the run ID's.)
    [[ "${name}" == */* ]] || name="${coll}/${name}"
    act "${dkind}" "${name}" disco_delete "${base}" "${name}" "${verb}"
  done <<<"${rows}"
done <"${HERE}/discokinds.tsv"
# Regional Cloud Armor security policies (ComputeRegionSecurityPolicy, a
# discokind kind that mockgcp serves, so not in discokinds.tsv; its rules,
# ComputeRegionSecurityPolicyRule's, go with the policy), in us-central1,
# by the run's name.
crsp="https://compute.googleapis.com/compute/v1/"
rows="$(disco_api GET "${crsp}projects/${project}/regions/us-central1/securityPolicies?maxResults=500" \
  | jq -r '.items[]?.name')"
while read -r name; do
  [[ -n "${name}" ]] || continue
  by_run "${name}" "" || continue
  act "regional security policy" "${name}" disco_delete "${crsp}" "projects/${project}/regions/us-central1/securityPolicies/${name}"
done <<<"${rows}"
# API Gateway and BigLake, which the loop above leaves alone (their
# kinds' generated tests skip live, or their collections sit under a
# parent) while TestAPIGatewayDeleteGatewayAndConfigTogether, the
# TestBigLake*MissingIs403 tests and the BigLakeDatabase and BigLakeTable
# kind tests make them live: by the run's name, a run's
# gateways in us-central1 (a config a gateway serves cannot go), then every
# config of a run's API (APIGatewayAPIConfig, under an API) and the API
# (Config Connector's APIGatewayAPI; one with configs cannot go: "has
# nested resources"), and a run's BigLake catalogs in us, with their
# databases and tables. A 403 on a list (the API off, or not the
# account's) means no test made one.
ag="https://apigateway.googleapis.com/v1/"
sweep_list() { # sweep_list URL FIELD: "name createTime" rows, none on a 403
  local out
  if out="$(disco_api GET "$1")"; then
    jq -r --arg f "$2" '.[$f][]? | "\(.name) \(.createTime // "-")"' <<<"${out}"
  elif ! jq -e '.error.code == 403' >/dev/null 2>&1 <<<"${out}"; then
    echo "  FAILED to list $1: ${out}" >&2
    return 1
  fi
}
rows="$(sweep_list "${ag}projects/${project}/locations/us-central1/gateways?pageSize=1000" gateways)" || failed=$((failed + 1))
while read -r name made; do
  [[ -n "${name}" ]] || continue
  [[ "${made}" != "-" ]] || made=""
  by_run "${name##*/}" "${made}" || continue
  act "API Gateway gateway" "${name}" disco_delete "${ag}" "${name}"
done <<<"${rows}"
rows="$(sweep_list "${ag}projects/${project}/locations/global/apis?pageSize=1000" apis)" || failed=$((failed + 1))
while read -r agapi made; do
  [[ -n "${agapi}" ]] || continue
  [[ "${made}" != "-" ]] || made=""
  by_run "${agapi##*/}" "${made}" || continue
  configs="$(disco_api GET "${ag}${agapi}/configs?pageSize=1000" | jq -r '.apiConfigs[]?.name')"
  while read -r config; do
    [[ -n "${config}" ]] || continue
    act "API Gateway config" "${config}" disco_delete "${ag}" "${config}"
  done <<<"${configs}"
  act "API Gateway API" "${agapi}" disco_delete "${ag}" "${agapi}"
done <<<"${rows}"
bl="https://biglake.googleapis.com/v1/"
rows="$(sweep_list "${bl}projects/${project}/locations/us/catalogs?pageSize=1000" catalogs)" || failed=$((failed + 1))
while read -r name made; do
  [[ -n "${name}" ]] || continue
  [[ "${made}" != "-" ]] || made=""
  # A catalog ID has no dashes (cce11141216dd17...): read as the run's name.
  id="$(sed -E 's/^cce([0-9]{8})([0-9a-f]{4})/cce-\1-\2-/' <<<"${name##*/}")"
  by_run "${id}" "${made}" || continue
  # Its tables, then its databases, first (the BigLakeDatabase and
  # BigLakeTable tests make them only in a run's catalogs).
  dbs="$(sweep_list "${bl}${name}/databases?pageSize=1000" databases)" || failed=$((failed + 1))
  while read -r db _; do
    [[ -n "${db}" ]] || continue
    tables="$(sweep_list "${bl}${db}/tables?pageSize=1000" tables)" || failed=$((failed + 1))
    while read -r table _; do
      [[ -n "${table}" ]] || continue
      act "BigLake table" "${table}" disco_delete "${bl}" "${table}"
    done <<<"${tables}"
    act "BigLake database" "${db}" disco_delete "${bl}" "${db}"
  done <<<"${dbs}"
  act "BigLake catalog" "${name}" disco_delete "${bl}" "${name}"
done <<<"${rows}"
# The project's fleet, when a live GKEHubRolloutSequence test made it (it
# then carries the run's labels; pkg/controller/direct/gkehub/fleet_test.go),
# after the rollout sequences that name it. A fleet without our labels is
# the project's own and is left alone. A project has at most one,
# "default"; none (404), or no GKE Hub for the account (403: then no test
# of ours made one either), is nothing to sweep.
fleet="projects/${project}/locations/global/fleets/default"
if body="$(disco_api GET "https://gkehub.googleapis.com/v1/${fleet}" 2>/dev/null)"; then
  read -r e2e frun made fstate < <(jq -r '"\(.labels["cce-e2e"] // "-") \(.labels["cce-run"] // "-") \(.createTime // "-") \(.state.code // "-")"' <<<"${body}")
  if [[ "${e2e}" == true && "${fstate}" != DELETING ]]; then
    [[ "${made}" != "-" ]] || made=""
    if by_run "${frun}-fleet" "${made}"; then
      act fleet "${fleet}" disco_delete "https://gkehub.googleapis.com/v1/" "${fleet}"
    fi
  fi
else
  code="$(jq -r '.error.code // "-"' <<<"${body}" 2>/dev/null || echo -)"
  if [[ "${code}" != 404 && "${code}" != 403 ]]; then
    echo "  FAILED to read the fleet ${fleet}: ${body}" >&2
    failed=$((failed + 1))
  fi
fi
# Service attachments (the ComputeServiceAttachmentFields test's), then
# forwarding rules, by name, before the backend services and subnets they
# use.
rows="$("${G[@]}" compute service-attachments list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "service attachment" "${name} ${region}" "${G[@]}" compute service-attachments delete "${name}" --region="${region}"
done <<<"${rows}"
rows="$("${G[@]}" compute forwarding-rules list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "forwarding rule" "${name} ${region:-global}" "${G[@]}" compute forwarding-rules delete "${name}" "$(scope "${region}" "")"
done <<<"${rows}"
rows="$("${G[@]}" compute backend-services list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "backend service" "${name} ${region:-global}" "${G[@]}" compute backend-services delete "${name}" "$(scope "${region}" "")"
done <<<"${rows}"
rows="$("${G[@]}" compute health-checks list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "health check" "${name} ${region:-global}" "${G[@]}" compute health-checks delete "${name}" "$(scope "${region}" "")"
done <<<"${rows}"
rows="$("${G[@]}" compute network-endpoint-groups list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename(),zone.basename())')"
while read -r name region zone; do
  [[ -n "${name}" ]] || continue
  act "network endpoint group" "${name} ${region:-${zone:-global}}" "${G[@]}" compute network-endpoint-groups delete "${name}" "$(scope "${region}" "${zone}")"
done <<<"${rows}"
# Autoscalers (the ComputeAutoscaler and ComputeRegionAutoscaler tests'),
# by name, before the managed instance groups they scale; gcloud has no
# autoscaler commands, so through the API's aggregated list, which holds
# zonal and regional autoscalers under zones/* and regions/* keys (selfLinks
# are full URLs, so one delete serves both).
cbase="https://compute.googleapis.com/compute/v1/"
rows="$(disco_api GET "${cbase}projects/${project}/aggregated/autoscalers?maxResults=500" \
  | jq -r '.items[]?.autoscalers[]? | "\(.name) \(.creationTimestamp) \(.selfLink)"')"
while read -r name made self; do
  [[ -n "${name}" ]] || continue
  by_run "${name}" "${made}" || continue
  act "autoscaler" "${name}" disco_delete "" "${self}"
done <<<"${rows}"
# VPN tunnels before the gateways and routers they use.
rows="$("${G[@]}" compute vpn-tunnels list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "VPN tunnel" "${name} ${region}" "${G[@]}" compute vpn-tunnels delete "${name}" --region="${region}"
done <<<"${rows}"
rows="$("${G[@]}" compute vpn-gateways list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "HA VPN gateway" "${name} ${region}" "${G[@]}" compute vpn-gateways delete "${name}" --region="${region}"
done <<<"${rows}"
# externalVpnGateways.list refuses a name~ filter (a 400, "Invalid list
# filter expression", seen live), so the names and ages are matched here
# as cfilter would.
rows="$("${G[@]}" compute external-vpn-gateways list --verbosity=error --format='value(name,creationTimestamp)')"
while read -r name made; do
  [[ -n "${name}" ]] || continue
  if [[ -n "${run}" ]]; then
    [[ "${name}" == "${run}-"* ]] || continue
  else
    [[ "${name}" == "${PREFIX}"* ]] || continue
    if [[ "${mode}" == "sweep" ]]; then
      [[ "$(date -u -d "${made}" +%s 2>/dev/null || echo 0)" -lt "$(date -u -d "${cutoff}" +%s 2>/dev/null || echo 0)" ]] || continue
    fi
  fi
  act "external VPN gateway" "${name}" "${G[@]}" compute external-vpn-gateways delete "${name}"
done <<<"${rows}"
# Regional addresses (the VPN tunnel test's peer address), by name.
rows="$("${G[@]}" compute addresses list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "address" "${name} ${region:-global}" "${G[@]}" compute addresses delete "${name}" "$(scope "${region}" "")"
done <<<"${rows}"
# The Cloud Routers a Secure Web Proxy makes (swg-autogen-router-..., with
# a Cloud NAT) in a run's network: the API keeps them after the last
# gateway goes, and the network cannot go while they are there. Found by
# their network's name (the run's), after the gateways above.
rows="$("${G[@]}" compute routers list --verbosity=error \
  --filter='name~^swg-autogen-router-' --format='value(name,region.basename(),network.basename())')"
while read -r name region net; do
  [[ -n "${name}" ]] || continue
  by_run "${net}" || continue
  act "Cloud Router" "${name} ${region}" "${G[@]}" compute routers delete "${name}" --region="${region}"
done <<<"${rows}"
rows="$("${G[@]}" compute routers list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "Cloud Router" "${name} ${region}" "${G[@]}" compute routers delete "${name}" --region="${region}"
done <<<"${rows}"
# Workload identity pools: deleting one deletes what is in it (it is kept,
# deleted, for 30 days, and its ID is not reused).
rows="$("${G[@]}" iam workload-identity-pools list --location=global --verbosity=error --format='value(name.basename())')"
for id in ${rows}; do
  by_run "${id}" || continue
  act "workload identity pool" "${id}" "${G[@]}" iam workload-identity-pools delete "${id}" --location=global
done

# IAM deny policies on the project, by the run's name, only where the
# live-test service account may list them (E2E_IAM_DENY_ADMIN=true: Deny
# Admin, which is granted on an organization); without it the IAMDenyPolicy
# test does not run live and there is nothing to sweep.
if [[ "${E2E_IAM_DENY_ADMIN:-}" == true ]]; then
  attachment="cloudresourcemanager.googleapis.com/projects/${project}"
  rows="$("${G[@]}" iam policies list --attachment-point="${attachment}" --kind=denypolicies \
    --verbosity=error --format='value(name.basename(),createTime)')"
  while read -r id made; do
    [[ -n "${id}" ]] || continue
    by_run "${id}" "${made}" || continue
    act "deny policy" "${id}" "${G[@]}" iam policies delete "${id}" --attachment-point="${attachment}" --kind=denypolicies
  done <<<"${rows}"
fi

# IAM v3 policy bindings on the project, by the run's name, only where the
# live-test service account may bind a principal access boundary policy
# (E2E_IAM_POLICY_BINDING_POLICY names it); without it the IAMPolicyBinding
# test does not run live and there is nothing to sweep.
if [[ -n "${E2E_IAM_POLICY_BINDING_POLICY:-}" ]]; then
  iam3_api() { # iam3_api METHOD NAME
    curl -sS --fail-with-body -X "$1" -H "Authorization: Bearer $("${G[@]}" auth print-access-token)" \
      "https://iam.googleapis.com/v3/$2"
  }
  iam3_delete() { # iam3_delete NAME: delete and wait for the operation
    local op fin
    op="$(iam3_api DELETE "$1" | jq -r '.name')" || return 1
    for _ in $(seq 1 60); do
      fin="$(iam3_api GET "${op}" | jq -r '.done // false')" || return 1
      if [[ "${fin}" == true ]]; then
        iam3_api GET "${op}" | jq -e 'has("error") | not' >/dev/null
        return
      fi
      sleep 5
    done
    return 1
  }
  rows="$(iam3_api GET "projects/${project}/locations/global/policyBindings?pageSize=1000" \
    | jq -r '.policyBindings[]? | "\(.name) \(.createTime)"')"
  while read -r name made; do
    [[ -n "${name}" ]] || continue
    by_run "${name##*/}" "${made}" || continue
    act "policy binding" "${name}" iam3_delete "${name}"
  done <<<"${rows}"
fi

# Log sinks of the billing account in E2E_BILLING_ACCOUNT
# (billingAccounts/{id}), by the run's name, only where the live-test
# service account administers logging on it; without it the
# LoggingBillingAccountSink test does not run live and there is nothing to
# sweep.
if [[ -n "${E2E_BILLING_ACCOUNT:-}" ]]; then
  billing="${E2E_BILLING_ACCOUNT#billingAccounts/}"
  rows="$("${G_BASE[@]}" logging sinks list --billing-account="${billing}" --verbosity=error --format='value(name,createTime)')"
  while read -r id made; do
    [[ -n "${id}" ]] || continue
    by_run "${id}" "${made}" || continue
    act "billing account log sink" "${id}" "${G_BASE[@]}" logging sinks delete "${id}" --billing-account="${billing}"
  done <<<"${rows}"
fi

# Log sinks of the project (a live LoggingLogSink test's), by the run's
# name, and of the logging test folder in E2E_LOGGING_FOLDER (folders/{id},
# on which the live-test service account administers logging), where it
# is set; without it the folder's LoggingLogSink test does not run live.
rows="$("${G[@]}" logging sinks list --verbosity=error --format='value(name,createTime)')"
while read -r id made; do
  [[ -n "${id}" ]] || continue
  by_run "${id}" "${made}" || continue
  act "log sink" "${id}" "${G[@]}" logging sinks delete "${id}"
done <<<"${rows}"
if [[ -n "${E2E_LOGGING_FOLDER:-}" ]]; then
  folder="${E2E_LOGGING_FOLDER#folders/}"
  rows="$("${G_BASE[@]}" logging sinks list --folder="${folder}" --verbosity=error --format='value(name,createTime)')"
  while read -r id made; do
    [[ -n "${id}" ]] || continue
    by_run "${id}" "${made}" || continue
    act "folder log sink" "${id}" "${G_BASE[@]}" logging sinks delete "${id}" --folder="${folder}"
  done <<<"${rows}"
fi

# Security Command Center mute configs of the project, by the run's name,
# only where Security Command Center is active for the project and the
# live-test service account may list them (E2E_SECURITY_CENTER=true);
# without it the SecurityCenterMuteConfig test does not run live.
if [[ "${E2E_SECURITY_CENTER:-}" == true ]]; then
  rows="$("${G[@]}" scc muteconfigs list --project="${project}" --verbosity=error \
    --format='value(name.basename(),createTime)')"
  while read -r id made; do
    [[ -n "${id}" ]] || continue
    by_run "${id}" "${made}" || continue
    act "mute config" "${id}" "${G[@]}" scc muteconfigs delete "${id}" --project="${project}"
  done <<<"${rows}"
fi

# Cloud DNS response policies, by the run's name, before the networks they
# are bound to (a bound network cannot be deleted), only where the project
# has Cloud DNS for the live-test service account (E2E_DNS_ADMIN=true:
# dns.googleapis.com on and roles/dns.admin); without it the
# DNSResponsePolicy test does not run live and there is nothing to sweep.
# A policy's rules (DNSResponsePolicyRule's) go first, since a policy with
# rules cannot be deleted; then it is unbound from its networks, as the
# controller does, and deleted.
if [[ "${E2E_DNS_ADMIN:-}" == true ]]; then
  rows="$("${G[@]}" dns response-policies list --verbosity=error --format='value(responsePolicyName)')"
  for name in ${rows}; do
    by_run "${name}" || continue
    act "DNS response policy" "${name}" dns_rp_delete "${name}"
  done
fi

# Apigee NAT addresses (the ApigeeNATAddress test's), by the run's name,
# only on the instance E2E_APIGEE_INSTANCE names (organizations/O/instances/I);
# without it the test does not run live and there is no instance to list.
if [[ -n "${E2E_APIGEE_INSTANCE:-}" ]]; then
  apigeebase="https://apigee.googleapis.com/v1/${E2E_APIGEE_INSTANCE}/natAddresses"
  rows="$(disco_api GET "${apigeebase}" | jq -r '.natAddresses[]? | .name')"
  for name in ${rows}; do
    by_run "${name##*/}" || continue
    act "Apigee NAT address" "${name}" disco_api DELETE "${apigeebase}/${name##*/}"
  done
fi

# Spanner user-managed instance configurations (the SpannerInstanceConfig
# test's), by the run's name after "custom-", only where the live-test
# account has Spanner (E2E_SPANNER=true: spanner.googleapis.com on and
# roles/spanner.admin); without it the test does not run live.
if [[ "${E2E_SPANNER:-}" == true ]]; then
  rows="$("${G[@]}" spanner instance-configs list --verbosity=error --filter='configType=USER_MANAGED' --format='value(name.basename())')"
  for name in ${rows}; do
    by_run "${name#custom-}" || continue
    act "Spanner instance config" "${name}" "${G[@]}" spanner instance-configs delete "${name}"
  done
fi

# Data Catalog entry groups (deleted with force, their entries and tags
# with them) and tag templates (the DataCatalogTag test's), by the run's
# name with its dashes as underscores (their IDs take no dashes), only
# where the live-test account has Data Catalog (E2E_DATA_CATALOG=true:
# datacatalog.googleapis.com on and roles/datacatalog.admin); without it
# the test does not run live. Tag templates have no list call, so they
# are found with a catalog search.
if [[ "${E2E_DATA_CATALOG:-}" == true ]]; then
  dcbase="https://datacatalog.googleapis.com/v1"
  rows="$(disco_api GET "${dcbase}/projects/${project}/locations/us-central1/entryGroups?pageSize=1000" | jq -r '.entryGroups[]? | .name')"
  for name in ${rows}; do
    leaf="${name##*/}"
    by_run "${leaf//_/-}" || continue
    act "Data Catalog entry group" "${name}" disco_api DELETE "${dcbase}/${name}?force=true"
  done
  rows="$(curl -sS --fail-with-body -X POST -H "Authorization: Bearer $("${G[@]}" auth print-access-token)" \
    -H "Content-Type: application/json" "${dcbase}/catalog:search" \
    -d "{\"scope\":{\"includeProjectIds\":[\"${project}\"]},\"query\":\"type=tag_template\",\"pageSize\":500}" \
    | jq -r '.results[]? | .relativeResourceName')"
  for name in ${rows}; do
    leaf="${name##*/}"
    by_run "${leaf//_/-}" || continue
    act "Data Catalog tag template" "${name}" disco_api DELETE "${dcbase}/${name}?force=true"
  done
fi

# Vertex AI reasoning engines (the AIPlatformReasoningEngine test's), by
# the run's display name (the ID is the API's), only where the live-test
# account has Vertex AI (E2E_VERTEX_AI=true: aiplatform.googleapis.com on
# and roles/aiplatform.user); without it the test does not run live.
if [[ "${E2E_VERTEX_AI:-}" == true ]]; then
  for region in us-central1; do
    rebase="https://${region}-aiplatform.googleapis.com/v1/projects/${project}/locations/${region}/reasoningEngines"
    rows="$(disco_api GET "${rebase}?pageSize=100" | jq -r '.reasoningEngines[]? | "\(.name) \(.displayName) \(.createTime)"')"
    while read -r name display made; do
      [[ -n "${name}" ]] || continue
      by_run "${display}" "${made}" || continue
      act "reasoning engine" "${name}" disco_api DELETE "https://${region}-aiplatform.googleapis.com/v1/${name}"
    done <<<"${rows}"
  done
fi

# BigQuery datasets (the IAMMember and BigQueryDataset tests'), by the run's name with its
# dashes as underscores (a dataset ID takes no dashes), their tables with
# them, only where the live-test account has BigQuery
# (E2E_BIGQUERY_ADMIN=true); without it the test does not run live.
if [[ "${E2E_BIGQUERY_ADMIN:-}" == true ]]; then
  bqbase="https://bigquery.googleapis.com/bigquery/v2/projects/${project}/datasets"
  rows="$(disco_api GET "${bqbase}?maxResults=1000" | jq -r '.datasets[]? | .datasetReference.datasetId')"
  for id in ${rows}; do
    by_run "${id//_/-}" || continue
    act "BigQuery dataset" "${id}" disco_api DELETE "${bqbase}/${id}?deleteContents=true"
  done
fi

# Cloud Run services, every region.
rows="$("${G[@]}" run services list --verbosity=error \
  --format='value(metadata.name,metadata.labels."cloud.googleapis.com/location",metadata.creationTimestamp)')"
while read -r name region made; do
  [[ -n "${name}" ]] || continue
  by_run "${name}" "${made}" || continue
  act "Cloud Run service" "${name} ${region}" "${G[@]}" run services delete "${name}" --region="${region}"
done <<<"${rows}"

# Cloud Run worker pools (RunWorkerPool's test), in us-central1, the test's
# region, by name, through the v2 API (gcloud lists them only in beta).
rows="$(disco_api GET "https://run.googleapis.com/v2/projects/${project}/locations/us-central1/workerPools?pageSize=1000" \
  | jq -r '.workerPools[]? | "\(.name) \(.createTime // "-")"')"
while read -r name made; do
  [[ -n "${name}" ]] || continue
  [[ "${made}" != "-" ]] || made=""
  by_run "${name##*/}" "${made}" || continue
  act "Cloud Run worker pool" "${name}" disco_delete "https://run.googleapis.com/v2/" "${name}"
done <<<"${rows}"

# Cloud Run jobs (RunJob's test), every region, by name.
rows="$("${G[@]}" run jobs list --verbosity=error \
  --format='value(metadata.name,metadata.labels."cloud.googleapis.com/location",metadata.creationTimestamp)')"
while read -r name region made; do
  [[ -n "${name}" ]] || continue
  by_run "${name}" "${made}" || continue
  act "Cloud Run job" "${name} ${region}" "${G[@]}" run jobs delete "${name}" --region="${region}"
done <<<"${rows}"

# Log buckets (a live LoggingLink test's, with Log Analytics on), global,
# by the run's name, links first (deleting a link is an operation). A
# deleted bucket stays DELETE_REQUESTED for seven days: already gone. An
# account that may not list log buckets (403) made none: nothing to sweep.
# Names are projects/P/locations/global/buckets/B.
lbase="https://logging.googleapis.com/v2/"
if body="$(disco_api GET "${lbase}projects/${project}/locations/global/buckets?pageSize=1000" 2>/dev/null)"; then
  rows="$(jq -r '.buckets[]? | select(.lifecycleState == "ACTIVE") | "\(.name) \(.createTime // "-")"' <<<"${body}")"
  while read -r name made; do
    [[ -n "${name}" ]] || continue
    [[ "${made}" != "-" ]] || made=""
    by_run "${name##*/}" "${made}" || continue
    links="$(disco_api GET "${lbase}${name}/links" | jq -r '.links[]? | select(.lifecycleState != "DELETE_REQUESTED") | .name')"
    for link in ${links}; do
      act "log bucket link" "${link}" disco_delete "${lbase}" "${link}"
    done
    act "log bucket" "${name}" disco_api DELETE "${lbase}${name}"
  done <<<"${rows}"
else
  code="$(jq -r '.error.code // "-"' <<<"${body}" 2>/dev/null || echo -)"
  if [[ "${code}" != 403 ]]; then
    echo "  FAILED to list log buckets: ${body}" >&2
    failed=$((failed + 1))
  fi
fi

# Cloud Storage: buckets by the run's name prefix (bucket names are
# global), aged by their creation time; rm -r takes their objects too.
rows="$("${G[@]}" storage buckets list --verbosity=error --format='value(name,creation_time)')"
while read -r name made; do
  [[ -n "${name}" ]] || continue
  if [[ -n "${run}" ]]; then
    [[ "${name}" == "${run}-"* ]] || continue
  else
    [[ "${name}" == "${PREFIX}"* ]] || continue
    if [[ "${mode}" == "sweep" ]]; then
      [[ "${made:0:19}Z" < "${cutoff}" ]] || continue
    fi
  fi
  act "Cloud Storage bucket" "gs://${name}" "${G[@]}" storage rm -r "gs://${name}"
done <<<"${rows}"

# Disks, zonal and regional (the resource policy attachment tests make
# them), by name, before the resource policies they hold; then the
# resource policies. (Commas, not tabs: a regional disk has no zone, and
# read would shift an empty field.)
rows="$("${G[@]}" compute disks list --verbosity=error \
  --filter="$(cfilter)" --format='csv[no-heading](name,region.basename(),zone.basename())')"
while IFS=, read -r name region zone; do
  [[ -n "${name}" ]] || continue
  act "disk" "${name} ${region}${zone}" "${G[@]}" compute disks delete "${name}" "$(scope "${region}" "${zone}")"
done <<<"${rows}"
rows="$("${G[@]}" compute resource-policies list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "resource policy" "${name} ${region}" "${G[@]}" compute resource-policies delete "${name}" --region="${region}"
done <<<"${rows}"
# Managed instance groups (the per-instance config tests make a regional
# and a zonal one), by name; deleting a group deletes its instances. Then any instance
# and instance template of a run left behind, before their subnets.
# (Commas, not tabs: a regional group has no zone, and read would shift an
# empty field.)
rows="$("${G[@]}" compute instance-groups managed list --verbosity=error \
  --filter="$(cfilter)" --format='csv[no-heading](name,region.basename(),zone.basename())')"
while IFS=, read -r name region zone; do
  [[ -n "${name}" ]] || continue
  act "managed instance group" "${name} ${region:-${zone}}" "${G[@]}" compute instance-groups managed delete "${name}" "$(scope "${region}" "${zone}")"
done <<<"${rows}"
rows="$("${G[@]}" compute instances list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,zone.basename())')"
while read -r name zone; do
  [[ -n "${name}" ]] || continue
  act "instance" "${name} ${zone}" "${G[@]}" compute instances delete "${name}" --zone="${zone}"
done <<<"${rows}"
names="$("${G[@]}" compute instance-templates list --verbosity=error --filter="$(cfilter)" --format='value(name)')"
for name in ${names}; do
  act "instance template" "${name}" "${G[@]}" compute instance-templates delete "${name}" --global
done

# VPC firewall rules (the mutation matrix, pkg/controller/direct/kccmatrix),
# by name: a rule left in a run's network keeps the network from going.
names="$("${G[@]}" compute firewall-rules list --verbosity=error --filter="$(cfilter)" --format='value(name)')"
for name in ${names}; do
  act "firewall rule" "${name}" "${G[@]}" compute firewall-rules delete "${name}"
done

# Subnets (a live test's Setup makes them for the network attachments and
# instance templates it tests), by name, before their networks.
rows="$("${G[@]}" compute networks subnets list --verbosity=error \
  --filter="$(cfilter)" --format='value(name,region.basename())')"
while read -r name region; do
  [[ -n "${name}" ]] || continue
  act "subnet" "${name} ${region}" "${G[@]}" compute networks subnets delete "${name}" --region="${region}"
done <<<"${rows}"
names="$("${G[@]}" compute networks list --verbosity=error --filter="$(cfilter)" --format='value(name)')"
for name in ${names}; do
  act "VPC network" "${name}" "${G[@]}" compute networks delete "${name}"
done

# Compute Engine project metadata: keys are named <run ID>-<base>; a key
# has no creation time, so its age is the run ID's (cce-MMDDhhmm-xxxx, UTC,
# this year).
keys="$("${G[@]}" compute project-info describe --verbosity=error \
  --flatten=commonInstanceMetadata.items --format='value(commonInstanceMetadata.items.key)')"
for key in ${keys}; do
  if [[ -n "${run}" ]]; then
    [[ "${key}" == "${run}-"* ]] || continue
  else
    [[ "${key}" =~ ^${PREFIX}([0-9]{2})([0-9]{2})([0-9]{2})([0-9]{2})-[0-9a-f]+- ]] || continue
    if [[ "${mode}" == "sweep" ]]; then
      made="$(date -u +%Y)-${BASH_REMATCH[1]}-${BASH_REMATCH[2]}T${BASH_REMATCH[3]}:${BASH_REMATCH[4]}:00Z"
      [[ "${made}" < "${cutoff}" ]] || continue
    fi
  fi
  act "project metadata key" "${key}" "${G[@]}" compute project-info remove-metadata --keys="${key}"
done

# Cloud Endpoints services (EndpointsService), by the run's name: services
# are named <run ID>-<base>.endpoints.<project>.cloud.goog, through the
# API (gcloud lists by consumer too). A deleted service is not listed (the
# API keeps its name for 30 days). A 403 (Service Management off in the
# project, or not the account's) means no test made one.
sm_api() { # sm_api METHOD PATH
  curl -sS --fail-with-body -X "$1" -H "Authorization: Bearer $("${G[@]}" auth print-access-token)" \
    "https://servicemanagement.googleapis.com/v1/$2"
}
if out="$(sm_api GET "services?producerProjectId=${project}&pageSize=500")"; then
  names="$(jq -r '.services[]?.serviceName' <<<"${out}")"
  for name in ${names}; do
    [[ "${name}" == *".endpoints.${project}.cloud.goog" ]] || continue
    by_run "${name%%.*}" || continue
    act "endpoints service" "${name}" "${G[@]}" endpoints services delete "${name}" --async
  done
elif jq -e '.error.code == 403' >/dev/null 2>&1 <<<"${out}"; then
  echo "  no Service Management for the account in ${project}: no endpoints services to sweep"
else
  echo "  FAILED to list endpoints services: ${out}" >&2
  failed=$((failed + 1))
fi

# Pub/Sub subscriptions (PubSubSubscriptionFields' test), by the run's
# name, before their topics.
rows="$("${G[@]}" pubsub subscriptions list --verbosity=error --format='value(name.basename())')"
for name in ${rows}; do
  by_run "${name}" || continue
  act "Pub/Sub subscription" "${name}" "${G[@]}" pubsub subscriptions delete "${name}"
done

# Pub/Sub topics (PubSubTopicFields' and PubSubSubscriptionFields' tests,
# and AssetFeed's), by the run's name.
rows="$("${G[@]}" pubsub topics list --verbosity=error --format='value(name.basename())')"
for name in ${rows}; do
  by_run "${name}" || continue
  act "Pub/Sub topic" "${name}" "${G[@]}" pubsub topics delete "${name}"
done

# Uptime checks (MonitoringUptimeCheckConfigFields' test), by the run's name
# in their display name: the API names a check itself.
while IFS=$'\t' read -r id display; do
  [[ -n "${id}" ]] || continue
  by_run "${display}" || continue
  act "uptime check" "${display} (${id})" "${G[@]}" monitoring uptime delete "${id}" --quiet
done < <("${G[@]}" monitoring uptime list-configs --verbosity=error --format='value[separator="\t"](name.basename(),displayName)')

# Alert policies (MonitoringAlertPolicyFields' test), by the run's name in
# their display name: the API names a policy itself.
while IFS=$'\t' read -r id display; do
  [[ -n "${id}" ]] || continue
  by_run "${display}" || continue
  act "alert policy" "${display} (${id})" "${G[@]}" monitoring policies delete "${id}" --quiet
done < <("${G[@]}" monitoring policies list --verbosity=error --format='value[separator="\t"](name.basename(),displayName)')

# Cloud Armor security policies (ComputeSecurityPolicyFields' test), global,
# by name, only where the run made them (E2E_CLOUD_ARMOR=true); the test's
# policy is attached to nothing.
if [[ "${E2E_CLOUD_ARMOR:-}" == true ]]; then
  rows="$("${G[@]}" compute security-policies list --verbosity=error --filter="$(cfilter)" --format='value(name)')"
  for name in ${rows}; do
    act "security policy" "${name}" "${G[@]}" compute security-policies delete "${name}" --global
  done
fi

# Certificate Authority Service CA pools, their certificate authorities
# and certificate templates (the Private CA kinds' tests), by the run's
# name, in us-central1, only where the live-test account has Private CA
# (E2E_PRIVATECA=true: privateca.googleapis.com on and roles/privateca.admin);
# without it the tests do not run live. Only
# TestPrivateCACertificateAuthority puts an authority in its pool; one left
# behind is disabled and deleted without the grace period (a pool with an
# authority in it, even one in its grace period, is not deleted).
delete_root() { # delete_root POOL NAME: disable (if enabled), then delete
  "${G[@]}" privateca roots disable "$2" --pool="$1" --location=us-central1 --quiet >/dev/null 2>&1 || true
  "${G[@]}" privateca roots delete "$2" --pool="$1" --location=us-central1 --skip-grace-period --ignore-active-certificates --quiet
}
if [[ "${E2E_PRIVATECA:-}" == true ]]; then
  rows="$("${G[@]}" privateca templates list --location=us-central1 --verbosity=error --format='value(name.basename())')"
  for name in ${rows}; do
    by_run "${name}" || continue
    act "certificate template" "${name}" "${G[@]}" privateca templates delete "${name}" --location=us-central1
  done
  rows="$("${G[@]}" privateca pools list --location=us-central1 --verbosity=error --format='value(name.basename())')"
  for name in ${rows}; do
    by_run "${name}" || continue
    roots="$("${G[@]}" privateca roots list --pool="${name}" --location=us-central1 --verbosity=error --filter='state!=DELETED' --format='value(name.basename())')"
    for root in ${roots}; do
      act "certificate authority" "${name}/${root}" delete_root "${name}" "${root}"
    done
    act "CA pool" "${name}" "${G[@]}" privateca pools delete "${name}" --location=us-central1
  done
fi

# GKE clusters (the container field kinds' test cluster, labelled
# cce-e2e=true and cce-run=<run>). Cloud KMS keys are not swept: the API
# never deletes a key or a key ring (the KMSCryptoKeyFields test makes keys
# with no version, which cost nothing, and clears their policy).
# A cluster with an operation running (a test's update) refuses the delete
# (400 "Cluster is running incompatible operation"): wait and try again, up
# to 30 minutes (run cce-11160623-50f0).
gke_delete() { # gke_delete NAME LOCATION
  local i err
  for i in $(seq 60); do
    if err="$("${G[@]}" container clusters delete "$1" --location "$2" 2>&1)"; then return 0; fi
    [[ "${err}" == *"incompatible operation"* ]] || { echo "${err}" >&2; return 1; }
    sleep 30
  done
  echo "${err}" >&2
  return 1
}
rows="$("${G[@]}" container clusters list --verbosity=error \
  --filter="$(filter resourceLabels ^)" --format='value(name,location)')"
while read -r name loc; do
  [[ -n "${name}" ]] || continue
  act "GKE cluster" "${loc}/${name}" gke_delete "${name}" "${loc}"
done <<<"${rows}"

if [[ "${mode}" == "list" ]]; then
  echo "sweep: ${found} live-test resource(s) in ${project}"
else
  echo "sweep: ${found} matched, ${failed} failed"
fi
[[ ${failed} -eq 0 ]]
