#!/bin/sh
# Capture a read-only offline Kubernetes/OpenShift cluster fixture for storage-explain.
#
# Usage:
#   sh scripts/capture-k8s-fixture.sh pvc <namespace> <pvc-name> <out-dir>
#   sh scripts/capture-k8s-fixture.sh pv <pv-name> <out-dir>
#
# After capturing, copy <out-dir> into internal/cli/testdata/cluster/<case> and run:
#   go test ./internal/cli -run TestClusterFixtures -update

set -eu

if command -v oc >/dev/null 2>&1; then
  CLI="oc"
elif command -v kubectl >/dev/null 2>&1; then
  CLI="kubectl"
else
  echo "error: neither oc nor kubectl found in PATH" >&2
  exit 1
fi

MODE="${1:-}"
case "$MODE" in
  pvc)
    if [ "$#" -lt 4 ]; then
      echo "Usage: sh scripts/capture-k8s-fixture.sh pvc <namespace> <pvc-name> <out-dir>" >&2
      exit 2
    fi
    NS="$2"
    PVC_NAME="$3"
    OUT="$4"
    mkdir -p "$OUT/k8s"
    printf 'pvc -n %s %s\n' "$NS" "$PVC_NAME" > "$OUT/args.txt"

    "$CLI" get -n "$NS" pvc "$PVC_NAME" -o json > "$OUT/k8s/pvc.json"
    PV_NAME=$("$CLI" get -n "$NS" pvc "$PVC_NAME" -o jsonpath='{.spec.volumeName}' 2>/dev/null || true)
    SC_NAME=$("$CLI" get -n "$NS" pvc "$PVC_NAME" -o jsonpath='{.spec.storageClassName}' 2>/dev/null || true)

    if [ -n "$PV_NAME" ]; then
      "$CLI" get pv "$PV_NAME" -o json > "$OUT/k8s/pv.json" 2>/dev/null || true
      if [ -z "$SC_NAME" ]; then
        SC_NAME=$("$CLI" get pv "$PV_NAME" -o jsonpath='{.spec.storageClassName}' 2>/dev/null || true)
      fi
    fi
    if [ -n "$SC_NAME" ]; then
      "$CLI" get storageclass "$SC_NAME" -o json > "$OUT/k8s/storageclass.json" 2>/dev/null || true
    fi
    "$CLI" get volumeattachments -o json > "$OUT/k8s/volumeattachments.json" 2>/dev/null || printf '{"items":[]}\n' > "$OUT/k8s/volumeattachments.json"
    "$CLI" get -n "$NS" pods -o json > "$OUT/k8s/pods.json" 2>/dev/null || printf '{"items":[]}\n' > "$OUT/k8s/pods.json"
    ;;
  pv)
    if [ "$#" -lt 3 ]; then
      echo "Usage: sh scripts/capture-k8s-fixture.sh pv <pv-name> <out-dir>" >&2
      exit 2
    fi
    PV_NAME="$2"
    OUT="$3"
    mkdir -p "$OUT/k8s"
    printf 'pv %s\n' "$PV_NAME" > "$OUT/args.txt"

    "$CLI" get pv "$PV_NAME" -o json > "$OUT/k8s/pv.json"
    SC_NAME=$("$CLI" get pv "$PV_NAME" -o jsonpath='{.spec.storageClassName}' 2>/dev/null || true)
    CLAIM_NS=$("$CLI" get pv "$PV_NAME" -o jsonpath='{.spec.claimRef.namespace}' 2>/dev/null || true)
    CLAIM_NAME=$("$CLI" get pv "$PV_NAME" -o jsonpath='{.spec.claimRef.name}' 2>/dev/null || true)

    if [ -n "$CLAIM_NS" ] && [ -n "$CLAIM_NAME" ]; then
      "$CLI" get -n "$CLAIM_NS" pvc "$CLAIM_NAME" -o json > "$OUT/k8s/pvc.json" 2>/dev/null || true
      "$CLI" get -n "$CLAIM_NS" pods -o json > "$OUT/k8s/pods.json" 2>/dev/null || true
    fi
    if [ -n "$SC_NAME" ]; then
      "$CLI" get storageclass "$SC_NAME" -o json > "$OUT/k8s/storageclass.json" 2>/dev/null || true
    fi
    "$CLI" get volumeattachments -o json > "$OUT/k8s/volumeattachments.json" 2>/dev/null || printf '{"items":[]}\n' > "$OUT/k8s/volumeattachments.json"
    ;;
  *)
    echo "Usage: sh scripts/capture-k8s-fixture.sh <pvc|pv> ..." >&2
    exit 2
    ;;
esac

echo "Captured cluster fixture in $OUT using $CLI"
echo "Next: review/redact sensitive metadata, copy to internal/cli/testdata/cluster/<case>, and run:"
echo "  go test ./internal/cli -run TestClusterFixtures -update"
