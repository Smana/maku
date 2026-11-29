#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# The Slack adapter's Kubernetes cut (chat Phase 2, task TK): every maku package internal/chat/slack
# imports is free of k8s.io and controller-runtime, transitively, unless it is a known residual
# below; and the adapter itself imports Kubernetes only where a later task removes it. A new import
# that pulls Kubernetes back in fails here, naming the package.
#
# Phase 2 T7 switches this to `go list -deps ./cmd/maku-slack` once the wiring leaves internal/app
# and the ConfigMap thread store is gone; each residual entry below names the task that removes it.
set -euo pipefail
cd "${1:-$(dirname "${BASH_SOURCE[0]}")/..}"

mod=github.com/Smana/maku
k8s='(k8s\.io/|controller-runtime)'

# Maku packages the adapter may still import although they pull in Kubernetes: the coordination read
# models, whose plan and view types are the Task CRD's (metav1.Time fields). roomview renders them
# for internal/humanapi too, so the cut waits for a coordination read model of the adapter's own.
residual_pkgs=(
  "$mod/api/factory/v1alpha1"
  "$mod/internal/coordinationview"
  "$mod/internal/factory/coordination"
  "$mod/internal/roomview"
)
# Kubernetes packages the adapter may import directly, per file: the ConfigMap thread store (removed by
# Phase 2 T7) and the config loader's sigs.k8s.io/yaml (rewritten on yaml.v3 by T4).
declare -A residual_direct=(
  [threads.go]="k8s.io/api/core/v1 k8s.io/apimachinery/pkg/api/errors k8s.io/apimachinery/pkg/apis/meta/v1 sigs.k8s.io/controller-runtime/pkg/client"
  [config.go]="sigs.k8s.io/yaml"
)

imports=$(go list -f '{{join .Imports "\n"}}' ./internal/chat/slack)
fail=0

while IFS=' ' read -r file p; do
  [[ "$p" =~ $k8s ]] || continue
  [[ " ${residual_direct[$file]:-} " == *" $p "* ]] && continue
  echo "slackdeps: internal/chat/slack/$file imports $p directly" >&2
  fail=1
done < <(cd internal/chat/slack && for f in $(go list -f '{{join .GoFiles " "}}' .); do
  # the import block's quoted paths, aliased or not, as "<file> <path>"
  sed -n '/^import (/,/^)/p; /^import "/p' "$f" | grep -oE '"[^"]+"' | tr -d '"' | sed "s|^|$f |"
done)

mapfile -t own < <(grep "^$mod/" <<<"$imports" | grep -vxF -f <(printf '%s\n' "${residual_pkgs[@]}") || true)
for p in "${own[@]}"; do
  bad=$(go list -deps "$p" | grep -E "$k8s" || true)
  [[ -z "$bad" ]] && continue
  echo "slackdeps: $p (imported by internal/chat/slack) pulls in $(wc -l <<<"$bad") Kubernetes packages, first $(head -n 1 <<<"$bad")" >&2
  echo "  trace it with: go list -f '{{.ImportPath}}: {{join .Imports \" \"}}' -deps $p" >&2
  fail=1
done

if ((fail)); then
  echo "slackdeps: keep the adapter's read models free of Kubernetes: move the name into a leaf package and alias it (hack/slackdeps.sh)" >&2
  exit 1
fi
echo "slackdeps: ok (${#own[@]} read-model packages, ${#residual_pkgs[@]} residual)"
