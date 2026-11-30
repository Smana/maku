#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# maku-slack links no Kubernetes (chat Phase 2, AC7): `go list -deps ./cmd/maku-slack` holds no k8s.io or
# controller-runtime package, with no residual, and the binary does not link internal/app, which wires
# every other binary. internal/chat, the provider-agnostic core, links no Slack adapter either. A new
# import that pulls one back in fails here, naming the first package and how to trace it.
set -euo pipefail
cd "${1:-$(dirname "${BASH_SOURCE[0]}")/..}"

mod=github.com/Smana/maku
k8s='(k8s\.io/|controller-runtime)'
fail=0

deps=$(go list -deps ./cmd/maku-slack)
if bad=$(grep -E "$k8s" <<<"$deps"); then
  echo "slackdeps: cmd/maku-slack links $(wc -l <<<"$bad") Kubernetes packages, first $(head -n 1 <<<"$bad")" >&2
  echo "  trace it with: go list -f '{{.ImportPath}}: {{join .Imports \" \"}}' -deps ./cmd/maku-slack | grep -E '$k8s'" >&2
  fail=1
fi
if grep -qxF "$mod/internal/app" <<<"$deps"; then
  echo "slackdeps: cmd/maku-slack links internal/app: its wiring is internal/app/slackapp alone" >&2
  fail=1
fi
if bad=$(go list -deps ./internal/chat | grep -E "$k8s|$mod/internal/chat/" || true) && [[ -n "$bad" ]]; then
  echo "slackdeps: internal/chat links $(head -n 1 <<<"$bad"): the core stays free of providers and Kubernetes" >&2
  fail=1
fi

if ((fail)); then
  echo "slackdeps: keep the adapter's read models free of Kubernetes: move the name into a leaf package (hack/slackdeps.sh)" >&2
  exit 1
fi
echo "slackdeps: ok ($(wc -l <<<"$deps") packages linked by cmd/maku-slack, none of them Kubernetes)"
