#!/usr/bin/env bash
# Hardened image smoke test, run by uug-ai/workflows release-create (profile
# standalone) and by the Check workflow.
set -euo pipefail
image="${1:?usage: image/smoke-test.sh IMAGE}"
architecture=$(docker image inspect "$image" --format '{{.Architecture}}')
bash image/check-image.sh "$image" "$architecture" "${RUNTIME_EVIDENCE_DIR:-.build/evidence}"
hardening=(--read-only --cap-drop ALL --security-opt no-new-privileges
  --pids-limit 32 --memory 128m --cpus 1 --network none)
args=(--rm "${hardening[@]}")

# The version.
test -n "$(timeout 30 docker run "${args[@]}" "$image" version)"

# Unknown flags must fail with usage (exit 2), not start the operator.
if timeout 30 docker run "${args[@]}" "$image" --invalid-option; then
  echo "invalid flags must not start the operator" >&2
  exit 1
else
  test "$?" -eq 2
fi

# Outside a cluster, with no kubeconfig, the operator must refuse to start
# (exit 1) and say why.
set +e
logs=$(timeout 30 docker run "${args[@]}" "$image" 2>&1)
status=$?
set -e
if [[ "$status" -ne 1 ]]; then
  echo "without a cluster the operator must exit 1, got $status: $logs" >&2
  exit 1
fi
grep -qi 'config' <<<"$logs"
