# Public trust: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The harness image stops missing merged security updates, the CLI binaries carry signed provenance, the repository says who runs it and how to join, and one release a month is named stable.

**Architecture:** Two small scripts under `hack/` hold the rules (`lock-check.sh`, `stable.sh`), each with an offline test in `task scripts`. The release workflow gains one attestation step. The rest is Markdown, GitHub issue forms and one Hugo shortcode that reads `website/data/stable.json`.

**Tech Stack:** bash with shellcheck, `uv` 0.14.0 (pinned in `mise.toml`), Python `unittest` in the harness image's test stage, GitHub Actions, Hugo 0.168.

**Spec:** [`docs/superpowers/specs/2026-12-22-public-trust-design.md`](../specs/2026-12-22-public-trust-design.md). Decisions T1 to T5 are fixed there. Reader pages never cite them.

## Global Constraints

- **Branch and PRs:** three branches from the latest `origin/main`, one PR each: Tasks 1 and 2 (`fix/harness-lock`), Task 3 (`ci/cli-provenance`), Tasks 4 and 5 (`docs/community`). Conventional Commits, in English, squash-merged. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **Memory:** the maintainer's laptop has 31 GB and no swap. Run a resolver or a test suite alone, and capped: `systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- <command>`. Never resolve with a `uv` older than the pin: version 0.3.5 passed 13 GB on one of these resolutions.
- Never run a command with `HOME=...` or `env -i`.
- `task check` exits 0 before each PR, with Docker running.
- Reader pages (`website/content/docs`): how-to pages hold 1,500 words at most (`install/_index.md` is close), internal links go through `{{< relref >}}`, no design ids.
- An advisory is ignored only with a reason that says why the code is not reached, or that this is unknown. "No fix available" alone is not a reason. `effectiveUntil` is at most 90 days ahead.
- Dependabot's alert list is visible to the owner only: cite public OSV and GHSA ids, never the alerts page.

## Verified before planning

All of this was built as commits on `0249a9b3` in a scratch clone; the diffs below are those commits.

| Question | Answer |
|---|---|
| Does the check catch today's state? | Yes: it names `dnspython`, `filelock`, `joserfc` and `soupsieve`, and passes after `task lock` |
| What does recompiling move? | Those four, plus one new line, `pyobjc-framework-pubsub`, that only macOS installs |
| How heavy is `task lock`? | 3 seconds and 0.4 GB with an empty cache, on `uv` 0.14.0 |
| Can the `litellm` cap go? | Yes. litellm 1.103.7 still deletes the attribute, and the SDK 1.56.0 now guards against it: the new test passes against both, installed together |
| Can OpenTelemetry move? | No: `openhands-sdk` 1.56.0 needs `lmnr` 0.7.60, which pins 1.39.1. The newest SDK, 1.73.1, still locks both |
| Do the ignores work? | OSV-Scanner 2.7.1, the version Scorecard builds on, loads the file, filters the three and leaves `orjson` |
| Why is `orjson` not ignored? | `lmnr/sdk/utils.py` calls `orjson.dumps` on run data, and one advisory is an out-of-bounds write in `dumps`. No release fixes it |
| Does the `parse5` bump change the UI bundle? | It is a development dependency of `jsdom`. `npm ci`, `tsc --noEmit` and vitest pass on the new lock |
| **Not run** | `task check` as a whole, the harness image build with the new lock, the release workflow, the stable upgrade test |

## Spec deviations

| Spec | Here | Why |
|---|---|---|
| T5: the README reads the stable version from the data file | The README links to the install page's line | GitHub renders the README without Hugo |
| T5: `stable.yaml` | `stable.json` | `jq` writes it, with no YAML quoting to get wrong |
| T5: a security fix is stable at once | Same, with `SECURITY=1`: it skips the seven days, never the upgrade test | The rule needed a way in |

---

### Task 1: The lock may never fall behind its constraints

