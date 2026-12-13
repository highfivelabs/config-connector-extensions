#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
# The mutation matrix on a fresh kind cluster, against mockgcp. Run
# `task upstream` first. KCC_MATRIX_ONLY=<name part> runs some kinds.
set -o errexit -o nounset -o pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." && pwd)"
CLUSTER="${KCC_MATRIX_CLUSTER:-cce-kcc-matrix}"
mkdir -p "${ROOT}/bin/kcc-matrix"
export KUBECONFIG="${ROOT}/bin/kcc-matrix/kubeconfig"
export KCC_MATRIX=1
export KCC_MATRIX_OUT="${KCC_MATRIX_OUT:-${ROOT}/bin/kcc-matrix/results.json}"

cd "${ROOT}"
kind create cluster --name "${CLUSTER}" --kubeconfig "${KUBECONFIG}" --wait 120s
trap 'kind delete cluster --name "${CLUSTER}"' EXIT
# The address the apiserver in the kind node reaches this host's webhook on.
if [[ "$(uname)" == Darwin ]]; then
  KCC_WEBHOOK_HOST="$(docker exec "${CLUSTER}-control-plane" getent ahostsv4 host.docker.internal | awk 'NR==1{print $1}')"
else
  KCC_WEBHOOK_HOST="$(docker network inspect kind -f '{{range .IPAM.Config}}{{.Gateway}} {{end}}' | tr ' ' '\n' | grep -m1 '\.')"
fi
export KCC_WEBHOOK_HOST
export MOCKGCP_LISTEN_ADDRESS="${MOCKGCP_LISTEN_ADDRESS:-127.0.0.1:0}"
go test -count=1 -timeout 40m -v ./pkg/controller/direct/kccmatrix/ -run TestMatrix 2>"${ROOT}/bin/kcc-matrix/manager.log"
