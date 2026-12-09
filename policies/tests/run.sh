#!/usr/bin/env bash
# Tests the Kyverno policies with server-side dry-runs: nothing is created.
# Usage: run.sh warn|deny
#   warn: violating pods are admitted with a warning (audit phase)
#   deny: violating pods are rejected (enforce phase)
set -u
MODE="${1:?usage: run.sh warn|deny}"
CTX="${KUBE_CONTEXT:-kind-kubeship}"
DIR="$(cd "$(dirname "$0")" && pwd)"
ALL="require-run-as-non-root require-resource-limits disallow-latest-tag"
failures=0

# check <file> <namespace> <expected: accepted|warned|rejected> [policy that must be named]
check() {
  local file=$1 ns=$2 expect=$3 policy=${4:-} out rc got verdict=PASS note="" p
  out=$(kubectl --context "$CTX" apply -n "$ns" --dry-run=server -f "$DIR/$file" 2>&1); rc=$?
  if [ $rc -ne 0 ]; then got=rejected
  elif echo "$out" | grep -qi 'warning'; then got=warned
  else got=accepted; fi
  [ "$got" = "$expect" ] || verdict=FAIL
  if [ -n "$policy" ] && [ "$got" != accepted ]; then
    echo "$out" | grep -q "$policy" || { verdict=FAIL; note="policy $policy not named"; }
    for p in $ALL; do
      [ "$p" = "$policy" ] && continue
      echo "$out" | grep -q "$p" && { verdict=FAIL; note="unexpected policy $p"; }
    done
  fi
  [ "$verdict" = PASS ] || failures=$((failures + 1))
  printf '%-4s %-18s ns=%-8s expected=%-8s got=%-8s %s\n' "$verdict" "$file" "$ns" "$expect" "$got" "$note"
  echo "$out" | grep -iE 'warning|denied|forbidden|error' | head -2 | cut -c1-240 | sed 's/^/       /'
}

bad=rejected
[ "$MODE" = warn ] && bad=warned

check good-pod.yaml      dev      accepted
check bad-root.yaml      dev      "$bad" require-run-as-non-root
check bad-no-limits.yaml dev      "$bad" require-resource-limits
check bad-latest.yaml    dev      "$bad" disallow-latest-tag
check bad-no-tag.yaml    dev      "$bad" disallow-latest-tag
check bad-latest.yaml    staging  "$bad" disallow-latest-tag
check good-pod.yaml      staging  accepted
# The policies only cover dev and staging.
check bad-all.yaml       default  accepted

echo "---"
if [ "$failures" -eq 0 ]; then echo "ALL TESTS PASSED (mode: $MODE)"; else echo "$failures TEST(S) FAILED (mode: $MODE)"; exit 1; fi