**Files:**
- Create: `hack/lock-check.sh`, `hack/lock-check_test.sh`
- Modify: `taskfile.yaml` (new target `lock`; `scripts`), `mise.toml`, `AGENTS.md` (the gate table's `scripts` row), `images/maku-harness/upstream-constraints.txt:8`
- Regenerate: `images/maku-harness/requirements.txt`

**Interfaces:**
- Produces: `task lock`, which recompiles the lock; `hack/lock-check.sh [ROOT]`, exit 1 with one line per drifted package.

- [ ] **Step 1: Write the failing test**, `hack/lock-check_test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# hack/lock-check.sh refuses a package pinned at two versions, whatever its spelling, extras or marker, and
# passes a package only one file names.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
dir="$tmp/images/maku-harness"; mkdir -p "$dir"
cat > "$dir/upstream-constraints.txt" <<'TXT'
# filelock 9.9.9 in a comment is not a pin
filelock==4.3.0
Jinja2==3.1.6
ruamel.yaml==0.18.1 ; python_version < "3.14"
only-here==1.0
TXT
cat > "$dir/requirements.txt" <<'TXT'
filelock==4.3.0 \
    --hash=sha256:aa
jinja2==3.1.6 \
    --hash=sha256:bb
ruamel-yaml==0.18.1 ; python_version < '3.14' \
    --hash=sha256:cc
httpx[http2]==0.28.1 \
    --hash=sha256:dd
TXT
bash "$here/lock-check.sh" "$tmp"
sed -i 's/^filelock==4.3.0/filelock==3.20.3/; s/^ruamel-yaml==0.18.1/ruamel-yaml==0.18.0/' "$dir/requirements.txt"
if out=$(bash "$here/lock-check.sh" "$tmp" 2>&1); then echo "lock-check.sh passed a stale lock: $out"; exit 1; fi
for want in 'filelock: constraints 4.3.0, lock 3.20.3' 'ruamel-yaml: constraints 0.18.1, lock 0.18.0' 'task lock'; do
  grep -qF "$want" <<<"$out" || { echo "lock-check.sh did not say \"$want\": $out"; exit 1; }
done
if grep -qE 'only-here|httpx|jinja2' <<<"$out"; then echo "unexpected package: $out"; exit 1; fi
echo "==> lock-check_test: ok"
```

- [ ] **Step 2: Run it to see it fail**

Run: `bash hack/lock-check_test.sh`
Expected: FAIL, `hack/lock-check.sh: No such file or directory`

- [ ] **Step 3: Write the check**, `hack/lock-check.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# The harness image installs requirements.txt only. Dependabot raises upstream-constraints.txt only. So a
# merged security update reaches the image when somebody recompiles the lock, and this refuses the state in
# between: a package pinned in both files at two versions. It reads the two files: no resolver, no network.
set -euo pipefail
cd "${1:-$(dirname "$0")/..}"
dir=images/maku-harness

# pins FILE: "name version" for each name==version line, the name as PEP 503 normalises it.
pins() {
  sed -nE 's/^([A-Za-z0-9._-]+)(\[[^]]*\])?==([^ ;\\]+).*/\1 \3/p' "$1" |
    awk '{ n = tolower($1); gsub(/[-_.]+/, "-", n); print n, $2 }' | LC_ALL=C sort -u
}
drift=$(LC_ALL=C join <(pins "$dir/upstream-constraints.txt") <(pins "$dir/requirements.txt") | awk '$2 != $3 { print "  " $1 ": constraints " $2 ", lock " $3 }')
if [ -n "$drift" ]; then
  echo "FAIL: $dir/requirements.txt is behind upstream-constraints.txt, so the image misses these updates:" >&2
  printf '%s\n' "$drift" >&2
  echo "Recompile it (a few seconds): task lock" >&2
  exit 1
fi
echo "==> lock-check: the harness lock carries every constrained version"
```

- [ ] **Step 4: Run the test, then the check on the repository**

Run: `bash hack/lock-check_test.sh && bash hack/lock-check.sh`
Expected: `==> lock-check_test: ok`, then `FAIL: images/maku-harness/requirements.txt is behind upstream-constraints.txt` with `dnspython`, `filelock`, `joserfc` and `soupsieve` (or whatever has drifted since). This is the defect.

- [ ] **Step 5: Pin `uv`, add the target and the gate step**

```diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -26,5 +26,5 @@ task check      # exit 0, or it is not done
 | `docs` | `hack/docs_test.sh`, `hack/docs.sh`, `hack/vocabulary_test.sh`, `hack/vocabulary.sh` | a reader page with a per-row status tag, a dead relative link or anchor, or "harness profile", "capability profile", "egress profile" or "trio" in prose |
 | `names` | `hack/names_test.sh`, `hack/names.sh` | an artifact, API group or metric name from before the maku rebrand outside the historical docs |
-| `scripts` | `scripts/*_test.sh` | an operator script, such as `shadow-merge-tally.sh`, no longer reading GitHub's shapes as its test fakes them |
+| `scripts` | `scripts/*_test.sh` | an operator script, such as `shadow-merge-tally.sh`, no longer reading GitHub's shapes as its test fakes them; the harness image's lock behind `upstream-constraints.txt`: recompile it with `task lock` |
 | `ui:test` | `npm ci`, `tsc --noEmit`, `vitest run` in `web/` | a type error or a failing UI test |
 | `ui:check` | `web/`'s build into `internal/humanapi/ui/dist/` | a committed bundle that differs from what `web/` builds, or a built file not committed |
--- a/images/maku-harness/upstream-constraints.txt
+++ b/images/maku-harness/upstream-constraints.txt
@@ -6,5 +6,5 @@
 # litellm pin needs. Drop a line once upstream's lock reaches its version. Recompile
 # requirements.txt after any edit here (Dependabot bumps this file alone, and the image installs only
-# the lock):
+# the lock) with `task lock`; `task check` refuses a lock that is behind:
 #   aiohttp 3.14.4     Dependabot (#163)
 #   authlib 1.9.1      Dependabot (#229): JOSE, nonce and client-authentication validation fixes
--- a/mise.toml
+++ b/mise.toml
@@ -22,2 +22,4 @@ kubectl = "1.37.0"
 # non-extended build, and Hextra targets extended. Go fetches the Hextra module.
 hugo-extended = "0.168.0"
+# Compiles the harness lock (task lock). An old uv takes far longer over it, and gigabytes of memory.
+"aqua:astral-sh/uv" = "0.14.0"
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -68,6 +68,14 @@ tasks:
       - bash hack/slackdeps.sh
 
+  lock:
+    desc: Recompile the harness image's lock from requirements.in and upstream-constraints.txt (network).
+    cmds:
+      - >-
+        "$(mise which uv)" pip compile --quiet --universal --generate-hashes --python-version 3.13
+        images/maku-harness/requirements.in -c images/maku-harness/upstream-constraints.txt
+        -o images/maku-harness/requirements.txt
+
   scripts:
-    desc: The operator scripts under scripts/, hack/ci-changes.sh, hack/prerelease-publish.sh, hack/values-contract.sh and hack/subissues-probe.sh, against fakes.
+    desc: The operator scripts under scripts/, hack/ci-changes.sh, hack/prerelease-publish.sh, hack/values-contract.sh and hack/subissues-probe.sh, against fakes; the harness lock carries every constrained version.
     cmds:
       - bash scripts/shadow-merge-tally_test.sh
@@ -77,4 +85,7 @@ tasks:
       - bash hack/values-contract_test.sh
       - bash hack/subissues-probe_test.sh
+      - bash hack/lock-check_test.sh
+      - bash hack/lock-check.sh
+      - shellcheck hack/lock-check.sh hack/lock-check_test.sh
       - shellcheck -x hack/subissues-probe.sh hack/subissues-probe_test.sh
       - shellcheck -x hack/install-e2e/*.sh
```

`$(mise which uv)` is deliberate, as in `hack/lint.sh`: `mise exec` first installs every tool of every config in scope, and fails when one of them cannot be.

- [ ] **Step 6: Recompile**

```bash
mise trust && mise install "aqua:astral-sh/uv"
systemd-run --user --scope --quiet -p MemoryMax=4G -p MemorySwapMax=0 -- task lock
git diff -U0 images/maku-harness/requirements.txt | grep -E '^[+-][a-z0-9_.-]+=='
```

Expected: a few seconds, and only the drifted packages move. If anything else changes version, stop and find out why before going on.

- [ ] **Step 7: Run the gate step**

Run: `task scripts`
Expected: exit 0, with `==> lock-check: the harness lock carries every constrained version`

- [ ] **Step 8: Commit**

```bash
chmod +x hack/lock-check.sh hack/lock-check_test.sh
git add AGENTS.md hack/lock-check.sh hack/lock-check_test.sh images/maku-harness mise.toml taskfile.yaml
git commit -m "fix(harness): recompile the image's lock and refuse one that is behind its constraints"
```

---

### Task 2: Raise what can be raised, and explain the rest

**Files:**
- Create: `images/maku-harness/tests/test_usage_accounting.py`, `images/maku-harness/osv-scanner.toml`
- Modify: `images/maku-harness/requirements.in:7-10`, `images/maku-harness/upstream-constraints.txt`
- Regenerate: `images/maku-harness/requirements.txt`, `web/package-lock.json`

**Interfaces:**
- Consumes: `task lock` from Task 1.

- [ ] **Step 1: Write the test that guards the `litellm` raise**, `images/maku-harness/tests/test_usage_accounting.py`. It skips where the SDK is not installed and runs in the image's test stage, which `harness-test` builds:

```python
# SPDX-License-Identifier: Apache-2.0
"""A provider without prompt caching reports `cache_creation_tokens: null`. litellm then deletes the
attribute from the instance, and the SDK's token accounting must read that as zero, not raise: the first
model response of every run on such a provider goes through here."""

import importlib.util
import unittest


@unittest.skipUnless(importlib.util.find_spec("openhands.sdk") if importlib.util.find_spec("openhands") else None,
                     "needs the image's OpenHands SDK")
class UsageAccounting(unittest.TestCase):
    def snapshot(self, written):
        from litellm.types.utils import PromptTokensDetailsWrapper, Usage
        from openhands.sdk.llm.utils.telemetry import normalize_usage

        details = PromptTokensDetailsWrapper(cached_tokens=3, cache_creation_tokens=written)
        return details, normalize_usage(
            Usage(prompt_tokens=10, completion_tokens=5, total_tokens=15, prompt_tokens_details=details))

    def test_a_provider_without_prompt_caching_is_counted(self):
        details, got = self.snapshot(None)
        self.assertFalse(hasattr(details, "cache_creation_tokens"), "litellm stopped deleting it: drop this test")
        self.assertEqual((got.prompt_tokens, got.completion_tokens, got.cache_read_tokens, got.cache_write_tokens),
                         (10, 5, 3, 0))

    def test_a_cache_write_is_counted(self):
        _, got = self.snapshot(7)
        self.assertEqual(got.cache_write_tokens, 7)


if __name__ == "__main__":
    unittest.main()
```

- [ ] **Step 2: Run it where it can run**

Run: `python3 images/maku-harness/tests/test_usage_accounting.py`
Expected: `OK (skipped=2)` outside the image. Its real run is Step 6.

- [ ] **Step 3: Raise the pins**

```diff
--- a/images/maku-harness/requirements.in
+++ b/images/maku-harness/requirements.in
@@ -5,6 +5,5 @@ openhands-agent-server==1.56.0
 opentelemetry-sdk
 opentelemetry-exporter-otlp-proto-http
-# From 1.95.1 litellm deletes an unset `cache_creation_tokens`, and the SDK's usage accounting then
-# raises AttributeError on the first response from a provider without prompt caching (GLM here).
-# OpenHands/software-agent-sdk#5213, open; lift this cap once a release fixes it.
-litellm<1.100.5
+# GHSA-237m-2qxv-ww7c is fixed in 1.101.0. litellm still deletes an unset `cache_creation_tokens`; the
+# SDK's accounting guards against it since 1.50.0 (tests/test_usage_accounting.py).
+litellm>=1.101.0
--- a/images/maku-harness/upstream-constraints.txt
+++ b/images/maku-harness/upstream-constraints.txt
@@ -9,10 +9,11 @@
 #   aiohttp 3.14.4     Dependabot (#163)
 #   authlib 1.9.1      Dependabot (#229): JOSE, nonce and client-authentication validation fixes
-#   boto3 1.43.120     litellm 1.100.4 needs it (with botocore 1.43.120, jmespath 1.1.0, s3transfer 0.19.3)
+#   boto3 1.43.120     litellm 1.100.4 and later needs it (with botocore 1.43.120, jmespath 1.1.0, s3transfer 0.19.3)
 #   certifi 2026.10.18 Dependabot (#212)
-#   dnspython 2.9.0    GHSA-45c3-73f7-pv4m (#230)
+#   docutils 0.23.2    GHSA-c3cf-rq9c-2hg9, GHSA-v94f-35v7-v735 (Dependabot #1091)
+#   dnspython 2.9.2    GHSA-45c3-73f7-pv4m (#230)
 #   fastmcp 3.4.10     Dependabot (#205): backports security fixes (OpenAPI dot segments, skill containment)
 #   fsspec 2026.6.0    GHSA-27vj-qcqg-25rc
-#   litellm 1.100.4    GHSA-3cv6-jpf6-8222 (#231; requirements.in caps it below 1.100.5)
+#   litellm 1.103.7    GHSA-3cv6-jpf6-8222 (#231), GHSA-237m-2qxv-ww7c
 #   mako 1.4.2         GHSA-5639-2j2p-m4mx
 #   mcp 1.30.0         GHSA-84m7-p3x7-pcfv
@@ -23,5 +24,5 @@
 #   pillow 13.0.0      Dependabot (#177); 12.3.0 was the earlier security release
 #   pyasn1 0.6.5       GHSA-2qm8-x737-gmw5, GHSA-9m75-vc3g-4x39, GHSA-fm9c-5rcf-2q5p, GHSA-mm57-4v3p-rchx (#311)
-#   pydantic-settings 2.16.1  litellm 1.100.4 needs >=2.14.1
+#   pydantic-settings 2.16.1  litellm 1.100.4 and later needs >=2.14.1
 #   pyjwt 2.15.0       GHSA-x33g-cr3x-6449, GHSA-42vr-xj54-vc7v (2.14.0 fixes ten more)
 #   pypdf 6.21.4       GHSA-php9-fj8v-98fj, GHSA-v247-6f48-mgcj, GHSA-w23x-9jrw-r45c (and older); 6.21.x SEC fixes (#312)
@@ -73,5 +74,5 @@ dnspython==2.9.2
 docker==7.1.0
 docstring-parser==0.17.0
-docutils==0.22.2
+docutils==0.23.2
 durationpy==0.10
 email-validator==2.3.0
@@ -137,5 +138,5 @@ keyring==25.7.0
 kubernetes==36.0.0
 libtmux==0.53.0
-litellm==1.100.4
+litellm==1.103.7
 lmnr-claude-code-proxy==0.1.23
 lmnr==0.7.60
```

```bash
systemd-run --user --scope --quiet -p MemoryMax=4G -p MemorySwapMax=0 -- task lock && bash hack/lock-check.sh
(cd web && npm update parse5 --package-lock-only --ignore-scripts --no-audit --no-fund)
```

Expected: `docutils` 0.23.2 and `litellm` 1.103.7, with `h2`, `hpack` and `hyperframe` new in the lock; `parse5` 8.1.1 and its `entities` in `web/`. If Dependabot #1091 merged first, `docutils` is already there.

- [ ] **Step 4: Write the ignores**, `images/maku-harness/osv-scanner.toml`. Set `effectiveUntil` to 90 days after the day you do this:

```toml
# Advisories the harness lock (requirements.txt) carries on purpose. The OpenSSF Scorecard reads this file.
# An entry says why the code is not reached, or that this is unknown, and expires within 90 days. An
# advisory with no such reason stays listed: orjson's three do, because the tracing library calls the
# function one of them is in and no release fixes it.

[[IgnoredVulns]]
id = "GHSA-mf5v-w3w3-f6cg"
effectiveUntil = 2027-03-22
reason = "traceparent parsing in TraceContextTextMapPropagator.extract. In this image only an MCP server built on fastmcp would call it, and the harness is an MCP client: agent_run.py reads its one TRACEPARENT with its own fixed pattern. lmnr 0.7.60, which openhands-sdk needs, pins opentelemetry-api 1.39.1."

[[IgnoredVulns]]
id = "GHSA-xcq7-p3pf-p88h"
effectiveUntil = 2027-03-22
reason = "tracestate parsing in TraceState.from_header, called by the same extract. Same pin as above."

[[IgnoredVulns]]
id = "GHSA-rr9w-vmjp-9cg9"
effectiveUntil = 2027-03-22
reason = "ImageMath division on a crafted TIFF. openhands-sdk, openhands-tools, openhands-agent-server, browser-use and lmnr never import ImageMath. No release fixes it (13.0.0 is the newest)."
```

- [ ] **Step 5: Check with the scanner Scorecard uses**

```bash
mise install aqua:google/osv-scanner@2.7.1
S=$(find "$(mise where aqua:google/osv-scanner@2.7.1)" -name osv-scanner -type f | head -1)
for f in images/maku-harness/requirements.txt images/maku-skillspector/requirements.txt web/package-lock.json; do
  echo "== $f"; "$S" scan source --lockfile="$f" --format=json 2>/dev/null |
    jq -r '.results[].packages[] | "\(.package.name) \(.package.version): \([.groups[].ids[0]] | join(" "))"'
done
```

Expected: `orjson` under the two images, nothing under `web/`. A name that is not `orjson` is a new advisory: raise the package, or write a reason.

- [ ] **Step 6: Run the harness suites in the image, and the UI's tests**

```bash
docker build --target test images/maku-harness      # the harness-test check
task ui:test && task ui:check
```

Expected: both exit 0; the build log shows `test_usage_accounting` not skipped; `ui:check` finds no bundle change. If `test_a_provider_without_prompt_caching_is_counted` fails, put `litellm<1.100.5` back and ignore `GHSA-237m-2qxv-ww7c` with the reason "the semantic cache is a feature of the LiteLLM proxy, which this image does not run".

- [ ] **Step 7: Commit, then open the PR**

```bash
git add images/maku-harness web/package-lock.json
git commit -m "fix(deps): raise docutils, litellm and parse5, and say why three advisories do not apply"
task check
```

PR title: `fix(harness): ship the merged security updates and keep the lock in step`.

---

### Task 3: Signed provenance for the CLI

**Files:**
- Modify: `.github/workflows/release.yaml` (job `cli`), `website/content/docs/reference/cli.md` (section "Install and verify")

**Interfaces:**
- Produces: the release asset `maku.intoto.jsonl`. `maku.sha256` keeps its name, format and content: `hack/install-e2e/upgrade.sh`, `hack/quickstart/lib.sh` and the demo read it.

- [ ] **Step 1: Add the step, its permissions and the asset**

```diff
--- a/.github/workflows/release.yaml
+++ b/.github/workflows/release.yaml
@@ -232,4 +232,6 @@ jobs:
     permissions:
       contents: write # the release and its assets
+      id-token: write # keyless signing of the binaries' provenance
+      attestations: write # stored beside the repository, where `gh attestation verify` looks
     steps:
       - uses: actions/checkout@fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09 # v5.1.0
@@ -251,12 +253,23 @@ jobs:
           done
           sha256sum maku-* > maku.sha256
+          cp config/crd/maku.ogenki.io_rooms.yaml crd-rooms.yaml
+          cp config/crd/maku.ogenki.io_agentruns.yaml crd-agentruns.yaml
+      - name: Provenance
+        id: provenance
+        uses: actions/attest-build-provenance@4d101475d8b20a2381f78447822ac1eab6504dd8 # v4.2.2
+        with:
+          subject-path: |
+            maku-*
+            maku.sha256
+            crd-rooms.yaml
+            crd-agentruns.yaml
       - name: Upload
         env:
           GH_TOKEN: ${{ github.token }}
           TAG: ${{ github.ref_name }}
+          BUNDLE: ${{ steps.provenance.outputs.bundle-path }}
         run: |
           set -euo pipefail
+          cp "$BUNDLE" maku.intoto.jsonl
           gh release view "$TAG" >/dev/null 2>&1 || gh release create "$TAG" --verify-tag --generate-notes
-          cp config/crd/maku.ogenki.io_rooms.yaml crd-rooms.yaml
-          cp config/crd/maku.ogenki.io_agentruns.yaml crd-agentruns.yaml
-          gh release upload "$TAG" maku-* maku.sha256 crd-rooms.yaml crd-agentruns.yaml --clobber
+          gh release upload "$TAG" maku-* maku.sha256 maku.intoto.jsonl crd-rooms.yaml crd-agentruns.yaml --clobber
```

`maku.intoto.jsonl` does not match the `maku-*` glob, so `maku.sha256` cannot come to cover it.

- [ ] **Step 2: Check the workflow's shape**

Run: `yq '.jobs.cli.permissions, (.jobs.cli.steps[] | select(.id == "provenance") | .uses)' .github/workflows/release.yaml`
Expected: `contents`, `id-token` and `attestations` at `write`, and the action at `4d101475d8b20a2381f78447822ac1eab6504dd8`

- [ ] **Step 3: Document it**

````diff
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -23,10 +23,16 @@ Download the binary for your system from the latest GitHub release, with `maku.s
 | `maku-darwin-amd64`, `maku-darwin-arm64` | macOS |
 | `maku.sha256` | the checksums of all four |
+| `maku.intoto.jsonl` | the signed build provenance of the release assets |
 
 ```bash
 sha256sum -c --ignore-missing maku.sha256
+gh attestation verify maku-linux-amd64 --repo Smana/maku \
+  --signer-workflow Smana/maku/.github/workflows/release.yaml
 sudo install maku-linux-amd64 /usr/local/bin/maku
 ```
 
+The second command proves that this repository's release workflow built the file. Releases up to v0.65.0
+have the checksums only.
+
 From a checkout: `go build -o maku ./cmd/maku`. The release workflow is `.github/workflows/release.yaml`.
 
````

Replace `v0.65.0` with the newest release that does not have the file on the day this merges.

- [ ] **Step 4: Run the docs checks and commit**

```bash
task docs && task site:check
git add .github/workflows/release.yaml website/content/docs/reference/cli.md
git commit -m "ci(release): attach signed build provenance to the maku binaries"
```

- [ ] **Step 5: After the next release, verify a downloaded binary**

```bash
tag=$(gh release view -R Smana/maku --json tagName -q .tagName); cd "$(mktemp -d)"
gh release download "$tag" -R Smana/maku -p maku-linux-amd64 -p maku.sha256 -p maku.intoto.jsonl
sha256sum -c --ignore-missing maku.sha256
gh attestation verify maku-linux-amd64 --repo Smana/maku --signer-workflow Smana/maku/.github/workflows/release.yaml
```

Expected: `maku-linux-amd64: OK`, then `Verification succeeded!`. If the release job failed in this step, the images and charts are already published: fix forward with a patch release.

---

### Task 4: Community files

**Files:**
- Create: `CODE_OF_CONDUCT.md`, `GOVERNANCE.md`, `MAINTAINERS.md`, `ADOPTERS.md`, `.github/PULL_REQUEST_TEMPLATE.md`, `.github/ISSUE_TEMPLATE/{config.yml,bug.yaml,feature.yaml,demo.yaml,comparison.yaml}`
- Modify: `CONTRIBUTING.md:3-5`

**Interfaces:**
- Produces: `MAINTAINERS.md` and the issue form `comparison.yaml`, which the Compare page links to; the form `demo.yaml`, which the demo's last message links to.

**The owner reads `GOVERNANCE.md` before it merges.** The spec fixes five pull requests, one review and the maintainers' agreement. The periods (six months away for co-maintainers, a week open for a governance change; no fixed day count on maintainer handover) are this plan's proposals.

- [ ] **Step 1: Write the four pages**

`CODE_OF_CONDUCT.md`:

```markdown
# Code of conduct

This project follows the [Contributor Covenant, version 2.1](https://www.contributor-covenant.org/version/2/1/code_of_conduct/).
It applies to issues, pull requests, discussions and every other project space.

Report a problem privately through a
[private report](https://github.com/Smana/maku/security/advisories/new), and start its title with
"Conduct". Only the maintainers can read it. Expect an answer within a week.

There is one maintainer today. If your report is about them, use
[GitHub's abuse report](https://docs.github.com/en/communities/maintaining-your-safety-on-github/reporting-abuse-or-spam) instead.
```

`GOVERNANCE.md`:

```markdown
# Governance

Maku has one maintainer today, listed in [MAINTAINERS.md](MAINTAINERS.md). They decide, in public, and are
looking for a second. This page says how that works now and what changes when others join.

## How a decision is made

1. **An issue** says what is wrong or missing, before the code.
2. **A change with lasting consequences gets a decision record** in
   [the decisions](https://maku.build/docs/decisions/): the question, the options, the choice and why.
3. **Anyone may object** in the issue or the pull request. The maintainers answer the objection in writing before
   merging. With two maintainers or more, a disagreement they cannot settle is decided by a majority; a
   tie keeps things as they are.

## Becoming a maintainer

- Five merged pull requests, of any kind: code, documentation, tests, triage scripts.
- One review of somebody else's change, followed through to its merge.
- The agreement of the current maintainers, asked for in an issue.

The project wants maintainers from different employers, so that no company can decide alone. A maintainer who
has been away for six months moves to a list of former maintainers, and comes back by asking.

## What a maintainer may do

Review and merge, release (a tag; [CONTRIBUTING.md](CONTRIBUTING.md) has the steps), triage, and change this page
through a pull request that stays open for a week.

Changes to the merge gate, token handling, budgets and the release workflow are written or approved by a person. An
agent's pull request never merges by itself there.

## If the maintainer stops

The code is Apache-2.0: anyone may fork it and carry on. If the maintainer steps back or goes silent for an
extended period, the README will say so if the maintainer can still write it, and any regular contributor may
ask for the repository in an issue. A second maintainer is what makes this section unnecessary.
```

`MAINTAINERS.md`:

```markdown
# Maintainers

| Maintainer | Areas |
|---|---|
| [@Smana](https://github.com/Smana) | All |

## We are looking for a second maintainer

One maintainer is the largest risk of adopting Maku. The work that would help most:

| Area | What it is |
|---|---|
| Installation | Running Maku on clusters that do not look like the author's: other CNIs, other identity providers, Argo CD |
| Coding agents | The images that run OpenHands and OpenCode, and the ones to come |
| Reviews | A second pair of eyes on the merge gate and the sandbox |

You do not need to know the whole project. Start with any issue, or open one that says what you would like to look
after. [GOVERNANCE.md](GOVERNANCE.md) says how a contributor becomes a maintainer.
```

`ADOPTERS.md`:

```markdown
# Adopters

Who runs Maku outside the project. Add yourself with a pull request: one row, and a link if you have one. "Trying
it" counts, and so does a home cluster.

| Who | Since | What for | Stage |
|---|---|---|---|

Nobody yet: be the first.

The author's own clusters are not adopters. They are the reference platform:
[cloud-native-ref](https://github.com/Smana/cloud-native-ref) and
[ai-native-ref](https://github.com/Smana/ai-native-ref).
```

- [ ] **Step 2: Write the forms**

`.github/ISSUE_TEMPLATE/config.yml` (enable Discussions in Task 6 Step 1 before merging this PR so the second link does not 404):

```yaml
blank_issues_enabled: true
contact_links:
  - name: Report a vulnerability
    url: https://github.com/Smana/maku/security/advisories/new
    about: Privately, never in a public issue.
  - name: Ask a question or share an idea
    url: https://github.com/Smana/maku/discussions
    about: Anything that is not a defect or a concrete request.
```

`.github/ISSUE_TEMPLATE/bug.yaml`:

```yaml
name: Something is broken
description: Maku did something wrong, or did nothing.
labels: [bug]
body:
  - type: textarea
    id: what
    attributes:
      label: What happened, and what did you expect?
      description: Remove tokens, keys and private code before you paste logs.
    validations:
      required: true
  - type: textarea
    id: steps
    attributes:
      label: How can we see it too?
    validations:
      required: true
  - type: input
    id: version
    attributes:
      label: Version
      description: "`maku version`, or the chart's version"
    validations:
      required: true
  - type: dropdown
    id: where
    attributes:
      label: Where does it run?
      options: [The laptop demo, A cluster I installed, The documentation or the website, Somewhere else]
    validations:
      required: true
  - type: textarea
    id: doctor
    attributes:
      label: Output of `maku doctor`, if you have it
      render: text
```

`.github/ISSUE_TEMPLATE/feature.yaml`:

```yaml
name: Something is missing
description: What you need, and what you do today without it.
labels: [enhancement]
body:
  - type: textarea
    id: need
    attributes:
      label: What are you trying to do?
    validations:
      required: true
  - type: textarea
    id: today
    attributes:
      label: How do you manage without it?
  - type: checkboxes
    id: help
    attributes:
      label: Would you like to work on it?
      options:
        - label: Yes, with some guidance
```

`.github/ISSUE_TEMPLATE/demo.yaml`:

```yaml
name: I tried the demo
description: It worked, or it did not. Both help, and it takes two minutes.
title: "Demo: "
body:
  - type: dropdown
    id: result
    attributes:
      label: How far did you get?
      options: [A pull request was opened, It started but no pull request, It did not start, I stopped before starting]
    validations:
      required: true
  - type: input
    id: time
    attributes:
      label: How long did it take, roughly?
  - type: input
    id: machine
    attributes:
      label: Your system
      placeholder: Linux or macOS, memory, Docker or something else
    validations:
      required: true
  - type: textarea
    id: hard
    attributes:
      label: What was unclear, slow or wrong?
      description: Remove keys and tokens before you paste output.
  - type: textarea
    id: next
    attributes:
      label: Would you run it on a real repository? What stops you?
```

`.github/ISSUE_TEMPLATE/comparison.yaml`:

```yaml
name: The comparison page is wrong
description: A cell about Maku or another product is wrong or out of date.
title: "Compare: "
labels: [documentation]
body:
  - type: input
    id: product
    attributes:
      label: Which product?
    validations:
      required: true
  - type: textarea
    id: cell
    attributes:
      label: Which line, and what should it say?
    validations:
      required: true
  - type: input
    id: source
    attributes:
      label: A public link that shows it
      description: The product's own documentation or code. The page only prints what has a source.
    validations:
      required: true
  - type: checkboxes
    id: affiliation
    attributes:
      label: You and the product
      options:
        - label: I work on this product
```

`.github/PULL_REQUEST_TEMPLATE.md`:

```markdown
## What changes, and why

## How it was checked

<!-- The commands you ran and what they said. `task check` for code. Say what you did not check. -->
```

- [ ] **Step 3: Link them from the contributor guide**

```diff
--- a/CONTRIBUTING.md
+++ b/CONTRIBUTING.md
@@ -3,4 +3,6 @@
 The coding conventions, the package map and the security rules are in [AGENTS.md](AGENTS.md),
 the one guide for humans and agents alike. This page covers the workflow around them.
+[GOVERNANCE.md](GOVERNANCE.md) says how decisions are made and how to become a maintainer, and
+[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) how we treat each other.
 
 ## Prerequisites
```

- [ ] **Step 4: Check and commit**

```bash
for f in .github/ISSUE_TEMPLATE/*; do yq -e . "$f" >/dev/null || echo "invalid: $f"; done
task docs && task names
git add CODE_OF_CONDUCT.md GOVERNANCE.md MAINTAINERS.md ADOPTERS.md .github CONTRIBUTING.md
git commit -m "docs: say how the project is run, who maintains it and how to join"
```

- [ ] **Step 5: After the merge, look at the result**

Run: `gh api repos/Smana/maku/community/profile --jq '.health_percentage, (.files | map_values(. != null))'`
Expected: every file `true`. Open <https://github.com/Smana/maku/issues/new/choose> and check that the four forms render.

---

### Task 5: One stable release a month

**Files:**
- Create: `hack/stable.sh`, `hack/stable_test.sh`, `website/data/stable.json`, `website/layouts/_shortcodes/stable.html`
- Modify: `taskfile.yaml` (`scripts`), `website/content/docs/install/_index.md`, `website/content/docs/operate/upgrading.md`, `README.md`

**Interfaces:**
- Produces: `hack/stable.sh vNEW vPREVIOUS UPGRADE_RUN_URL`, which writes `website/data/stable.json` as `{version, date, from, upgradeRun}`; the shortcode `{{< stable >}}`, which prints it, or says that none is named while `version` is null.

- [ ] **Step 1: Write the failing test**, `hack/stable_test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# hack/stable.sh against a fake gh: it writes the file for a release that is old enough and uncorrected,
# and refuses a young one (unless it is a security fix), a corrected one and a missing
# proof of the upgrade.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
cat > "$tmp/gh" <<'EOF2'
#!/usr/bin/env bash
case "$2" in
  */releases/tags/*) echo "2027-01-10T00:00:00Z" ;;
  */releases\?*) printf 'v0.70.1\nv0.70.0\nv0.69.0\n' ;;
esac
EOF2
chmod +x "$tmp/gh"
run=https://github.com/Smana/maku/actions/runs/123
name() { GH="$tmp/gh" NOW=$(date -d "$1" +%s) STABLE_FILE="$tmp/stable.json" bash hack/stable.sh "${@:2}"; }
refuses() { if out=$(name "${@:2}" 2>&1); then echo "FAIL: passed: ${*:2}" >&2; exit 1; fi; grep -qF "$1" <<<"$out" || { echo "FAIL: want \"$1\": $out" >&2; exit 1; }; }
name 2027-01-18T00:00:00Z v0.70.1 v0.65.0 "$run"
[ "$(jq -c . "$tmp/stable.json")" = '{"version":"v0.70.1","date":"2027-01-18","from":"v0.65.0","upgradeRun":"'"$run"'"}' ] ||
  { echo "FAIL: $(cat "$tmp/stable.json")" >&2; exit 1; }
refuses 'is 6 days old' 2027-01-16T12:00:00Z v0.70.1 v0.65.0 "$run"
SECURITY=1 name 2027-01-16T12:00:00Z v0.70.1 v0.65.0 "$run"
refuses 'v0.70.1 corrects v0.70.0' 2027-01-18T00:00:00Z v0.70.0 v0.65.0 "$run"
refuses "the upgrade test's run" 2027-01-18T00:00:00Z v0.70.1 v0.65.0 'it passed on my laptop'
echo "==> stable_test: ok"
```

- [ ] **Step 2: Run it to see it fail**

Run: `bash hack/stable_test.sh`
Expected: FAIL, `hack/stable.sh: No such file or directory`

- [ ] **Step 3: Write the script**, `hack/stable.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Names a release stable: hack/stable.sh vNEW vPREVIOUS (the previous stable, or the release NEW was
# upgraded from the first time). It refuses a release younger than seven days, or one a later patch of the
# same minor corrects. The upgrade test is run by hand before it, and its run is recorded.
#   hack/stable.sh v0.70.1 v0.65.0 https://github.com/Smana/maku/actions/runs/123
# SECURITY=1 names a security fix at once: the seven days are skipped, never the upgrade test.
# GH names another gh; NOW (epoch seconds) overrides the clock.
set -euo pipefail
cd "$(dirname "$0")/.."
new=${1:?usage: hack/stable.sh vNEW vPREVIOUS UPGRADE_RUN_URL} from=${2:?vPREVIOUS} run=${3:?UPGRADE_RUN_URL}
gh=${GH:-gh} now=${NOW:-$(date +%s)} data=${STABLE_FILE:-website/data/stable.json}

[[ $new =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && $from =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "a release is vX.Y.Z" >&2; exit 2; }
[[ $run =~ ^https://github\.com/Smana/maku/actions/runs/[0-9]+$ ]] || { echo "the upgrade test's run is a Smana/maku Actions URL" >&2; exit 2; }
published=$("$gh" api "repos/Smana/maku/releases/tags/$new" --jq .published_at)
age=$(((now - $(date -d "$published" +%s)) / 86400))
[ "$age" -ge 7 ] || [ "${SECURITY:-}" = 1 ] || { echo "$new is $age days old: a stable release has run for seven" >&2; exit 1; }
patch=$("$gh" api "repos/Smana/maku/releases?per_page=100" --jq '.[].tag_name' |
  grep -E "^${new%.*}\.[0-9]+$" | sort -V | tail -1)
[ "$patch" = "$new" ] || { echo "$patch corrects $new: name that one, once it is seven days old" >&2; exit 1; }
jq -n --arg v "$new" --arg d "$(date -u -d "@$now" +%F)" --arg f "$from" --arg r "$run" \
  '{version: $v, date: $d, from: $f, upgradeRun: $r}' > "$data"
echo "==> $data: $new is stable, upgraded from $from"
```

- [ ] **Step 4: Run the test**

Run: `bash hack/stable_test.sh`
Expected: `==> stable_test: ok`

- [ ] **Step 5: Show it on the site**

`website/data/stable.json`:

```json
{"version": null}
```

`website/layouts/_shortcodes/stable.html`:

```html
{{- /* The month's stable release, from data/stable.json (hack/stable.sh writes it). */ -}}
{{- $s := hugo.Data.stable -}}
{{- with $s.version -}}
<p><strong>Stable: <a href="https://github.com/Smana/maku/releases/tag/{{ . }}">{{ . }}</a></strong>, named on {{ time.Format "2 January 2006" $s.date }}. The <a href="{{ $s.upgradeRun }}">upgrade from {{ $s.from }}</a> was tested.</p>
{{- else -}}
<p><strong>No stable release has been named yet.</strong> Install the <a href="https://github.com/Smana/maku/releases/latest">latest release</a>.</p>
{{- end -}}
```

```diff
--- a/README.md
+++ b/README.md
@@ -62,5 +62,6 @@ maku setup claude      # or codex, opencode, gemini, cursor, copilot
 
 What is proven live and what comes next: [Status & roadmap](https://maku.build/docs/status/) and the
-[latest release](https://github.com/Smana/maku/releases/latest). CRDs are `v1alpha1`.
+[latest release](https://github.com/Smana/maku/releases/latest). To install, prefer the month's
+[stable release](https://maku.build/docs/install/#stable-release). CRDs are `v1alpha1`.
 
 ## Pilot Maku with your team
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -85,4 +85,6 @@ tasks:
       - bash hack/values-contract_test.sh
       - bash hack/subissues-probe_test.sh
+      - bash hack/stable_test.sh
+      - shellcheck hack/stable.sh hack/stable_test.sh
       - bash hack/lock-check_test.sh
       - bash hack/lock-check.sh
--- a/website/content/docs/install/_index.md
+++ b/website/content/docs/install/_index.md
@@ -19,4 +19,10 @@ The factory never takes a webhook: it polls GitHub. Only the web front door, and
 `transport: events`, need a route ([exposure]({{< relref "/docs/install/exposure.md" >}})).
 
+## Which release {#stable-release}
+
+{{< stable >}}
+
+[What stable means]({{< relref "/docs/operate/upgrading.md#stable-releases" >}}).
+
 ## What you bring
 
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -28,6 +28,19 @@ otherwise:
 | Verify | **System** (`/system`, the gear) shows the broker's and the factory's versions and flags skew; the preflight (`helm test`, or `maku preflight`) checks Secrets, CRDs and exposure | Zero skew, preflight green |
 
+## Stable releases {#stable-releases}
+
+Maku ships several releases a week and names one a month stable. A stable release has run for seven days on
+the author's platform with no later fix, and the upgrade to it from the stable release before was tested on
+a cluster.
+
+| | |
+|---|---|
+| Supported upgrade path | From one stable release to the next |
+| Fixes for an older release | None: a fix is a new release |
+| A security fix | A new release, named stable at once, after the upgrade test and without the seven days |
+
 ## Contents
 
+- [Stable releases](#stable-releases)
 - [How an upgrade runs](#upgrade-flow)
 - [On `main`, after v0.64.1](#unreleased)
```

- [ ] **Step 6: Check both states, then commit**

```bash
task scripts && task docs && task site:check
out=$(mktemp -d); (cd website && hugo --quiet -d "$out") && grep -c 'No stable release has been named yet' "$out/docs/install/index.html"
chmod +x hack/stable.sh hack/stable_test.sh
git add README.md hack/stable.sh hack/stable_test.sh taskfile.yaml website
git commit -m "docs(install): name one release a month stable, after an upgrade test"
```

Expected: `1`

- [ ] **Step 7: Name the first one, in January 2027** (a person does this, once a month)

```bash
new=v0.NN.P previous=v0.65.0        # previous: the last stable release; v0.65.0 the first time
gh workflow run demo-e2e.yaml -R Smana/maku --ref "$new" -f only=install -f upgrade_from="$previous"
gh run list -R Smana/maku --workflow demo-e2e.yaml --limit 1 --json url,status,conclusion
```

When it is done, open the run's summary. **A green job whose summary says "install upgrade skipped" proves nothing**: the release it starts from was too old to install that way. Then:

```bash
hack/stable.sh "$new" "$previous" "<the run's URL>"
```

and open a PR with the one changed file.

---

### Task 6: Repository settings (the owner)

Nothing here can be done from a branch. The owner runs it, or approves each line.

- [ ] **Step 1: Discussions**, before Task 4's PR merges, because its form links there. In Settings, General, Features: enable Discussions, with the categories Q&A, Ideas and Show and tell.

- [ ] **Step 2: Topics**

```bash
gh repo edit Smana/maku --remove-topic factory-ai \
  --add-topic kubernetes --add-topic software-factory --add-topic gitops --add-topic coding-agents \
  --add-topic ai-agents --add-topic platform-engineering --add-topic cloud-native
```

- [ ] **Step 3: The OpenSSF Best Practices badge**: fill in the passing questionnaire at <https://www.bestpractices.dev/> for `github.com/Smana/maku` and answer what is true. Add the badge to the README only once it says "passing".

- [ ] **Step 4: Read the score again** on a Tuesday (the workflow runs on Mondays)

Run: `curl -s https://api.securityscorecards.dev/projects/github.com/Smana/maku | jq '.score, (.checks[] | select(.score < 10) | "\(.name) \(.score)")'`
Expected: Vulnerabilities about 7 after Task 2; Maintained 10 after 28 December; Signed-Releases rising with each signed release, 10 after five.

---

## Acceptance

| Spec | Proved by |
|---|---|
| 1. `task check` refuses a drifted lock | Task 1, Steps 4 and 7 |
| 2. OSV lists only the ignored entries and `orjson` | Task 2, Step 5 |
| 3. `gh attestation verify` accepts a release's binary | Task 3, Step 5, after a release |
| 4. The community profile is complete | Task 4, Step 5 |
| 5. Scorecard reads 8 or more | Task 6, Step 4, after five signed releases |
