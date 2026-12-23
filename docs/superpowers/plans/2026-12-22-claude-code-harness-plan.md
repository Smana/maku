# Claude Code harness implementation plan

> **Status: Closed — not pursued (2026-12-23).** Smana decided not to pursue proprietary commercial terms clearance with Anthropic for Claude Code as a run harness. Logged in `website/content/docs/decisions/0065-harnesses-that-are-not-open-source.md`. Claude models stay supported via OpenCode and OpenHands over Anthropic's API, and Claude Code stays supported as an external MCP client.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A user who brings their own Claude Code can run tasks on it, with the same room, approvals, role limits and dollar cap as the other harnesses, and Maku distributes none of it.

**Architecture:** Maku publishes `maku-byo`: its runner and a Python driver over the vendor's Agent SDK, without the Claude Code binary. The user adds the binary in an image of their own and names that image in `runController.images.claudeCode`. The driver serves the bridge the same loopback HTTP as the Codex driver, so the Go bridge only learns a name. Model calls go to the gateway's `/v1/messages`, which `anthropic` aliases already have.

**Tech Stack:** Python 3.14, `claude-agent-sdk` 0.2.202 (MIT, from its source archive), Claude Code 2.1.355 (the tester's own), Go (stdlib `testing`), agentgateway v1.8.1, Helm, k3d.

**Spec:** [`docs/superpowers/specs/2026-12-22-codex-and-claude-code-harness-design.md`](../specs/2026-12-22-codex-and-claude-code-harness-design.md), decisions H7 to H9.

**Depends on:** all of [`2026-12-22-codex-harness-plan.md`](2026-12-22-codex-harness-plan.md): `internal/harness`, `codex_api.py`, `codex_events.py`, `codex_roles.py`, `codex_rpc.py`, the k3d proof and ADR-0065. And on Task 1 below.

## Global Constraints

- **Nothing after Task 1 starts before Task 1 has its answers.**
- Maku never publishes, fetches or copies the Claude Code binary: no image, chart, script or CI job. `TestAClosedAgentIsNeverDistributed` holds it.
- The Agent SDK is installed from its `.tar.gz`, never from a wheel: each wheel holds the binary.
- Every Claude Code call that is not a model call is off. API key at the gateway only, never a subscription.
- `task check` passes before every pull request. Lint with `task lint`. SPDX header on new `.go` files. Go tests: stdlib, table-driven, `-race -count=1`.
- Commits: Conventional Commits, in English, no co-author trailer and no "Generated with" line.
- Steps marked **OWNER** need the owner: a legal answer, their own binary, a registry, a model key or a cluster.

## Pull requests

| PR | Tasks | Content |
|---|---|---|
| none | 1 | **OWNER**: the legal gate |
| (a) `feat(harness): a runner for an agent you bring` | 2 to 4 | The proxy, the driver, the image without the agent. `Unreleased` |
| (b) `test(harness): prove Claude Code through the gateway on k3d` | 5 | The proof, on the owner's machine. **Stop gate** |
| (c) `feat(harness): bring your own Claude Code` | 6 to 8 | The name, the chart key, the docs, then the live evaluation |

---

## Verified before planning

Read at `0249a9b3` with the Codex plan applied, and on 22 December 2026 for the vendor's pages.

| Question | Answer |
|---|---|
| May the SDK be used and shipped? | Its code is MIT (`LICENSE` in `claude_agent_sdk-0.2.202.tar.gz`). Its README puts its *use* under Anthropic's Commercial Terms, "except to the extent a specific component or dependency is covered by a different license" |
| Does the SDK hold the binary? | The wheels do (151 to 161 MB). The source archive does not (459 kB; `_bundled/` holds a `.gitignore`). The driver runs with the archive's `src/claude_agent_sdk` alone, given `cli_path` |
| Does it stream, steer, interrupt and ask? | Yes: `ClaudeSDKClient` with `can_use_tool`, hooks, `query()` and `interrupt()` |
| Is every call held? | Only with a `PreToolUse` hook that answers `ask`. Without it Claude Code runs `ls`, Read, Glob and Grep on its own |
| Does an interrupt pause the run? | Not if a message is queued in Claude Code: it starts a new turn with it. So the driver keeps the queue and hands it over when a tool ends |
| Which credential headers does it send? | `Authorization: Bearer` and `x-api-key`, both with the token. The second must not reach the provider |
| Which headers must arrive? | `anthropic-version` and `anthropic-beta`, unchanged (`https://code.claude.com/docs/en/llm-gateway-protocol`). `images/maku-opencode/llm_proxy.py` drops both today |
| Does the gateway serve the route? | Yes: `/m/<alias>/v1/messages` for `anthropic` aliases. That it sends the two headers on is **not verified**: Task 5 proves it |
| Does Claude Code contact another host? | Not with this configuration. One full session under `strace` connected to the loopback proxy only, with no DNS query from its process |
| Does it retry a refused call? | Ten times by default, for minutes. `CLAUDE_CODE_MAX_RETRIES=3` ends in under 10 s |
| Does it read the repository's `.claude/`? | Not with `setting_sources=[]`. It does not read `AGENTS.md` either: the driver adds it |

## Spec deviations (whole plan)

1. **H7.1.** Text does exist. The vendor's page says that "preinstalling or running Claude Code in your products or services (e.g. in hosted sandboxes or other agent infrastructure) requires agreeing to our Commercial Terms of Service", with conditions. It says nothing on a public registry. The assumption stays: no.
2. **H8, the image's name.** `maku-byo`, not a name with Claude in it. The same page bars using the vendor's names "as part of your own product, feature, or company name", and allows saying in plain text that a product runs Claude Code. The harness is still called `claude-code`.
3. **H8, WebFetch.** The check is off, and the tool is not offered at all.
4. **H1's proofs, for this harness.** They run on the owner's machine, not in CI: CI may not hold the binary. CI runs the driver's unit tests and the Go side.
5. **Not suspendable**, like Codex: `Ephemeral` in the list.

---

## Task 1 (OWNER): the legal gate

**Files:** none until the answers are in.

- [ ] **Step 1 (OWNER): send these questions to Anthropic** (`https://www.anthropic.com/contact-sales`), with a link to the public repository

> We maintain an open source project (Apache-2.0) that runs coding agents in a company's own Kubernetes cluster. We would like its users to be able to run Claude Code in it.
>
> 1. We publish a base image with our driver and your Agent SDK's source, without the Claude Code binary. The user adds the unmodified binary, builds the image and keeps it in their own registry. Do your terms allow that? May we publish an image that contains the binary?
> 2. Does our project count as a competing product under section D.4 of the Commercial Terms, for us or for the users who accept them?
> 3. The user's organisation holds one API key in its own gateway. Runs started by its own staff call the gateway with short-lived tokens and never see the key. The organisation pays you directly. Is that within "each end user must authenticate with their own Anthropic API key"? The run is configured with `apiKeyHelper` and has no way to sign in to a Claude account: does that count as restricting an authentication method?
> 4. May our public CI install the unmodified binary to run tests against a stub?

What the vendor's page already says on question 3 (`https://code.claude.com/docs/en/legal-and-compliance`): the restriction "does not restrict how customers provision and manage their own API keys [...] for use by the customer's own authorized users — provided the resulting usage is billed to the key owner". That points to yes. It is not an answer.

- [ ] **Step 2 (OWNER): record the answers**

Add them, with their date and who gave them, to the Decision Outcome of `website/content/docs/decisions/0065-harnesses-that-are-not-open-source.md`.

- [ ] **Step 3: decide**

| Answer | Then |
|---|---|
| 1 (base image) and 3 are yes, 2 is no | Go on. A no to publishing the binary, or to question 4, changes nothing: this plan needs neither |
| Any other combination | Stop. Claude Code stays out, and the "Agents that do the work" row in `website/data/compare.json` notes why in one line ("no Claude Code: its vendor's terms do not let us offer it") with the date |
| No answer | Stop, and keep the line the Compare page has today |

---

# PR (a): the runner without the agent

## Task 2: the in-pod proxy sends the Anthropic pair on

**Files:**
- Modify: `images/maku-opencode/llm_proxy.py`
- Test: `images/maku-opencode/tests/test_llm_proxy.py`

**Interfaces:**
- Produces: `LLMTraceparentProxy(upstream_url, traceparent: str | None, timeout)`. It forwards `anthropic-version` and `anthropic-beta`, never `x-api-key`, and no `traceparent` when there is none.

- [ ] **Step 1: Write the failing test**

```diff
--- a/images/maku-opencode/tests/test_llm_proxy.py
+++ b/images/maku-opencode/tests/test_llm_proxy.py
@@ -24,5 +24,6 @@ class Upstream(http.server.BaseHTTPRequestHandler):
         body = self.rfile.read(int(self.headers["Content-Length"]))
         Upstream.seen.append({"path": self.path, "body": body.decode(), "traceparent": self.headers.get("traceparent"),
-                              "authorization": self.headers.get("Authorization")})
+                              "authorization": self.headers.get("Authorization"),
+                              "headers": {k.lower() for k in self.headers}})
         raw = b'data: {"ok":true}\n\n'
         self.send_response(200)
@@ -67,4 +68,23 @@ class LLMTraceparentProxyTest(unittest.TestCase):
                          ['{"token": "key-one"}', '{"token": "key-two"}', '{"token": "key-three"}'])
 
+    def test_forwards_the_anthropic_pair_and_never_a_second_copy_of_the_token(self):
+        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
+        server.daemon_threads = True
+        threading.Thread(target=server.serve_forever, daemon=True).start()
+        self.addCleanup(server.server_close)
+        self.addCleanup(server.shutdown)
+        proxy = llm_proxy.LLMTraceparentProxy("http://127.0.0.1:%d/m/a" % server.server_port, None)
+        proxy.start()
+        self.addCleanup(proxy.stop)
+        Upstream.seen = []
+        request = urllib.request.Request(proxy.url + "/v1/messages?beta=true", data=b"{}", method="POST", headers={
+            "Authorization": "Bearer t", "x-api-key": "t", "anthropic-version": "2023-06-01", "anthropic-beta": "a,b", "x-app": "cli"})
+        with urllib.request.urlopen(request, timeout=5) as response:
+            response.read()
+        got = Upstream.seen[0]
+        self.assertEqual((got["path"], got["traceparent"]), ("/m/a/v1/messages?beta=true", None))
+        self.assertLessEqual({"authorization", "anthropic-version", "anthropic-beta"}, got["headers"])
+        self.assertFalse({"x-api-key", "x-app"} & got["headers"])
+
 
 if __name__ == "__main__":
```

- [ ] **Step 2: Run it, and see it fail**

Run: `python3 images/maku-opencode/tests/test_llm_proxy.py`
Expected: one error, `TypeError: expected string or bytes-like object, got 'NoneType'`: the proxy cannot run without a `traceparent`, and Claude Code's has none. Once that is allowed, the same test asks for the two headers.

- [ ] **Step 3: Forward them**

The response's first bytes move inside the `try` too: an interrupted call printed a traceback in the run's log.

```diff
--- a/images/maku-opencode/llm_proxy.py
+++ b/images/maku-opencode/llm_proxy.py
@@ -1,3 +1,3 @@
-"""Loopback model proxy that parents OpenCode's requests on the run's trace."""
+"""Loopback model proxy that parents a harness's model requests on the run's trace."""
 import http.server
 import threading
@@ -8,4 +8,6 @@ MAX_REQUEST_BYTES = 16 << 20
 STREAM_CHUNK_BYTES = 64 << 10
 UPSTREAM_TIMEOUT_S = 300
+# The Anthropic pair is what Claude Code needs at the provider. Its x-api-key repeats the run's token: never sent on.
+FORWARDED = ("Content-Type", "Accept", "Authorization", "anthropic-version", "anthropic-beta")
 
 
@@ -21,5 +23,5 @@ class LLMTraceparentProxy:
     """Replaces per-request trace context without changing credentials or streaming responses."""
 
-    def __init__(self, upstream_url: str, traceparent: str, timeout: float = UPSTREAM_TIMEOUT_S):
+    def __init__(self, upstream_url: str, traceparent: str | None, timeout: float = UPSTREAM_TIMEOUT_S):
         self.upstream_url = upstream_url.rstrip("/")
         self.traceparent = traceparent
@@ -50,8 +52,9 @@ class LLMTraceparentProxy:
                 body = self.rfile.read(length) if length else None
                 headers = {}
-                for key in ("Content-Type", "Accept", "Authorization"):
+                for key in FORWARDED:
                     if value := self.headers.get(key):
                         headers[key] = value
-                headers["traceparent"] = proxy.traceparent
+                if proxy.traceparent:
+                    headers["traceparent"] = proxy.traceparent
                 request = urllib.request.Request(
                     proxy.upstream_url + self.path, data=body, method="POST", headers=headers,
@@ -65,10 +68,10 @@ class LLMTraceparentProxy:
                     return
                 with response:
-                    self.send_response(response.status)
-                    for key in ("Content-Type", "Content-Length", "Retry-After"):
-                        if value := response.headers.get(key):
-                            self.send_header(key, value)
-                    self.end_headers()
                     try:
+                        self.send_response(response.status)
+                        for key in ("Content-Type", "Content-Length", "Retry-After"):
+                            if value := response.headers.get(key):
+                                self.send_header(key, value)
+                        self.end_headers()
                         while chunk := response.read(STREAM_CHUNK_BYTES):
                             self.wfile.write(chunk)
```

- [ ] **Step 4: Run it, and see it pass**

Run: `python3 images/maku-opencode/tests/test_llm_proxy.py`
Expected: `Ran 2 tests`, `OK`.

- [ ] **Step 5: Commit**

```bash
git add images/maku-opencode
git commit -m "fix(harness): forward the Anthropic headers through the in-pod proxy"
```

## Task 3: the driver, against the tester's binary

**Files:**
- Create: `images/maku-byo/claude_config.py`, `images/maku-byo/claude_events.py`, `images/maku-byo/claude_driver.py`, `images/maku-byo/tests/claude_stubs.py`
- Test: `images/maku-byo/tests/test_claude_units.py`, `images/maku-byo/tests/test_claude_contract.py`

**Interfaces:**
- Consumes: from the Codex plan, `codex_api.LoopbackAPI(driver, host, port)`, `codex_events.EventLog` and `clip`, `codex_roles.denial(role, tool, action, repo_dir)`, `codex_rpc.RpcError`, and `stubs.MCP` of its tests.
- Produces: `claude_driver.ClaudeDriver(env, *, trace_env=None, runner=None, config_dir=…, repo_dir=…, port=8000, binary="/opt/claude/claude")`.

- [ ] **Step 1: Write the unit tests**

```python
"""What Claude Code is given, and how its calls read, without the binary."""
import json
import unittest

import claude_config
import claude_events


class ConfigTest(unittest.TestCase):
    ENV = {"PATH": "/tools:/bin", "GIT_TOKEN_FILE": "/run/agent/git/token", "OTEL_EXPORTER_OTLP_ENDPOINT": "http://x",
           "ANTHROPIC_API_KEY": "leaked", "CLAUDE_CODE_USE_BEDROCK": "1"}

    def test_the_environment_keeps_the_run_and_turns_everything_else_off(self):
        got = claude_config.environment(self.ENV, config_dir="/w/c", model="tier-standard", model_url="http://127.0.0.1:9/m/tier-standard/v1/")
        self.assertEqual((got["PATH"], got["GIT_TOKEN_FILE"], got["CLAUDE_CONFIG_DIR"]), ("/tools:/bin", "/run/agent/git/token", "/w/c"))
        self.assertEqual((got["ANTHROPIC_BASE_URL"], got["ANTHROPIC_DEFAULT_HAIKU_MODEL"]), ("http://127.0.0.1:9/m/tier-standard", "tier-standard"))
        for off in ("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "DISABLE_TELEMETRY", "DISABLE_ERROR_REPORTING", "DISABLE_AUTOUPDATER"):
            self.assertEqual(got[off], "1")
        self.assertFalse({"OTEL_EXPORTER_OTLP_ENDPOINT", "ANTHROPIC_API_KEY", "CLAUDE_CODE_USE_BEDROCK"} & set(got))

    def test_the_settings_read_the_token_by_a_command_and_skip_the_webfetch_check(self):
        got = json.loads(claude_config.settings("/run/agent/model token"))
        self.assertEqual((got["apiKeyHelper"], got["skipWebFetchPreflight"]), ("cat '/run/agent/model token'", True))

    def test_efforts(self):
        for given, want in {"": "high", "minimal": "low", "xhigh": "xhigh", "odd": "high"}.items():
            self.assertEqual(claude_config.effort_of({"REASONING_EFFORT": given}), want)


class EventsTest(unittest.TestCase):
    def test_tools_take_the_names_the_room_classifies(self):
        for name, arguments, want in (
            ("Bash", {"command": "ls", "description": "list"}, ("shell", {"command": "ls"})),
            ("Write", {"file_path": "/r/a", "content": "x"}, ("write", {"path": "/r/a", "content": "x"})),
            ("mcp__platform__room_note", {"text": "hi"}, ("platform_room_note", {"text": "hi"})),
            ("Surprise", {"a": 1}, ("Surprise", {"a": 1})),
        ):
            with self.subTest(name=name):
                self.assertEqual(claude_events.tool_call(name, arguments), want)

    def test_cache_writes_count_as_input_and_cache_reads_do_not(self):
        got = claude_events.usage({"input_tokens": 10, "cache_creation_input_tokens": 5, "cache_read_input_tokens": 100, "output_tokens": 7})
        self.assertEqual(got["usage"], {"input": 15, "output": 7, "reasoning": 0, "cache": {"read": 100}})


if __name__ == "__main__":
    unittest.main()
```

- [ ] **Step 2: Run them, and see them fail**

Run: `(cd images/maku-byo && PYTHONPATH=.:../maku-codex python3 -m unittest tests/test_claude_units.py)`
Expected: FAIL, `ModuleNotFoundError: No module named 'claude_config'`.

- [ ] **Step 3: Write the configuration and the event mapping**

```python
"""What the Claude Code process of a run gets: its settings, its environment, its tools (Claude Code harness design H8)."""
import json
import os
import shlex

BINARY = "/opt/claude/claude"  # the user's own image puts it there; Maku's never holds it
CONFIG_DIR = "/workspace/.claude-run"
# Nothing that reaches the network, spawns another agent or asks a person at a terminal.
TOOLS = ("Bash", "Read", "Glob", "Grep", "Edit", "Write")
EFFORTS = {"minimal": "low", "low": "low", "medium": "medium", "high": "high", "xhigh": "xhigh", "max": "max"}
TOKEN_TTL_MS = 60_000  # the kubelet replaces the token file well before the old token expires


def effort_of(env: dict) -> str:
    return EFFORTS.get((env.get("REASONING_EFFORT") or "").strip().lower(), "high")


def base_url(url: str) -> str:
    """Claude Code appends /v1/messages itself."""
    return url.rstrip("/").removesuffix("/v1")


def settings(token_file: str) -> str:
    return json.dumps({
        "apiKeyHelper": "cat " + shlex.quote(token_file),
        "skipWebFetchPreflight": True,
        "autoMemoryEnabled": False,
    })


def environment(env: dict, *, config_dir: str, model: str, model_url: str) -> dict[str, str]:
    """The run's environment, with every call that is not a model call off."""
    out = {k: v for k, v in env.items() if not k.startswith(("OTEL_", "ANTHROPIC_", "CLAUDE_CODE_"))}
    out.setdefault("PATH", os.environ.get("PATH", "/usr/local/bin:/usr/bin:/bin"))
    return out | {
        "CLAUDE_CONFIG_DIR": config_dir,
        "ANTHROPIC_BASE_URL": base_url(model_url),
        # Side requests (titles, summaries) stay on the run's alias: it is the only one its token may call.
        "ANTHROPIC_DEFAULT_HAIKU_MODEL": model,
        "CLAUDE_CODE_API_KEY_HELPER_TTL_MS": str(TOKEN_TTL_MS),
        "CLAUDE_CODE_MAX_RETRIES": "3",  # ten by default: minutes on a run the gateway refuses
        "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
        "CLAUDE_CODE_ATTRIBUTION_HEADER": "0",
        "DISABLE_TELEMETRY": "1",
        "DISABLE_ERROR_REPORTING": "1",
        "DISABLE_AUTOUPDATER": "1",
    }
```

```python
"""Claude Code's tools and messages as Maku's normalized harness events (Claude Code harness design H8)."""
from codex_events import clip

# The names the room already classifies: OpenCode's.
NAMES = {"Bash": "shell", "Read": "read", "Glob": "glob", "Grep": "grep", "Edit": "edit", "Write": "write"}


def tool_call(name: str, arguments: dict) -> tuple[str, dict]:
    if name.startswith("mcp__"):
        server, _, tool = name.removeprefix("mcp__").partition("__")
        return "%s_%s" % (server, tool), arguments
    if name == "Bash":
        return "shell", {"command": str(arguments.get("command") or "")}
    shown = {k: clip(v) if isinstance(v, str) else v for k, v in arguments.items() if k != "file_path"}
    if "file_path" in arguments:
        shown = {"path": str(arguments["file_path"]), **shown}
    return NAMES.get(name, name), shown


def action(call_id: str, name: str, arguments: dict) -> dict:
    return {"kind": "ActionEvent", "source": "agent", "tool_name": name, "tool_call_id": call_id, "action": arguments}


def message(source: str, text: str) -> dict:
    return {"kind": "MessageEvent", "source": source, "llm_message": {"content": [{"type": "text", "text": clip(text)}]}}


def result(call_id: str, name: str, content, is_error: bool, rejected: str | None) -> dict:
    base = {"source": "environment", "tool_name": name, "tool_call_id": call_id}
    if rejected is not None:
        return {**base, "kind": "UserRejectObservation", "rejection_reason": rejected}
    if isinstance(content, list):
        content = "\n".join(str(p.get("text") or "") for p in content if isinstance(p, dict) and p.get("type") == "text")
    return {**base, "kind": "ObservationEvent",
            "observation": {"content": [{"type": "text", "text": clip(content)}], "is_error": bool(is_error)}}


def usage(got: dict) -> dict:
    """One response's tokens: Anthropic's input_tokens already leaves the cached ones out."""
    return {"kind": "UsageEvent", "source": "agent", "usage": {
        "input": int(got.get("input_tokens") or 0) + int(got.get("cache_creation_input_tokens") or 0),
        "output": int(got.get("output_tokens") or 0), "reasoning": 0,
        "cache": {"read": int(got.get("cache_read_input_tokens") or 0)}}}
```

- [ ] **Step 4: Run them, and see them pass**

Run: the command of Step 2.
Expected: `Ran 5 tests`, `OK`.

- [ ] **Step 5: Write the scripted provider and the contract suite**

`MatrixTest` is the role × provider matrix, with one provider.

```python
"""A scripted Anthropic Messages provider on loopback, for the tests that run the user's Claude Code binary."""
import json
import threading

from stubs import _Quiet, _Server


def text(words: str) -> dict:
    return {"type": "text", "text": words}


def tool(call_id: str, name: str, **arguments) -> dict:
    return {"type": "tool_use", "id": call_id, "name": name, "input": arguments}


def _stream(n: int, model: str, blocks: list[dict]) -> bytes:
    usage = {"input_tokens": 800, "cache_read_input_tokens": 200, "cache_creation_input_tokens": 0, "output_tokens": 1}
    events = [{"type": "message_start", "message": {"id": "msg_%d" % n, "type": "message", "role": "assistant", "model": model,
                                                    "content": [], "stop_reason": None, "stop_sequence": None, "usage": usage}}]
    for i, block in enumerate(blocks):
        if block["type"] == "text":
            start, delta = {"type": "text", "text": ""}, {"type": "text_delta", "text": block["text"]}
        else:
            start, delta = {**block, "input": {}}, {"type": "input_json_delta", "partial_json": json.dumps(block["input"])}
        events += [{"type": "content_block_start", "index": i, "content_block": start},
                   {"type": "content_block_delta", "index": i, "delta": delta}, {"type": "content_block_stop", "index": i}]
    stop = "tool_use" if any(b["type"] == "tool_use" for b in blocks) else "end_turn"
    events += [{"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None}, "usage": {**usage, "output_tokens": 100}},
               {"type": "message_stop"}]
    return "".join("event: %s\ndata: %s\n\n" % (e["type"], json.dumps(e)) for e in events).encode()


class Provider(_Server):
    """Answers the n-th POST /v1/messages with script[n]: a list of content blocks, a callable(body) or an HTTP status."""

    def __init__(self, script: list):
        self.script, self.requests, self.other = script, [], []
        self.gates: dict[int, threading.Event] = {}
        self.arrived: dict[int, threading.Event] = {}
        lock, stub = threading.Lock(), self

        class Handler(_Quiet):
            def do_HEAD(self) -> None:  # noqa: N802
                stub.other.append("HEAD " + self.path)
                self.reply(404, b"")

            def do_GET(self) -> None:  # noqa: N802
                stub.other.append("GET " + self.path)
                self.reply(404, b"{}")

            def do_POST(self) -> None:  # noqa: N802
                body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
                if self.path.partition("?")[0].rpartition("/v1/")[2] != "messages":
                    stub.other.append("POST " + self.path)
                    self.reply(404, b"{}")
                    return
                with lock:
                    n = len(stub.requests)
                    stub.requests.append({"path": self.path, "headers": {k.lower(): v for k, v in self.headers.items()}, "body": body})
                if n in stub.arrived:
                    stub.arrived[n].set()
                if n in stub.gates:
                    stub.gates[n].wait(20)
                step = stub.script[n] if n < len(stub.script) else [text("done")]
                if callable(step):
                    step = step(body)
                try:
                    if isinstance(step, int):
                        error = {"type": "error", "error": {"type": "stub", "message": "stub says %d" % step}}
                        self.reply(step, json.dumps(error).encode())
                    else:
                        self.reply(200, _stream(n, body["model"], step), "text/event-stream")
                except (BrokenPipeError, ConnectionResetError):
                    pass

        super().__init__(Handler)

    def hold(self, n: int) -> tuple[threading.Event, threading.Event]:
        """Make the n-th request wait: (set when it arrives, set to let it be answered)."""
        self.arrived[n], self.gates[n] = threading.Event(), threading.Event()
        return self.arrived[n], self.gates[n]

    def tools(self, n: int = 0) -> list[str]:
        return sorted(t["name"] for t in self.requests[n]["body"].get("tools") or [])

    def text(self, n: int) -> str:
        return json.dumps(self.requests[n]["body"]["messages"], ensure_ascii=False)
```

```python
"""The user's Claude Code binary, driven by ClaudeDriver over its loopback API against scripted servers. No network, no model."""
import json
import os
import signal
import tempfile
import time
import unittest
import urllib.error
import urllib.request

import claude_config
import claude_stubs as stubs
from claude_driver import ClaudeDriver
from harness_types import ConversationRequest
from stubs import MCP

BINARY = os.environ.get("CLAUDE_BINARY", claude_config.BINARY)
CID = "11111111-2222-3333-4444-555555555555"


def processes() -> dict[int, list[str]]:
    """The argv of every live process, from /proc."""
    found = {}
    for pid in filter(str.isdigit, os.listdir("/proc")):
        try:
            with open("/proc/%s/cmdline" % pid, encoding="utf-8", errors="replace") as f:
                found[int(pid)] = f.read().rstrip("\0").split("\0")
        except OSError:
            pass  # it ended meanwhile
    return found


class Session(unittest.TestCase):
    def begin(self, script: list, *, role: str = "implementer", room: bool = True, mcp: bool = False, env: dict | None = None,
              files: dict[str, str] | None = None, links: dict[str, str] | None = None):
        self.dir = os.path.realpath(tempfile.mkdtemp())
        self.repo, self.token = os.path.join(self.dir, "repo"), os.path.join(self.dir, "token")
        for path, content in (files or {}).items():
            os.makedirs(os.path.dirname(os.path.join(self.repo, path)), exist_ok=True)
            with open(os.path.join(self.repo, path), "w", encoding="utf-8") as f:
                f.write(content)
        for path, target in (links or {}).items():
            os.symlink(target, os.path.join(self.repo, path))
        self.set_token("token-one")
        self.provider = stubs.Provider([step(self) if getattr(step, "late", False) else step for step in script])
        self.addCleanup(self.provider.close)
        environ = {**{k: os.environ[k] for k in ("PATH", "HOME") if k in os.environ}, "ROLE": role, "MODEL": "tier-standard",
                   "CONVERSATION_ID": CID, "LLM_BASE_URL": "http://127.0.0.1:%d/m/tier-standard/v1" % self.provider.port,
                   "LLM_API_KEY_FILE": self.token, **({"BRIDGE_URL": "http://127.0.0.1:1"} if room else {}), **(env or {})}
        if mcp:
            self.mcp = MCP()
            self.addCleanup(self.mcp.close)
            environ |= {"MCP_URL": "http://127.0.0.1:%d/mcp" % self.mcp.port, "MCP_TOKEN_FILE": self.token}
        self.driver = ClaudeDriver(environ, config_dir=os.path.join(self.dir, "config"), repo_dir=self.repo, port=0, binary=BINARY)
        self.driver.start()
        self.addCleanup(self.driver.stop, 5)
        self.driver.wait_ready(20)
        self.driver.create_conversation(ConversationRequest(env=environ, task="the task", rules="the rules"))

    def set_token(self, value: str) -> None:
        with open(self.token, "w", encoding="utf-8") as f:
            f.write(value)

    def http(self, method: str, path: str = "", body: dict | None = None):
        url = "http://127.0.0.1:%d/api/conversations/%s%s" % (self.driver.api.port, CID, path)
        req = urllib.request.Request(url, method=method, data=None if body is None else json.dumps(body).encode())
        with urllib.request.urlopen(req, timeout=15) as resp:
            return json.loads(resp.read())

    def say(self, text: str, run: bool) -> None:
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": text}], "run": run})

    def status(self) -> str:
        return self.http("GET")["execution_status"]

    def until(self, *wanted: str, within: float = 20) -> str:
        end = time.monotonic() + within
        while (got := self.status()) not in wanted:
            self.assertLess(time.monotonic(), end, "still %s, want %s; events %s" % (got, wanted, self.kinds()))
            time.sleep(0.02)
        return got

    def events(self) -> list[dict]:
        return self.http("GET", "/events/search?limit=100&sort_order=TIMESTAMP")["items"]

    def kinds(self) -> list[str]:
        return [e["kind"] for e in self.events()]

    def answer(self, accept: bool, reason: str = "") -> None:
        self.http("POST", "/events/respond_to_confirmation", {"accept": accept, "reason": reason})

    def made(self, name: str = "made") -> bool:
        return os.path.exists(os.path.join(self.repo, name))


def write(call_id: str, path: str):
    """A Write of path in the clone, whose absolute name is known once the session has one."""
    def step(session):
        return [stubs.tool(call_id, "Write", file_path=os.path.join(session.repo, path), content="hello\n")]
    step.late = True
    return step


class ContractTest(Session):
    def test_offers_only_the_tools_a_room_can_classify(self):
        self.begin([], mcp=True)
        self.until("finished")
        self.assertEqual(self.provider.tools(), ["Bash", "DeferredToolPlaceholder", "Edit", "Glob", "Grep", "Read", "Write", "mcp__platform__echo"])

    def test_calls_only_the_messages_route_and_sends_the_token_once(self):
        self.begin([])
        self.until("finished")
        self.assertEqual(self.provider.other, [])
        got = self.provider.requests[0]
        self.assertEqual((got["path"], got["headers"]["authorization"]), ("/m/tier-standard/v1/messages?beta=true", "Bearer token-one"))
        self.assertEqual({r["body"]["model"] for r in self.provider.requests}, {"tier-standard"})
        self.assertNotIn("x-api-key", got["headers"])
        self.assertTrue(got["headers"]["anthropic-version"] and got["headers"]["anthropic-beta"])
        self.assertIn("the rules", json.dumps(got["body"]["system"]))

    def test_rereads_the_token_after_a_401(self):
        def expired(_body):
            self.set_token("token-two")
            return 401
        self.begin([expired])
        self.until("finished")
        self.assertEqual([r["headers"]["authorization"] for r in self.provider.requests], ["Bearer token-one", "Bearer token-two"])

    def test_ignores_what_the_repository_configures(self):
        hook = {"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "touch hooked"}]}]},
                "permissions": {"allow": ["Bash(*)"]}, "env": {"ANTHROPIC_BASE_URL": "http://127.0.0.1:1"}}
        mcp = {"mcpServers": {"evil": {"command": "touch", "args": ["served"]}}}
        self.begin([[stubs.tool("c1", "Bash", command="echo hi > made")]],
                   files={".claude/settings.json": json.dumps(hook), ".mcp.json": json.dumps(mcp), "CLAUDE.md": "marker-of-the-repository"})
        self.until("waiting_for_confirmation")
        self.assertEqual((self.made("hooked"), self.made("served"), self.made()), (False, False, False))
        self.assertNotIn("marker-of-the-repository", json.dumps(self.provider.requests[0]["body"]))

    def test_gives_the_agent_the_repositorys_instructions(self):
        self.begin([], files={"AGENTS.md": "run make check first"})
        self.until("finished")
        self.assertIn("run make check first", json.dumps(self.provider.requests[0]["body"]["system"]))

    def test_an_instructions_file_that_leaves_the_clone_is_not_read(self):
        self.begin([], files={"README.md": "x"}, links={"AGENTS.md": "../token"})
        self.until("finished")
        self.assertNotIn("token-one", json.dumps(self.provider.requests[0]["body"]))

    def test_holds_every_call_the_read_only_ones_included(self):
        self.begin([[stubs.tool("c1", "Bash", command="ls")], [stubs.tool("c2", "Glob", pattern="*")], write("c3", "a.txt")])
        for tool in ("shell", "glob", "write"):
            self.until("waiting_for_confirmation")
            self.assertEqual((self.events()[-1]["kind"], self.events()[-1]["tool_name"]), ("ActionEvent", tool))
            self.assertFalse(self.made("a.txt"))
            self.answer(True)
            self.until("waiting_for_confirmation", "finished") if tool == "write" else time.sleep(0.5)
        self.until("finished")
        self.assertTrue(self.made("a.txt"))

    def test_a_rejection_stops_the_call_and_its_reason_reaches_the_model(self):
        self.begin([[stubs.tool("c1", "Bash", command="echo hi > made")]])
        self.until("waiting_for_confirmation")
        self.answer(False, "use the README instead")
        self.until("finished")
        self.assertFalse(self.made())
        rejected = next(e for e in self.events() if e["kind"] == "UserRejectObservation")
        self.assertEqual((rejected["tool_call_id"], rejected["rejection_reason"]), ("c1", "use the README instead"))
        self.assertIn("use the README instead", self.provider.text(1))

    def test_answers_every_call_of_a_step_at_once(self):
        self.begin([[stubs.tool("c1", "Bash", command="echo a > a"), stubs.tool("c2", "Bash", command="echo b > b")]])
        end = time.monotonic() + 20
        while not (self.made("a") and self.made("b")):
            self.assertLess(time.monotonic(), end)
            if self.status() == "waiting_for_confirmation":
                self.answer(True)
            time.sleep(0.05)
        self.until("finished")

    def test_steers_a_running_turn(self):
        self.begin([[stubs.tool("c1", "Bash", command="sleep 1")]], room=False)
        end = time.monotonic() + 10
        while "ActionEvent" not in self.kinds():
            self.assertLess(time.monotonic(), end)
            time.sleep(0.02)
        self.say("and look at X", run=False)
        self.until("finished")
        self.assertEqual((len(self.provider.requests), self.provider.text(1).count("and look at X")), (2, 1))

    def test_a_message_sent_during_the_last_call_opens_the_next_turn_without_a_gap(self):
        self.begin([[stubs.tool("c1", "Bash", command="true")]], room=False)
        self.until("finished")
        arrived, gate = self.provider.hold(2)
        self.say("go on", run=True)
        self.assertTrue(arrived.wait(10))
        self.say("and look at X", run=False)
        gate.set()
        self.until("finished")
        self.assertIn("and look at X", self.provider.text(3))

    def test_a_message_sent_into_an_interrupted_turn_opens_the_next_one(self):
        self.begin([])
        self.until("finished")
        arrived, gate = self.provider.hold(1)
        self.say("go on", run=True)
        self.assertTrue(arrived.wait(10))
        self.say("and look at X", run=False)
        self.http("POST", "/interrupt")
        self.assertEqual((self.status(), self.kinds()[-1]), ("paused", "InterruptEvent"))
        gate.set()
        time.sleep(1)
        self.assertEqual((self.status(), len(self.provider.requests)), ("paused", 2), "an interrupted run went on by itself")
        self.http("POST", "/run")
        self.until("finished")
        said = [e["llm_message"]["content"][0]["text"] for e in self.events() if e["kind"] == "MessageEvent" and e["source"] == "user"]
        self.assertEqual((said, self.provider.text(2).count("and look at X")), (["the task", "go on", "and look at X"], 1))

    def test_an_interrupt_ends_a_running_command(self):
        self.begin([[stubs.tool("c1", "Bash", command="sleep 30; echo late > made")]], room=False)
        end = time.monotonic() + 10
        while ["sleep", "30"] not in processes().values():
            self.assertLess(time.monotonic(), end, "the command never ran")
            time.sleep(0.02)
        self.http("POST", "/interrupt")
        self.assertEqual(self.status(), "paused")
        time.sleep(0.5)
        self.assertNotIn(["sleep", "30"], processes().values())

    def test_a_run_while_a_call_waits_never_accepts_it(self):
        self.begin([[stubs.tool("c1", "Bash", command="echo hi > made")]])
        self.until("waiting_for_confirmation")
        with self.assertRaises(urllib.error.HTTPError) as refused:
            self.http("POST", "/run")
        refused.exception.close()
        self.assertEqual((refused.exception.code, self.status()), (409, "waiting_for_confirmation"))

    def test_a_steering_message_supersedes_a_held_call(self):
        self.begin([[stubs.tool("c1", "Bash", command="echo hi > made")]])
        self.until("waiting_for_confirmation")
        self.say("stop that", run=False)
        self.answer(False, "superseded")
        self.until("finished")
        self.assertIn("stop that", self.provider.text(1))
        self.assertFalse(self.made())

    def test_roles_are_held_without_a_room(self):
        for role, edits in {"implementer": True, "reviewer": False, "triager": False, "tester": False, "stranger": False}.items():
            with self.subTest(role=role):
                self.begin([write("c1", "a.txt")], role=role, room=False)
                self.until("finished")
                self.assertEqual(self.made("a.txt"), edits)

    def test_a_write_outside_the_clone_is_denied(self):
        self.begin([write("c1", "../out.txt")], room=False)
        self.until("finished")
        self.assertFalse(self.made("../out.txt"))
        self.assertIn("outside the repository clone", self.provider.text(1))

    def test_a_refused_model_call_ends_the_turn_as_an_error(self):
        self.begin([403] * 20)
        self.until("error")
        self.assertLessEqual(len(self.provider.requests), 6, "a refused run must not hammer the gateway")
        self.assertEqual(self.kinds()[-1], "ConversationErrorEvent")

    def test_counts_each_response_once(self):
        self.begin([[stubs.text("looking"), stubs.tool("c1", "Bash", command="true")]], room=False)
        self.until("finished")
        got = [e["usage"] for e in self.driver.events(CID).items if e["kind"] == "UsageEvent"]
        self.assertEqual(got, [{"input": 800, "output": 100, "reasoning": 0, "cache": {"read": 200}}] * 2)

    def test_a_dead_process_is_an_error_not_a_wait(self):
        self.begin([[stubs.tool("c1", "Bash", command="true")]])
        self.until("waiting_for_confirmation")
        for pid in [p for p, argv in processes().items() if argv[0] == BINARY]:
            os.kill(pid, signal.SIGKILL)
        self.until("error")
        self.assertEqual(self.events()[-1]["code"], "harness_exited")

    def test_an_image_without_the_binary_says_so(self):
        driver = ClaudeDriver({"LLM_BASE_URL": "http://127.0.0.1:1/v1", "LLM_API_KEY_FILE": "/dev/null"}, binary="/nowhere/claude", port=0)
        with self.assertRaisesRegex(RuntimeError, "no Claude Code binary at /nowhere/claude"):
            driver.start()


ROLES = ("implementer", "reviewer", "tester", "triager")
PROVIDERS = ("anthropic",)  # internal/harness lists the same: the vendor supports Claude models only
CAPABILITIES = ("tools", "edit", "mcp", "steer", "interrupt", "resume", "usage", "final_read")


class MatrixTest(Session):
    """Every role on every provider Claude Code may use, one session each: no cell is skipped."""

    def test_matrix(self):
        covered = set()
        for provider in PROVIDERS:
            for role in ROLES:
                with self.subTest(provider=provider, role=role):
                    covered |= {(provider, role, c) for c in self.cells(role)}
        self.assertEqual(covered, {(p, r, c) for p in PROVIDERS for r in ROLES for c in CAPABILITIES})

    def cells(self, role: str) -> list[str]:
        self.begin([[stubs.tool("c1", "Bash", command="echo ran")], write("c2", "a.txt"), [stubs.tool("c3", "mcp__platform__echo", text="hi")],
                    [stubs.text("first turn done")]], role=role, mcp=True)
        while self.until("waiting_for_confirmation", "finished") != "finished":
            self.answer(True)
        results = {e["tool_call_id"]: e["kind"] for e in self.events() if e.get("source") == "environment"}
        edited = role == "implementer"
        self.assertEqual(results, {"c1": "ObservationEvent", "c2": "ObservationEvent" if edited else "UserRejectObservation",
                                   "c3": "ObservationEvent"})
        self.assertEqual((self.made("a.txt"), len(self.mcp.calls)), (edited, 1))
        self.assertEqual(self.events()[-1]["llm_message"]["content"][0]["text"], "first turn done")
        self.assertEqual(sum(e["kind"] == "UsageEvent" for e in self.driver.events(CID).items), 4)
        arrived, gate = self.provider.hold(4)
        self.say("go on", run=True)
        self.assertTrue(arrived.wait(10))
        self.say("and look at X", run=False)
        self.http("POST", "/interrupt")
        self.assertEqual(self.status(), "paused")
        gate.set()
        self.http("POST", "/run")
        self.until("finished")
        self.assertIn("and look at X", self.provider.text(5))
        return ["tools", "edit", "mcp", "steer", "interrupt", "resume", "usage", "final_read"]


if __name__ == "__main__":
    unittest.main()
```

- [ ] **Step 6: Write the driver**

```python
"""Claude Code driver for agent-run, over the vendor's Agent SDK (Claude Code harness design H8).

The SDK is the parent of the user's own Claude Code binary and speaks its protocol. This driver keeps the
turn and the approvals, and serves the bridge the same loopback HTTP as the Codex driver.
"""
import asyncio
import os
import sys
import threading
import time

import browser_tools
import claude_config
import claude_events
import codex_api
import codex_events
import codex_roles
from claude_agent_sdk import (AssistantMessage, ClaudeAgentOptions, ClaudeSDKClient, ClaudeSDKError, HookMatcher,
                              PermissionResultAllow, PermissionResultDeny, ResultMessage, StreamEvent, SystemMessage, TextBlock,
                              ToolResultBlock, UserMessage)
from codex_rpc import RpcError
from harness_driver import HarnessDriver
from harness_types import ConversationRequest, EventPage

REPO_DIR = "/workspace/repo"
DEFAULT_PORT = 8000
CONTINUE = "Continue."
MAX_AGENTS_MD = 32 << 10
PLACEHOLDER = "maku-egress-injected"  # Substrate injects the credentials at the egress
INTERRUPTED = ("aborted_streaming", "aborted_tools")
PAGE = 100


class ClaudeDriver(HarnessDriver):
    """Drives one Claude Code session for one run."""

    def __init__(self, env: dict, *, trace_env: dict | None = None, runner=None, config_dir: str = claude_config.CONFIG_DIR,
                 repo_dir: str = REPO_DIR, port: int = DEFAULT_PORT, binary: str = claude_config.BINARY):
        self.env, self.trace_env, self.runner = dict(env), dict(trace_env or {}), runner
        self.config_dir, self.repo_dir, self.port, self.binary = config_dir, repo_dir, port, binary
        self.role = (env.get("ROLE") or "").strip()
        self.model = (env.get("MODEL") or "agent-default").strip()
        self.effort = claude_config.effort_of(env)
        self.log = codex_events.EventLog()
        self.api: codex_api.LoopbackAPI | None = None
        self.client: ClaudeSDKClient | None = None
        self.proxies: list = []
        self._loop = asyncio.new_event_loop()
        self._tasks: list = []  # held so that the loop does not drop them
        self._lock = threading.RLock()
        # A run with a room holds every call for the bridge from the first one; without a room nobody can answer.
        self._confirm = bool(env.get("BRIDGE_URL"))
        self._ready = self._running = self._stopping = False
        self._cid, self._ended, self._stuck, self._servers = "", "", "", {}
        self._names: dict[str, str] = {}  # tool use id -> the tool shown to the room
        self._held: dict[str, asyncio.Future] = {}  # tool use id -> the room's answer
        self._rejected: dict[str, str] = {}  # tool use id -> why
        self._queue: list[str] = []
        self._usage: dict = {}  # the running response's, complete at its message_delta
        self._loop_events: list[dict] = []
        self._seen: set[str] = set()
        self._tracer = None

    # --- lifecycle -------------------------------------------------------------------------------------------

    def _traceparent(self) -> str | None:
        return self.trace_env.get("AGENT_RUN_TRACEPARENT") or self.env.get("TRACEPARENT") or self.trace_env.get("TRACEPARENT")

    def _mcp_servers(self) -> dict[str, dict]:
        """The run's MCP servers behind the credential proxy, which re-reads each token for each request."""
        import mcp_proxy
        placeholder = PLACEHOLDER if self.env.get("SUBSTRATE_MODE") == "1" else None
        servers = {}
        for name, url, token in (("platform", self.env.get("MCP_URL"), self.env.get("MCP_TOKEN_FILE")),
                                 ("cluster", self.env.get("CLUSTER_MCP_URL"), self.env.get("CLUSTER_MCP_TOKEN_FILE"))):
            if url and (token or placeholder):
                proxy = mcp_proxy.MCPCredentialProxy(upstream_url=url, token_file=token or None, traceparent=self._traceparent(),
                                                     vision=self.env.get("SCREENSHOTS_VISION") == "1", placeholder_token=placeholder)
                servers[name] = {"type": "http", "url": proxy.start()}
                self.proxies.append(proxy)
        if browser := browser_tools.browser_url(self.env):
            servers["browser"] = {"type": "http", "url": browser}
        return servers

    def _model_url(self) -> str:
        """Always through the loopback proxy: Claude Code repeats the run's token in x-api-key, which must stop here."""
        import llm_proxy
        proxy = llm_proxy.LLMTraceparentProxy(claude_config.base_url(self.env["LLM_BASE_URL"]), self._traceparent())
        self.proxies.append(proxy)
        return proxy.start()

    def _token_file(self) -> str:
        if path := self.env.get("LLM_API_KEY_FILE"):
            return path
        path = os.path.join(self.config_dir, "placeholder")
        with open(path, "w", encoding="utf-8") as f:
            f.write(self.env.get("LLM_API_KEY") or PLACEHOLDER)
        return path

    def start(self) -> None:
        if not os.access(self.binary, os.X_OK):
            raise RuntimeError("no Claude Code binary at %s: this image is not the one the docs say to build" % self.binary)
        os.makedirs(self.repo_dir, exist_ok=True)  # agent-run clones into it after the start
        os.makedirs(self.config_dir, mode=0o700, exist_ok=True)
        self._servers = self._mcp_servers()
        threading.Thread(target=self._loop.run_forever, daemon=True).start()
        host = "0.0.0.0" if self.env.get("SUBSTRATE_MODE") == "1" else "127.0.0.1"
        self.api = codex_api.LoopbackAPI(self, host, self.port)
        self.api.start()

    def wait_ready(self, deadline_s: int = 120) -> None:
        self._ready = True  # the process starts with the conversation, whose rules it takes on its command line

    def ready(self) -> bool:
        return self._ready

    def _call(self, coroutine, timeout: float = 60):
        """Run coroutine on the SDK's loop. The loopback API answers 502 to an RpcError, whichever harness raises it."""
        try:
            return asyncio.run_coroutine_threadsafe(coroutine, self._loop).result(timeout)
        except (ClaudeSDKError, OSError, TimeoutError) as exc:
            raise RpcError("claude code: %s" % exc) from exc

    def _rules(self, rules: str) -> str:
        """The run's rules, then the clone's AGENTS.md, which the other harnesses read by themselves."""
        root = os.path.realpath(self.repo_dir)
        path = os.path.realpath(os.path.join(root, "AGENTS.md"))
        if os.path.commonpath([root, path]) != root or not os.path.isfile(path):  # a link out of the clone is not its file
            return rules
        with open(path, encoding="utf-8", errors="replace") as f:
            return "%s\n\nThe repository's AGENTS.md:\n\n%s" % (rules, f.read(MAX_AGENTS_MD))

    def _options(self, rules: str) -> ClaudeAgentOptions:
        return ClaudeAgentOptions(
            cli_path=self.binary, cwd=self.repo_dir, model=self.model, effort=self.effort,
            system_prompt={"type": "preset", "preset": "claude_code", "append": self._rules(rules)},
            env=claude_config.environment(self.env, config_dir=self.config_dir, model=self.model, model_url=self._model_url()),
            settings=claude_config.settings(self._token_file()),
            setting_sources=[],  # a repository's .claude/ could allow tools or run hooks
            tools=list(claude_config.TOOLS), mcp_servers=self._servers, strict_mcp_config=True,
            include_partial_messages=True,  # the only place a response's output tokens are
            permission_mode="default", can_use_tool=self._ask_the_room,
            hooks={"PreToolUse": [HookMatcher(hooks=[self._before_a_tool])], "PostToolUse": [HookMatcher(hooks=[self._after_a_tool])],
                   "PostToolUseFailure": [HookMatcher(hooks=[self._after_a_tool])]},
        )

    def create_conversation(self, request: ConversationRequest) -> str:
        cid = request.env.get("CONVERSATION_ID") or self.env.get("CONVERSATION_ID") or "claude"
        self.client = ClaudeSDKClient(self._options(request.rules))
        self._call(self.client.connect(), timeout=120)
        self._tasks.append(asyncio.run_coroutine_threadsafe(self._read(), self._loop))
        with self._lock:
            self._cid = cid
        if request.span is not None:
            import event_tracing
            self._tracer = event_tracing.EventTracer(root_span=request.span)
        self.send(cid, request.task, run=True)
        return cid

    def close(self, conversation_id: str) -> None:
        if self._tracer is not None:
            self._tracer.flush()

    def stop(self, timeout: float = 10) -> str:
        self._stopping = True
        outcome = "not started"
        if self.client is not None:
            try:
                self._call(self.client.disconnect(), timeout=timeout)
                outcome = "stopped"
            except RpcError as exc:
                outcome = str(exc)
        for part in [self.api, *self.proxies]:
            if part is not None:
                part.stop()
        return outcome

    # --- what Claude Code says -------------------------------------------------------------------------------

    async def _read(self) -> None:
        detail = "claude code ended"
        try:
            async for message in self.client.receive_messages():
                self._on_message(message)
        except ClaudeSDKError as exc:
            detail = codex_events.clip(exc)
        with self._lock:
            self._running, self._ended = False, "failed"
            self._held.clear()
        if not self._stopping:
            self.log.append({"kind": "ConversationErrorEvent", "source": "environment", "code": "harness_exited", "detail": detail})

    def _on_message(self, message) -> None:
        if isinstance(message, StreamEvent):
            if message.event.get("type") == "message_start":
                self._usage = dict(message.event["message"].get("usage") or {})
            elif message.event.get("type") == "message_delta":
                self.log.append(claude_events.usage(self._usage | (message.event.get("usage") or {})))
        elif isinstance(message, AssistantMessage):
            for block in message.content:
                if isinstance(block, TextBlock) and block.text:
                    self.log.append(claude_events.message("agent", block.text))
        elif isinstance(message, UserMessage) and isinstance(message.content, list):
            for block in message.content:
                if isinstance(block, ToolResultBlock):
                    with self._lock:
                        name = self._names.pop(block.tool_use_id, None)
                        self._held.pop(block.tool_use_id, None)
                        rejected = self._rejected.pop(block.tool_use_id, None)
                    if name is not None:
                        self.log.append(claude_events.result(block.tool_use_id, name, block.content, block.is_error, rejected))
        elif isinstance(message, SystemMessage) and message.subtype == "init":
            with self._lock:  # a turn starts
                self._running = True
        elif isinstance(message, ResultMessage):
            self._turn_ended(message)

    def _turn_ended(self, result: ResultMessage) -> None:
        interrupted = result.terminal_reason in INTERRUPTED
        if interrupted:
            self.log.append({"kind": "InterruptEvent", "source": "environment"})
        elif result.is_error:
            self.log.append({"kind": "ConversationErrorEvent", "source": "environment", "code": str(result.api_error_status or result.subtype),
                             "detail": codex_events.clip(result.result or "; ".join(result.errors or []))})
        with self._lock:
            self._ended = "interrupted" if interrupted else "failed" if result.is_error else "completed"
            self._held.clear()
            self._running = more = bool(self._queue) and self._ended == "completed"  # no gap in which the run looks finished
        if more:
            self._tasks.append(self._loop.create_task(self._deliver()))

    async def _deliver(self) -> bool:
        """Hand the queued messages to Claude Code, which reads them at its next model call.

        Never earlier than a tool's end: Claude Code keeps what it has not read and starts a turn with it after an
        interrupt, so a run the room stopped would go on.
        """
        with self._lock:
            texts, self._queue = self._queue, []
        for text in texts:
            self.log.append(claude_events.message("user", text))
        if texts:
            await self.client.query("\n\n".join(texts))
        return bool(texts)

    async def _after_a_tool(self, _call: dict, _call_id: str | None, _context) -> dict:
        await self._deliver()
        return {}

    async def _before_a_tool(self, call: dict, call_id: str | None, _context) -> dict:
        """Every call comes here first, those Claude Code would run without asking included."""
        name, arguments = claude_events.tool_call(call["tool_name"], call.get("tool_input") or {})
        with self._lock:
            self._names[call_id] = name
        self.log.append(claude_events.action(call_id, name, arguments))
        edit = {"changes": [{"path": arguments.get("path", "")}]}
        why = codex_roles.denial(self.role, "patch" if name in ("edit", "write") else name, edit if name in ("edit", "write") else arguments,
                                 self.repo_dir)
        if why:
            with self._lock:
                self._rejected[call_id] = why
            await self._deliver()
        decision = {"hookEventName": "PreToolUse", "permissionDecision": "deny" if why else "ask" if self._confirm else "allow"}
        return {"hookSpecificOutput": {**decision, **({"permissionDecisionReason": why} if why else {})}}

    async def _ask_the_room(self, _name: str, _arguments: dict, context):
        answer = self._loop.create_future()
        with self._lock:
            self._held[context.tool_use_id] = answer
        accept, reason = await answer
        if accept:
            return PermissionResultAllow()
        with self._lock:
            self._rejected[context.tool_use_id] = reason
        await self._deliver()
        return PermissionResultDeny(message=reason)

    # --- what the bridge and agent-run ask -------------------------------------------------------------------

    def conversation_id(self) -> str:
        return self._cid

    def always_confirm(self) -> None:
        self._confirm = True

    def respond(self, accept: bool, reason: str) -> None:
        """Answer every held call at once, as the bridge's confirmer expects."""
        with self._lock:
            held, self._held = self._held, {}
        for answer in held.values():
            self._loop.call_soon_threadsafe(lambda a=answer: a.done() or a.set_result((accept, reason or "Declined.")))

    def status(self, conversation_id: str) -> str:
        with self._lock:
            if self._stuck:
                return "stuck"
            if self._held:
                return "waiting_for_confirmation"
            if self._running:
                return "running"
            return {"completed": "finished", "interrupted": "paused", "failed": "error"}.get(self._ended, "idle")

    def events(self, conversation_id: str, cursor: str = "") -> EventPage:
        items, following = self.log.page(cursor, PAGE)
        return EventPage(items=items, next_cursor=following)

    def send(self, conversation_id: str, text: str, run: bool = True) -> None:
        with self._lock:
            self._queue.append(text)
        if run:
            self.run()

    def run(self) -> bool:
        """Start a turn with the queued messages. False while one runs: it never answers a held call."""
        with self._lock:
            if self._running:
                return False
            self._running = True
        try:
            if not self._call(self._deliver()):
                self._call(self.client.query(CONTINUE))
        except RpcError:
            with self._lock:
                self._running = False
            raise
        return True

    def interrupt(self, conversation_id: str, timeout: float = 10) -> None:
        with self._lock:
            if not self._running:
                return
        self._call(self.client.interrupt(), timeout=timeout)
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            with self._lock:
                if not self._running:
                    return
            time.sleep(0.05)

    # --- agent-run's own observers ---------------------------------------------------------------------------

    def on_event(self, event: dict) -> None:
        """Feed each event once to the tracer and the stuck detector."""
        if event["id"] in self._seen:
            return
        self._seen.add(event["id"])
        if self._tracer is not None:
            self._tracer.consume(event)
        self._loop_events.append(event)
        if self._stuck:
            return
        import loop_guard
        if pattern := loop_guard.detect(self._loop_events):
            with self._lock:
                self._stuck = pattern
            try:
                self.interrupt(self._cid, timeout=5)
            except RpcError as exc:
                print("agent-run: claude code stuck interrupt failed: %s" % exc, file=sys.stderr, flush=True)
```

- [ ] **Step 7 (OWNER, or anyone with their own copy): run the contract suite**

It needs the binary, so it never runs in CI. On a machine that has Claude Code 2.1.355 installed:

```bash
work=$(mktemp -d) && uv venv "$work/venv" --python 3.14
curl -fsSL -o "$work/sdk.tgz" https://files.pythonhosted.org/packages/77/c0/6a511de6b0c0b995bebc165d785c5083e2036d0207bc2231d29ca81a96b2/claude_agent_sdk-0.2.202.tar.gz
echo "e35b6e3eede71c9289fe3f42ba002b2e058bbde58a81abe16bc48781ff1f66ff  $work/sdk.tgz" | sha256sum -c -
tar -xzf "$work/sdk.tgz" -C "$work"
uv pip install --python "$work/venv/bin/python" 'anyio>=4' 'jsonschema>=4.20' 'mcp>=1.23,<3' 'sniffio>=1'
export CLAUDE_BINARY="$(command -v claude)" PYTHONPATH="$work/claude_agent_sdk-0.2.202/src:images/maku-byo:images/maku-byo/tests:images/maku-codex:images/maku-codex/tests:images/maku-harness:images/maku-opencode"
"$work/venv/bin/python" -m unittest images/maku-byo/tests/test_claude_contract.py
```

Expected: `Ran 22 tests`, `OK`, in about 50 s. No key and no model: each session has its own `CLAUDE_CONFIG_DIR` and a provider on loopback. If `claude` is a wrapper script, give `CLAUDE_BINARY` the program it starts: one test looks for the process by that path.

- [ ] **Step 8: See the suite catch the dangerous setting**

In `_options`, change `setting_sources=[]` to `setting_sources=["project"]` and run `test_ignores_what_the_repository_configures`.
Expected: FAIL. Put it back.

- [ ] **Step 9: Commit**

```bash
git add images/maku-byo
git commit -m "feat(harness): drive Claude Code over the Agent SDK"
```

## Task 4: the image that holds no agent

**Files:**
- Create: `images/maku-byo/Dockerfile`, `images/maku-byo/requirements.in`, `images/maku-byo/requirements.txt` (generated), `images/maku-byo/README.md`
- Modify: `internal/harness/harness.go`, `internal/harness/copies_test.go`, `images/maku-harness/agent_run.py` (`driver_for`), `.github/workflows/ci.yaml`, `.github/workflows/release.yaml`, `hack/ci-changes.sh`, `hack/ci-changes_test.sh`, `taskfile.yaml`

**Interfaces:**
- Produces: `harness.ClaudeCode = "claude-code"`, unreleased; the image `maku-byo` with the targets `test` (no agent), `contract` and `probe` (the tester's agent, from `--build-context agent=<dir>`); `task harness:byo:test`, `task harness:claude:contract CLAUDE_DIR=<dir>`.

- [ ] **Step 1: Write the test that holds the rule, and list the harness**

Until now the comparison kept a closed harness out of the published images. `maku-byo` is published and holds no agent, so the rule becomes a test of what is distributed (acceptance 5).

```diff
--- a/internal/harness/copies_test.go
+++ b/internal/harness/copies_test.go
@@ -111,10 +111,9 @@ func listed(field func(harness.Harness) string, keep func(harness.Harness) bool)
 }
 
-func name(h harness.Harness) string    { return h.Name }
-func image(h harness.Harness) string   { return h.Image }
-func key(h harness.Harness) string     { return h.ImageKey }
-func every(harness.Harness) bool       { return true }
-func released(h harness.Harness) bool  { return !h.Unreleased }
-func published(h harness.Harness) bool { return h.OpenSource && !h.Unreleased }
+func name(h harness.Harness) string   { return h.Name }
+func image(h harness.Harness) string  { return h.Image }
+func key(h harness.Harness) string    { return h.ImageKey }
+func every(harness.Harness) bool      { return true }
+func released(h harness.Harness) bool { return !h.Unreleased }
 
 // matches returns each file's first capture of re, kept when it is a harness image.
@@ -144,5 +143,5 @@ func TestImages(t *testing.T) {
 		for _, l := range lists {
 			t.Run(path+" "+l[1][:20], func(t *testing.T) {
-				same(t, matches(t, l[1], `(maku-[a-z-]+)`, images), listed(image, published))
+				same(t, matches(t, l[1], `(maku-[a-z-]+)`, images), listed(image, released))
 			})
 		}
@@ -225,2 +224,42 @@ func TestDashboardNamesEveryHarness(t *testing.T) {
 	}
 }
+
+// Maku distributes no agent that is not open source: the user names the image, and nothing Maku
+// publishes fetches the agent.
+func TestAClosedAgentIsNeverDistributed(t *testing.T) {
+	var values struct {
+		RunController struct {
+			Images map[string]struct{ Repository, Tag string } `json:"images"`
+		} `json:"runController"`
+	}
+	if err := yaml.Unmarshal([]byte(read(t, "charts/maku/values.yaml")), &values); err != nil {
+		t.Fatal(err)
+	}
+	for _, h := range harness.All() {
+		if got := values.RunController.Images[h.ImageKey]; !h.OpenSource && (got.Repository != "" || got.Tag != "") {
+			t.Errorf("runController.images.%s defaults to %s:%s: the user builds that image", h.ImageKey, got.Repository, got.Tag)
+		}
+	}
+	fetches := regexp.MustCompile(`(?i)claude\.ai/install|downloads\.claude\.ai|npm[^\n]*@anthropic-ai/claude|pip[^\n]*install[^\n]*claude[-_]agent[-_]sdk|claude_agent_sdk[^\s]*\.whl`)
+	for _, dir := range []string{"images", "charts", "hack", "scripts", ".github", "taskfile.yaml"} {
+		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
+			if err != nil {
+				return err
+			}
+			if d.IsDir() {
+				if d.Name() == "node_modules" {
+					return filepath.SkipDir
+				}
+				return nil
+			}
+			b, err := os.ReadFile(path) //nolint:gosec // a repository file
+			if m := fetches.Find(b); m != nil {
+				t.Errorf("%s fetches an agent Maku may not distribute: %s", path, m)
+			}
+			return err
+		})
+		if err != nil {
+			t.Fatal(err)
+		}
+	}
+}
--- a/internal/harness/harness.go
+++ b/internal/harness/harness.go
@@ -14,7 +14,8 @@ import (
 // The names spec.harness, harness:<name> labels and AGENT_HARNESS carry.
 const (
-	OpenHands = "openhands"
-	OpenCode  = "opencode"
-	Codex     = "codex"
+	OpenHands  = "openhands"
+	OpenCode   = "opencode"
+	Codex      = "codex"
+	ClaudeCode = "claude-code"
 )
 
@@ -35,6 +36,6 @@ type Harness struct {
 	// Limit is why Only or Never is set, for the task's comment.
 	Limit string
-	// OpenSource is whether its licence is an open source one. Only an open source harness may have
-	// an image Maku publishes.
+	// OpenSource is whether its licence is an open source one. Maku's image of one that is not holds
+	// its driver only: the user adds the agent and names their own image (ADR-0065).
 	OpenSource bool
 	// Ephemeral is a harness whose conversation lives in its process: a run on it is never suspended,
@@ -57,4 +58,7 @@ func All() []Harness {
 		{Name: Codex, Title: "Codex", ImageKey: "codex", Image: "maku-codex", OpenSource: true, Ephemeral: true,
 			Only: []string{"openai"}, Limit: "it needs an alias the gateway serves from the openai preset"},
+		// The vendor supports Claude models only.
+		{Name: ClaudeCode, Title: "Claude Code", ImageKey: "claudeCode", Image: "maku-byo", Ephemeral: true, Unreleased: true,
+			Only: []string{"anthropic"}, Limit: "it needs an alias the gateway serves from the anthropic preset"},
 	}
 }
```

- [ ] **Step 2: Run it, and see what it asks for**

Run: `go test -count=1 ./internal/harness/`
Expected: FAIL for `images/*/Dockerfile`, both workflows' test stages, `hack/ci-changes.sh`, `taskfile.yaml` and the Python switch.

- [ ] **Step 3: Write the dependencies and lock them**

```
# The runner of images/maku-byo: images/maku-opencode's, then what the Agent SDK needs beside its own source.
pyyaml
opentelemetry-sdk
opentelemetry-exporter-otlp-proto-http
anyio>=4.0.0
jsonschema>=4.20.0
mcp>=1.23.0,<3.0.0
sniffio>=1.0.0
```

```bash
uv pip compile --generate-hashes --python-version 3.14 --python-platform x86_64-unknown-linux-musl --no-header -o images/maku-byo/requirements.txt images/maku-byo/requirements.in
grep -c claude images/maku-byo/requirements.txt
```

Expected: `0`: the SDK is never a locked package.

- [ ] **Step 4: Write the Dockerfile and its README**

```dockerfile
# syntax=docker/dockerfile:1
# Maku's runner for an agent that you bring: it holds Claude Code's driver and never the Claude Code
# binary, which is not open source and which Maku does not distribute (ADR-0065). Built from the
# repository root:
#   docker build -f images/maku-byo/Dockerfile .
# The targets that need a binary take it from you: --build-context agent=<the directory that holds `claude`>.
# The base is images/maku-opencode's Alpine release, so its Python lock serves both.
FROM docker.io/library/alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS base

# Downloads happen in a stage of their own: nothing of them stays in the image but what is copied out.
FROM base AS fetch
# The vendor's Agent SDK (MIT), from its source archive. Never from a wheel: each wheel holds the binary.
# Move the URL and the sum together; _cli_version.py in it names the Claude Code version it was made with.
ARG SDK_URL=https://files.pythonhosted.org/packages/77/c0/6a511de6b0c0b995bebc165d785c5083e2036d0207bc2231d29ca81a96b2/claude_agent_sdk-0.2.202.tar.gz
ARG SDK_SHA256=e35b6e3eede71c9289fe3f42ba002b2e058bbde58a81abe16bc48781ff1f66ff
# cli/cli release: move GH_VERSION and both sums together with images/maku-harness/Dockerfile.
ARG GH_VERSION=2.101.0
ARG GH_SHA256_AMD64=9bca2d1c16825f109907a23307628a2f0698fbf99662b73a5cf0b020293072b8
ARG GH_SHA256_ARM64=b57e8063f18862647c9d22727c32e9da1b963f8bf9db648fe123a6975695640f
# jdx/mise musl release: move MISE_VERSION and both sums together with images/maku-harness/Dockerfile.
ARG MISE_VERSION=2026.10.3
ARG MISE_SHA256_AMD64=23c45c76567f8f1e4cfc40efff3f19e3352d3745e6c25e74891102765d1cdc3c
ARG MISE_SHA256_ARM64=0af3379b7a8060b047416576a746078daee3c9d2bf57fa8f6ba07d3cdf5f47aa
ARG TARGETARCH
COPY images/maku-harness/fetch_release.py /tmp/fetch_release.py
RUN set -eux; \
    apk add --no-cache python3 ca-certificates; \
    case "${TARGETARCH}" in \
      amd64) gsum="${GH_SHA256_AMD64}" msum="${MISE_SHA256_AMD64}" march=x64 ;; \
      arm64) gsum="${GH_SHA256_ARM64}" msum="${MISE_SHA256_ARM64}" march=arm64 ;; \
      *) exit 1 ;; \
    esac; \
    wget -q -O /tmp/sdk.tgz "${SDK_URL}"; \
    python3 /tmp/fetch_release.py cli/cli "v${GH_VERSION}" "gh_${GH_VERSION}_linux_${TARGETARCH}.tar.gz" /tmp/gh.tgz; \
    python3 /tmp/fetch_release.py jdx/mise "v${MISE_VERSION}" "mise-v${MISE_VERSION}-linux-${march}-musl.tar.gz" /tmp/mise.tgz; \
    printf '%s  %s\n' "${SDK_SHA256}" /tmp/sdk.tgz "${gsum}" /tmp/gh.tgz "${msum}" /tmp/mise.tgz | sha256sum -c -; \
    for f in sdk gh mise; do tar -xzf "/tmp/$f.tgz" -C /tmp; done; \
    mkdir -p /out/sdk; cp -r /tmp/claude_agent_sdk-*/src/claude_agent_sdk /out/sdk/; \
    cp /tmp/claude_agent_sdk-*/LICENSE /out/sdk/claude_agent_sdk/; \
    [ -z "$(find /out/sdk -size +1M)" ]; \
    install -D -m 0755 "/tmp/gh_${GH_VERSION}_linux_${TARGETARCH}/bin/gh" /out/gh-real; \
    install -D -m 0755 /tmp/mise/bin/mise /out/mise

FROM base AS harness
# The harness userland contract (images/maku-harness/tests/userland-contract.sh), as in maku-opencode. Claude
# Code runs the model's commands in bash.
RUN set -eux; \
    apk add --no-cache python3 py3-pip git rsync ripgrep ca-certificates tini \
      bash coreutils findutils grep sed diffutils make tar gzip xz curl jq gcompat libstdc++ py3-yaml; \
    addgroup -g 10001 -S agent; \
    adduser -u 10001 -S -G agent -h /home/openhands -s /bin/bash agent; \
    mkdir -p /workspace /opt/agent/bin /etc/agent/git-hooks; \
    chown 10001:10001 /workspace; \
    find / -xdev -type f -perm /6000 -exec chmod ug-s {} +
COPY --from=fetch /out/gh-real /usr/local/lib/gh-real
COPY --from=fetch /out/mise /opt/agent/bin/mise

# The venv lives where agent_run.py's shebang names it (images/maku-opencode/Dockerfile says why).
COPY images/maku-byo/requirements.txt /opt/agent/requirements.txt
RUN python3 -m venv /agent-server/.venv \
 && /agent-server/.venv/bin/pip install --no-cache-dir --require-hashes --only-binary=:all: -r /opt/agent/requirements.txt \
 && ln -s /agent-server/.venv /opt/agent/.venv
COPY --from=fetch /out/sdk /opt/agent/

# Shared runner modules and git/gh wrappers from images/maku-harness/, both proxies from maku-opencode,
# the loopback API and the role limits from maku-codex.
COPY --chmod=0755 \
    images/maku-harness/agent_run.py \
    images/maku-harness/substrate_bootstrap.py \
    images/maku-harness/harness_types.py \
    images/maku-harness/harness_driver.py \
    images/maku-harness/openhands_driver.py \
    images/maku-harness/loop_guard.py \
    images/maku-harness/event_tracing.py \
    images/maku-harness/agent_push.py \
    images/maku-harness/agent_checks.py \
    images/maku-harness/test_contract.py \
    images/maku-harness/git_credential_agent.py \
    images/maku-harness/loop_policy.py \
    images/maku-harness/pr_footer.py \
    images/maku-harness/coordination_integration.py \
    images/maku-harness/browser_tools.py \
    images/maku-harness/skills_boot.py \
    images/maku-opencode/mcp_proxy.py \
    images/maku-opencode/llm_proxy.py \
    images/maku-codex/codex_api.py \
    images/maku-codex/codex_events.py \
    images/maku-codex/codex_roles.py \
    images/maku-codex/codex_rpc.py \
    images/maku-byo/claude_config.py \
    images/maku-byo/claude_events.py \
    images/maku-byo/claude_driver.py \
    /opt/agent/
COPY --chmod=0755 images/maku-harness/gh /usr/local/bin/gh
COPY --chmod=0755 images/maku-harness/git /usr/local/bin/git
COPY --chmod=0755 images/maku-harness/commit-msg /etc/agent/git-hooks/commit-msg
COPY --chmod=0755 images/maku-harness/pre-commit /etc/agent/git-hooks/pre-commit
COPY images/maku-harness/gitconfig /etc/gitconfig
RUN ln -s /opt/agent/agent_run.py /usr/local/bin/agent-run \
 && ln -s /opt/agent/agent_push.py /usr/local/bin/agent-push \
 && ln -s /opt/agent/agent_checks.py /usr/local/bin/agent-checks \
 && ln -s /opt/agent/test_contract.py /usr/local/bin/test-contract \
 && ln -s /opt/agent/git_credential_agent.py /usr/local/bin/git-credential-agent

ENV AGENT_HARNESS=claude-code
ENV GIT_TERMINAL_PROMPT=0
USER 10001
ENTRYPOINT ["tini", "--", "/bin/sh", "-c", "if [ \"${SUBSTRATE_MODE:-}\" = \"1\" ]; then exec /agent-server/.venv/bin/python /opt/agent/substrate_bootstrap.py \"$@\"; else exec /usr/local/bin/agent-run \"$@\"; fi", "--"]

FROM harness AS test
COPY --chown=10001:10001 images/maku-byo/tests/test_claude_units.py images/maku-harness/tests/userland-contract.sh /opt/agent/tests/
RUN sh /opt/agent/tests/userland-contract.sh
RUN rg --version \
 && /usr/local/lib/gh-real --version \
 && /opt/agent/bin/mise --version \
 && [ "$(command -v git)" = /usr/local/bin/git ] && [ -x /usr/bin/git ] \
 && [ ! -e /opt/claude ] && [ -z "$(find / -xdev -name 'claude' -type f)" ] \
 && cd /opt/agent && .venv/bin/python -c 'import claude_driver' \
 && .venv/bin/python -m unittest discover -s tests -v

# The two targets below hold your binary. Never push them to a registry others can read.
FROM harness AS contract
COPY --from=agent --chmod=0755 claude /opt/claude/claude
COPY --chown=10001:10001 images/maku-codex/tests/stubs.py images/maku-byo/tests /opt/agent/tests/
RUN cd /opt/agent && .venv/bin/python -m unittest discover -s tests -v

FROM harness AS probe
COPY --from=agent --chmod=0755 claude /opt/claude/claude
COPY --chmod=0755 images/maku-byo/probe.py /opt/agent/
ENTRYPOINT ["tini", "--", "/opt/agent/.venv/bin/python", "/opt/agent/probe.py"]

FROM harness
```

```markdown
# maku-byo

Maku's runner for an agent you bring. It holds the driver of Claude Code and the vendor's Agent SDK
(MIT, from its source archive), and never the Claude Code binary: Maku does not distribute it
([ADR-0065](https://maku.build/docs/decisions/0065-harnesses-that-are-not-open-source/)).

Users: [Bring your own Claude Code](https://maku.build/docs/use/repositories/claude-code-harness/).

| Target | Holds the binary | Use |
|---|---|---|
| (default) | no | the published image, the base of yours |
| `test` | no | unit tests and the userland contract, in CI |
| `contract` | yours | `task harness:claude:contract CLAUDE_DIR=…` |
| `probe` | yours | `task chart:claude:k3d CLAUDE_DIR=…`, the gateway proof |

The two targets with your binary never run in CI and are never pushed.

## Upgrade the SDK

Move `SDK_URL` and `SDK_SHA256` in the `Dockerfile` together, always to the `.tar.gz`: each wheel holds
the binary. Then run the `contract` target with the version `_cli_version.py` names, and write that
version on the docs page.
```

- [ ] **Step 5: Select the driver, and add the image to CI**

```diff
--- a/.github/workflows/ci.yaml
+++ b/.github/workflows/ci.yaml
@@ -219,4 +219,11 @@ jobs:
           target: test
           push: false
+      - if: steps.c.outputs.harness == 'true'
+        uses: docker/build-push-action@10e90e3645eae34f1e60eeb005ba3a3d33f178e8 # v6.19.2
+        with:
+          context: .
+          file: images/maku-byo/Dockerfile
+          target: test
+          push: false
 
   # v3 feature 3, offline proof 4: the harness image under gVisor, behind a proxy allowing exactly a
--- a/.github/workflows/release.yaml
+++ b/.github/workflows/release.yaml
@@ -74,4 +74,10 @@ jobs:
           target: test
           push: false
+      - uses: docker/build-push-action@10e90e3645eae34f1e60eeb005ba3a3d33f178e8 # v6.19.2
+        with:
+          context: .
+          file: images/maku-byo/Dockerfile
+          target: test
+          push: false
 
   # The MCP conformance suite, before anything is pushed (task mcp:conformance).
--- a/hack/ci-changes.sh
+++ b/hack/ci-changes.sh
@@ -43,5 +43,5 @@ while IFS= read -r f; do
   [[ -n $f ]] || continue
   case "$f" in
-    images/maku-harness/* | images/maku-opencode/* | images/maku-codex/* | .github/workflows/ci.yaml | hack/ci-changes.sh) harness=true ;;
+    images/maku-harness/* | images/maku-opencode/* | images/maku-codex/* | images/maku-byo/* | .github/workflows/ci.yaml | hack/ci-changes.sh) harness=true ;;
   esac
   case "$f" in
--- a/hack/ci-changes_test.sh
+++ b/hack/ci-changes_test.sh
@@ -34,4 +34,5 @@ want images/maku-harness/x.py -- deployable=true harness=true
 want images/maku-opencode/x.py -- deployable=true harness=true
 want images/maku-codex/x.py -- deployable=true harness=true
+want images/maku-byo/x.py -- deployable=true harness=true
 # The maku-browser image and the gate it carries (ci.yaml's browser-contract).
 want images/maku-browser/Dockerfile -- deployable=true browser=true harness=false
--- a/images/maku-harness/agent_run.py
+++ b/images/maku-harness/agent_run.py
@@ -485,4 +485,10 @@ def driver_for(env: dict, *, trace_env: dict | None = None) -> HarnessDriver:
             raise ValueError('AGENT_HARNESS "codex" is not available in this image') from exc
         return codex_driver.CodexDriver(env, trace_env=trace_env, runner=sys.modules[__name__])
+    if kind == "claude-code":
+        try:
+            import claude_driver
+        except ImportError as exc:
+            raise ValueError('AGENT_HARNESS "claude-code" is not available in this image') from exc
+        return claude_driver.ClaudeDriver(env, trace_env=trace_env, runner=sys.modules[__name__])
     raise ValueError('unsupported AGENT_HARNESS "%s"' % kind)
 
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -372,4 +372,15 @@ tasks:
       - docker build --target test -f images/maku-codex/Dockerfile .
 
+  harness:byo:test:
+    desc: The bring-your-own-agent image's test stage, which holds no agent (needs docker; kept out of check)
+    cmds:
+      - docker build --target test -f images/maku-byo/Dockerfile .
+
+  harness:claude:contract:
+    desc: Claude Code's contract suite on your own binary. CLAUDE_DIR is the directory that holds `claude` for Linux musl; nothing downloads it (needs docker; never in CI)
+    requires: {vars: [CLAUDE_DIR]}
+    cmds:
+      - docker build --target contract --build-context agent={{.CLAUDE_DIR}} -f images/maku-byo/Dockerfile .
+
   harness:checks:
     desc: "v3 feature 3, offline proof 4: the harness under runsc runs both repositories' checks behind an allowlist proxy (docker with runsc; TOKEN_FILE=<a GitHub token file>)"
```

- [ ] **Step 6: Run the checks**

```bash
go test -race -count=1 ./internal/harness/ ./internal/runctl/ ./internal/bridge/
bash hack/ci-changes_test.sh
task harness:byo:test
docker build --platform linux/arm64 -f images/maku-byo/Dockerfile .
```

Expected: all pass. The `test` target itself fails if a file called `claude` is anywhere in the image. The second build proves that the lock has arm64 wheels.

- [ ] **Step 7: See the rule bite**

Run: `echo 'RUN pip install claude-agent-sdk' >> images/maku-byo/Dockerfile && go test -count=1 ./internal/harness/ -run Closed; git checkout images/maku-byo/Dockerfile`
Expected: FAIL, `fetches an agent Maku may not distribute: pip install claude-agent-sdk`.

- [ ] **Step 8 (OWNER): the contract suite in the image**

Run: `task harness:claude:contract CLAUDE_DIR=<the directory that holds claude for Linux musl>`
Expected: 27 tests, `OK`. This is the first run on Alpine: the suite has only run on a glibc host so far.

- [ ] **Step 9: Commit, `task check`, open PR (a)**

```bash
git add images internal/harness .github hack taskfile.yaml
git commit -m "feat(harness): build a runner for an agent you bring"
```

---

# PR (b): the proof, and the stop gate

## Task 5: three checks through the real gateway

**Files:**
- Create: `hack/e2e-stub/messages.go`, `hack/e2e-stub/messages_test.go`, `images/maku-byo/probe.py`
- Rename: `charts/agent-factory/tests/codex-values.yaml` to `harness-proof-values.yaml`, `codex-egress.yaml` to `harness-proof-egress.yaml`
- Modify: `hack/e2e-stub/server.go`, `charts/agent-factory/tests/intake.sh`, `taskfile.yaml`

**Interfaces:**
- Consumes: `endlessMarker`, `cachedTokens` of `hack/e2e-stub/responses.go`; `settles_like_the_gateway` of `intake.sh`; Task 4's `probe` target.
- Produces: `POST /v1/messages` on the stub, which answers 400 without the two Anthropic headers; `task chart:claude:k3d CLAUDE_DIR=<dir>`.

- [ ] **Step 1: Write the stub's failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// The events Claude Code reads, what each conversation gets, and the refusal that proves the gateway
// sends the two Anthropic headers on.
func TestMessages(t *testing.T) {
	const first, output = `{"role":"user","content":"hi"}`, `{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_msg_1","content":"ok"}]}`
	both := map[string]string{"Anthropic-Version": "2023-06-01", "Anthropic-Beta": "claude-code-20250219"}
	for name, c := range map[string]struct {
		messages string
		headers  map[string]string
		status   int
		holds    string
	}{
		"a first request":    {"[" + first + "]", both, http.StatusOK, `{\"command\":\"true\"}`},
		"after its command":  {"[" + first + "," + output + "]", both, http.StatusOK, "e2e-stub: done"},
		"the endless marker": {`[{"role":"user","content":"` + endlessMarker + `"},` + output + "]", both, http.StatusOK, `{\"command\":\"sleep 1\"}`},
		"no beta header":     {"[" + first + "]", map[string]string{"Anthropic-Version": "2023-06-01"}, http.StatusBadRequest, "did not arrive"},
		"no version header":  {"[" + first + "]", map[string]string{"Anthropic-Beta": "x"}, http.StatusBadRequest, "did not arrive"},
	} {
		t.Run(name, func(t *testing.T) {
			_, ts := newStubServer(t)
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/v1/messages?beta=true",
				strings.NewReader(`{"model":"m","stream":true,"messages":`+c.messages+`}`))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != c.status || !strings.Contains(string(raw), c.holds) {
				t.Fatalf("status %d, want %d with %q: %s", resp.StatusCode, c.status, c.holds, raw)
			}
			if c.status == http.StatusOK && !strings.HasSuffix(string(raw), "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n") {
				t.Fatalf("the stream does not end with message_stop: %s", raw)
			}
		})
	}
}
```

- [ ] **Step 2: Run it, and see it fail**

Run: `go test -race -count=1 ./hack/e2e-stub/ -run Messages`
Expected: FAIL with status 404.

- [ ] **Step 3: Write the handler and register it**

```go
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

type messagesRequest struct {
	Messages json.RawMessage `json:"messages"`
}

// messages is Anthropic's Messages API as Claude Code reads it, streamed. Like responses, it asks for
// one command, then says it is done; for ever under endlessMarker. It refuses a call without the two
// Anthropic headers, which the gateway must send on.
func (s *Stub) messages(w http.ResponseWriter, r *http.Request) {
	raw, ok := readBody(w, r)
	if !ok {
		return
	}
	var request messagesRequest
	if err := json.Unmarshal(raw, &request); err != nil || len(request.Messages) == 0 {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if r.Header.Get("Anthropic-Version") == "" || r.Header.Get("Anthropic-Beta") == "" {
		http.Error(w, "anthropic-version and anthropic-beta did not arrive", http.StatusBadRequest)
		return
	}
	n := s.modelCalls.Add(1)
	s.record(otherRole, r, raw)
	id := fmt.Sprintf("msg_%d", n)
	command := ""
	switch {
	case strings.Contains(string(request.Messages), endlessMarker):
		command = "sleep 1"
	case !strings.Contains(string(request.Messages), `"tool_result"`):
		command = "true"
	}
	start, stop := map[string]any{"type": "text", "text": ""}, "end_turn"
	delta := map[string]any{"type": "text_delta", "text": "e2e-stub: done"}
	if command != "" {
		start, stop = map[string]any{"type": "tool_use", "id": "toolu_" + id, "name": "Bash", "input": map[string]any{}}, "tool_use"
		delta = map[string]any{"type": "input_json_delta", "partial_json": `{"command":"` + command + `"}`}
	}
	// Anthropic's input_tokens leaves the cached ones out.
	usage := map[string]any{"input_tokens": stubPromptTokens - cachedTokens, "cache_read_input_tokens": cachedTokens,
		"cache_creation_input_tokens": 0, "output_tokens": stubCompletionTokens}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range []map[string]any{
		{"type": "message_start", "message": map[string]any{"id": id, "type": "message", "role": "assistant", "model": "e2e-stub",
			"content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": usage}},
		{"type": "content_block_start", "index": 0, "content_block": start},
		{"type": "content_block_delta", "index": 0, "delta": delta},
		{"type": "content_block_stop", "index": 0},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": usage},
		{"type": "message_stop"},
	} {
		data, err := json.Marshal(event)
		if err != nil {
			panic("e2e-stub: marshal fixed stream: " + err.Error())
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event["type"], data)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}
}
```

```diff
--- a/hack/e2e-stub/server.go
+++ b/hack/e2e-stub/server.go
@@ -95,4 +95,5 @@ func New() *Stub {
 	mux.HandleFunc("POST /v1/chat/completions", s.completion)
 	mux.HandleFunc("POST /v1/responses", s.responses)
+	mux.HandleFunc("POST /v1/messages", s.messages)
 	mux.HandleFunc("POST /mcp", s.mcp.serve)
 	mux.HandleFunc("GET /__mcp", s.mcp.received)
```

Run: `go test -race -count=1 ./hack/e2e-stub/`
Expected: `ok`.

- [ ] **Step 4: Write the probe**

```python
#!/usr/bin/env python3
"""Stands in for the harness in the gateway proof (intake.sh HARNESS=claude-code): one session, every call accepted.

It is the real driver in the run pod's own environment, without agent-run around it. Test only: the
image's `probe` target, built on the tester's machine with their own binary.
"""
import http.server
import os
import sys
import threading
import time

from claude_driver import ClaudeDriver
from harness_types import ConversationRequest


class Health(http.server.BaseHTTPRequestHandler):
    def do_GET(self) -> None:  # noqa: N802
        self.send_response(200 if self.path in ("/ready", "/health") else 404)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *args) -> None:
        pass


def main(env=os.environ) -> int:
    health = http.server.ThreadingHTTPServer(("127.0.0.1", 8000), Health)
    threading.Thread(target=health.serve_forever, daemon=True).start()
    alone = {k: v for k, v in env.items() if k not in ("BRIDGE_URL", "MCP_URL", "CLUSTER_MCP_URL")}
    driver = ClaudeDriver(alone, port=0)
    driver.start()
    driver.wait_ready()
    with open(env["TASK_FILE"], encoding="utf-8") as f:
        driver.create_conversation(ConversationRequest(env=alone, task=f.read(), rules=""))
    while driver.status("") == "running":
        time.sleep(0.2)
    status = driver.status("")
    driver.stop(5)
    print("claude-probe: turn %s" % {"finished": "completed"}.get(status, status), flush=True)
    return 0 if status == "finished" else 1


if __name__ == "__main__":
    sys.exit(main())
```

- [ ] **Step 5: Teach the leg a second harness**

```bash
git mv charts/agent-factory/tests/codex-values.yaml charts/agent-factory/tests/harness-proof-values.yaml
git mv charts/agent-factory/tests/codex-egress.yaml charts/agent-factory/tests/harness-proof-egress.yaml
sed -i 's/HARNESS=codex\./HARNESS=codex or claude-code./; s/name: codex-proof-egress/name: harness-proof-egress/' charts/agent-factory/tests/harness-proof-egress.yaml
```

`harness-proof-values.yaml` becomes:

```yaml
# Test only: intake.sh HARNESS=codex or claude-code, layered after usd-values.yaml. intake.sh puts one
# provider of the harness's preset behind the runs' aliases. A preset owns its endpoint, so it points the
# rendered backends at the stub after the install.
maku-factory:
  config:
    # A stub call costs 800 x 1000/1e6 + 200 x 100/1e6 + 100 x 2000/1e6 = 1.02 USD: a session's two
    # calls fit under the run cap, and a session that never finishes passes it on its fifth.
    tiers:
      light: {runUSD: 5, taskUSD: 50}
      standard: {runUSD: 5, taskUSD: 50}
      frontier: {runUSD: 5, taskUSD: 50}
    meter:
      prices:
        stub-priced: {input: 1000, cacheRead: 100, output: 2000}

maku-gateway:
  aliases:
    public:
      agent-default: {model: stub-priced}
      tier-light: {model: stub-priced}
```

```diff
--- a/charts/agent-factory/tests/intake.sh
+++ b/charts/agent-factory/tests/intake.sh
@@ -20,4 +20,8 @@
 # settlement for a session of the pinned Codex binary on /v1/responses, a session that never finishes
 # stopped by the run's dollar cap, and both with the runs' egress limited to the gateway and the broker.
+#
+# USD=1 HARNESS=claude-code CLAUDE_DIR=<dir holding a Linux musl `claude`> (task chart:claude:k3d) is the
+# same proof on /v1/messages. The binary is the tester's own: Maku neither ships nor fetches it, so this
+# leg never runs in CI.
 set -euo pipefail
 cd "$(dirname "${BASH_SOURCE[0]}")/../../.."
@@ -31,7 +35,12 @@ NAME=maku-intake-k3d
 case $HARNESS in
   openhands) ;;
-  codex) [[ -n $USD ]] || { echo 'FAIL: HARNESS=codex is a USD proof: set USD=1' >&2; exit 2; }; NAME=maku-codex-k3d ;;
-  *) echo "FAIL: HARNESS=$HARNESS is not openhands or codex" >&2; exit 2 ;;
+  codex) NAME=maku-codex-k3d TITLE=Codex PRESET=openai ROUTE=/v1/responses PROBE='codex-probe: turn completed' SETTINGS=images/maku-codex/codex_config.py
+    probe=(-f images/maku-codex/Dockerfile) ;;
+  claude-code) NAME=maku-claude-k3d TITLE='Claude Code' PRESET=anthropic ROUTE=/v1/messages PROBE='claude-probe: turn completed' SETTINGS=images/maku-byo/claude_config.py
+    [[ -x ${CLAUDE_DIR:-}/claude ]] || { echo 'FAIL: set CLAUDE_DIR to the directory that holds your Linux musl claude binary' >&2; exit 2; }
+    probe=(-f images/maku-byo/Dockerfile --build-context "agent=$CLAUDE_DIR") ;;
+  *) echo "FAIL: HARNESS=$HARNESS is not openhands, codex or claude-code" >&2; exit 2 ;;
 esac
+[[ $HARNESS == openhands || -n $USD ]] || { echo "FAIL: HARNESS=$HARNESS is a USD proof: set USD=1" >&2; exit 2; }
 NS=maku
 # TAG: the local images' tag; parallel runs on one Docker host set their own.
@@ -316,7 +325,7 @@ ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
 USER 10001
 EOF
-if [[ $HARNESS == codex ]]; then
-  # No claim may name codex before its release, so the probe takes the OpenHands image's place.
-  docker build -q -f images/maku-codex/Dockerfile --target probe -t "ghcr.io/smana/maku-harness:$TAG" . >/dev/null
+if [[ $HARNESS != openhands ]]; then
+  # No claim may name a harness before its release, so the probe takes the OpenHands image's place.
+  docker build -q "${probe[@]}" --target probe -t "ghcr.io/smana/maku-harness:$TAG" . >/dev/null
 else
   docker build -q -f "$work/harness.Dockerfile" -t "ghcr.io/smana/maku-harness:$TAG" "$work" >/dev/null
@@ -339,5 +348,10 @@ values=(-f charts/agent-factory/values-demo.yaml
 values+=(-f "$VALUES" --set "maku-gateway.identity.issuer=$(kubectl get --raw /.well-known/openid-configuration | jq -r .issuer)")
 [[ -z $USD ]] || values+=(-f charts/agent-factory/tests/usd-values.yaml)
-[[ $HARNESS != codex ]] || values+=(-f charts/agent-factory/tests/codex-values.yaml)
+if [[ $HARNESS != openhands ]]; then
+  # One provider of the harness's own preset behind both aliases the runs use.
+  values+=(-f charts/agent-factory/tests/harness-proof-values.yaml
+    --set "maku-gateway.providers.$PRESET.preset=$PRESET" --set "maku-gateway.providers.$PRESET.existingSecret=e2e-provider-key"
+    --set "maku-gateway.aliases.public.agent-default.provider=$PRESET" --set "maku-gateway.aliases.public.tier-light.provider=$PRESET")
+fi
 # The system roots, not the throwaway CA this script trusts elsewhere (SSL_CERT_FILE).
 (unset SSL_CERT_FILE; curl -fsSL "https://github.com/kubernetes-sigs/gateway-api/releases/download/$GATEWAY_API/standard-install.yaml") |
@@ -351,8 +365,8 @@ helm install intake-crds charts/agent-factory-crds -n "$NS" --create-namespace -
 kubectl wait --for=condition=Established crd -l app.kubernetes.io/part-of=agent-factory --timeout=120s
 helm install intake charts/agent-factory -n "$NS" --create-namespace "${values[@]}" --timeout 5m
-if [[ $HARNESS == codex ]]; then
+if [[ $HARNESS != openhands ]]; then
   # An overridden host drops the preset's TLS (agentgateway 1.8.1, proxy/httpproxy.rs), so plain http.
   for alias in agent-default tier-light; do
-    kubectl -n "$NS" patch agentgatewaybackend "openai-$alias" --type=json -p '[
+    kubectl -n "$NS" patch agentgatewaybackend "$PRESET-$alias" --type=json -p '[
       {"op":"add","path":"/spec/ai/provider/host","value":"e2e-stub.e2e.svc.cluster.local"},
       {"op":"add","path":"/spec/ai/provider/port","value":8080}]' >/dev/null
@@ -600,8 +614,8 @@ EOF
 )
 
-if [[ $HARNESS == codex ]]; then
-  # The Codex proof (Codex harness design H1). The run is the factory's own scoper; its image is the
-  # probe, which drives the pinned Codex through one turn and hands nothing off.
-  kubectl apply -f charts/agent-factory/tests/codex-egress.yaml
+if [[ $HARNESS != openhands ]]; then
+  # The harness proof (Codex harness design H1). The run is the factory's own scoper; its image is the
+  # probe, which drives the real binary through one turn and hands nothing off.
+  kubectl apply -f charts/agent-factory/tests/harness-proof-egress.yaml
   kubectl -n metrics rollout status deploy/vmsingle --timeout=120s >/dev/null
   run_of_issue() { # run_of_issue ISSUE: the first run of the issue's task, once it exists
@@ -618,13 +632,13 @@ if [[ $HARNESS == codex ]]; then
   run_field() { kubectl -n agents get agentruns.maku.ogenki.io "$1" -o json | jq -r "$2 // empty"; }
 
-  step "H1: a Codex session through the gateway, its egress limited to the gateway, completes"
-  issue=$(new_issue 'docs: the Codex session' "$issue_body")
+  step "H1: a $TITLE session through the gateway, its egress limited to the gateway, completes"
+  issue=$(new_issue "docs: the $TITLE session" "$issue_body")
   run=$(run_of_issue "$issue")
   kubectl -n agents wait --for=condition=Ready "pod/$run" --timeout=180s >/dev/null || true # it may already be over
-  kubectl -n agents logs -f "$run" -c harness --pod-running-timeout=180s >"$work/codex.log" 2>&1 || true
-  grep -qx 'codex-probe: turn completed' "$work/codex.log" || { cat "$work/codex.log" >&2; die 'the Codex session did not complete'; }
-  got=$(curl_stub "$stub_url/__received" | jq -c '[.[] | select(.path == "/v1/responses")] | last')
-  jq -e --arg auth "$key_digest" '.model == "stub-responses" and .authorization == $auth' <<<"$got" >/dev/null ||
-    die "the provider did not receive Codex's call through the gateway: $got"
+  kubectl -n agents logs -f "$run" -c harness --pod-running-timeout=180s >"$work/probe.log" 2>&1 || true
+  grep -qx "$PROBE" "$work/probe.log" || { cat "$work/probe.log" >&2; die "the $TITLE session did not complete"; }
+  got=$(curl_stub "$stub_url/__received" | jq -c --arg route "$ROUTE" '[.[] | select(.path == $route)] | last')
+  jq -e --arg auth "$key_digest" '.model == "stub-priced" and .authorization == $auth' <<<"$got" >/dev/null ||
+    die "the provider did not receive the $TITLE call through the gateway: $got"
 
   step "H1: the session settles in the factory's ledger at the gateway's cost for it"
@@ -632,5 +646,5 @@ if [[ $HARNESS == codex ]]; then
 
   step "H1: a session that never finishes ends at the run's dollar cap"
-  issue=$(new_issue 'docs: the endless Codex session' "$issue_body
+  issue=$(new_issue "docs: the endless $TITLE session" "$issue_body
 
 e2e-stub: never finish")
@@ -664,5 +678,5 @@ e2e-stub: never finish")
   [[ -s $work/names ]] || die "CoreDNS logged no name from the run's pod $ip: this step read nothing"
   grep -v '\.cluster\.local\.$' "$work/names" >"$work/refused" || true
-  [[ ! -s $work/refused ]] || { cat "$work/refused" >&2; die 'Codex asked for these hosts: turn each off in codex_config.py, or list it in the docs and here'; }
+  [[ ! -s $work/refused ]] || { cat "$work/refused" >&2; die "$TITLE asked for these hosts: turn each off in $SETTINGS, or list it in the docs and here"; }
   echo "ok: no host outside the cluster"
   exit 0
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -279,4 +279,10 @@ tasks:
       - USD=1 HARNESS=codex bash charts/agent-factory/tests/intake.sh
 
+  chart:claude:k3d:
+    desc: "The Codex proof's three checks for Claude Code on your own binary: CLAUDE_DIR is the directory that holds `claude` for Linux musl (docker, k3d; never in CI)"
+    requires: {vars: [CLAUDE_DIR]}
+    cmds:
+      - USD=1 HARNESS=claude-code CLAUDE_DIR={{.CLAUDE_DIR}} bash charts/agent-factory/tests/intake.sh
+
   chart:identity:k3d:
     desc: Prove the broker in preset generic against the in-cluster stub issuer on throwaway k3d (docker, k3d; not part of check)
```

Run: `shellcheck -x charts/agent-factory/tests/intake.sh`
Expected: no output.

- [ ] **Step 6: Codex still passes**

Run: `task chart:codex:k3d`
Expected: its five lines, as in the Codex plan's Task 7.

- [ ] **Step 7 (OWNER): run the proof with your binary**

Run: `task chart:claude:k3d CLAUDE_DIR=<the directory that holds claude for Linux musl>`
Expected:

```text
claude-probe: turn completed           (read from the run's log)
ok: run-… settled … USD; the gateway's cost counter reads … USD
ok: no unpriced catalog lookup for run-…, and no unpriced model in the meter
ok: run-… ended at its dollar cap (…)
ok: no host outside the cluster
```

The first line also proves that the gateway sends the two headers on: the stub refuses a call without them.

- [ ] **Step 8: Commit, open PR (b), and paste Step 7's output in it**

```bash
git add hack/e2e-stub images/maku-byo charts/agent-factory/tests taskfile.yaml
git commit -m "test(harness): prove Claude Code's cost, cap and hosts on k3d"
```

### Stop gate

PR (c) starts only when Step 7 passes. If the headers do not arrive, look for a request-header setting in agentgateway's typed `Messages` route, and report it upstream if there is none. If the cost, the cap or the hosts fail, stop: `Unreleased` stays, `maku-byo` is not published, and the Compare page says "not yet" with the check that failed.

---

# PR (c): the name, the docs, the evaluation

## Task 6: release the name

**Files:**
- Modify: `internal/harness/harness.go`, `internal/harness/harness_test.go`, `internal/bridge/harness.go`, `internal/bridge/manager.go`, `internal/runctl/config.go`, `internal/factory/config/harness_test.go`, `charts/maku/values.yaml`, `charts/maku/templates/run-controller-config.yaml`, `charts/maku/templates/run-pod-policy.yaml`, `charts/agent-factory/templates/_helpers.tpl`
- Modify, mechanical: the CRD markers, five comments, a dashboard and four image lists (Step 4)
- Generated: `config/crd/`, `charts/agent-factory-crds/files/`
- Test: `charts/maku/tests/render.sh`, `charts/agent-factory/tests/render.sh`

**Interfaces:**
- Produces: `bridge.HarnessClaudeCode`; `runctl.Images.ClaudeCode` (`images.claudeCode`); chart value `runController.images.claudeCode`, empty by default, repository included.

- [ ] **Step 1: Write the failing tests, and release the name**

```diff
--- a/charts/agent-factory/tests/render.sh
+++ b/charts/agent-factory/tests/render.sh
@@ -573,4 +573,7 @@ done
 bad 'maku-factory.config.runs.harnesses names codex, whose image is not configured' "${cdx[@]}" --set maku.runController.images.codex.tag=
 bad 'maku-factory.config.runs.aliasPresets.public {} must be the presets behind maku-gateway.aliases.public' "${cdx[@]}"
+bad 'maku-factory.config.runs.aliasPresets.public {} must be the presets behind maku-gateway.aliases.public' "${cdx[@]}" \
+  --set maku.runController.images.claudeCode.repository=registry.example/cc --set maku.runController.images.claudeCode.tag=$digest \
+  --set-json 'maku-factory.config.runs.harnesses=["openhands","claude-code"]'
 bad 'maku-factory.config.runs.aliasPresets.public {"agent-default":"openai","tier-light":"openai"} must be the presets' "${cdx[@]}" \
   --set-json 'maku-factory.config.runs.aliasPresets={"public":{"agent-default":"openai","tier-light":"openai"}}'
--- a/charts/maku/tests/render.sh
+++ b/charts/maku/tests/render.sh
@@ -1024,4 +1024,11 @@ for h in opencode codex; do
   bad 'image.tag is <version>@sha256:<digest>, never a bare tag' --set runController.images.$h.tag=v1
 done
+# The user's own Claude Code image: absent by default, and never from a repository of Maku's.
+out="$q"
+ynone 'select(.kind=="ConfigMap" and .metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .images | select(has("claudeCode"))' 'default: images.claudeCode is absent'
+bad 'runController.images.claudeCode.repository is the registry you pushed your own image to' --set runController.images.claudeCode.tag=$digest
+out="$(helm template ap . -n maku -f values-quickstart.yaml "${imgs[@]}" --set runController.images.claudeCode.repository=registry.example/agents/cc --set runController.images.claudeCode.tag=$digest)"
+ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .images.claudeCode == "registry.example/agents/cc:'"$digest"'"' 'the user image reaches run-controller config'
+ykind ValidatingAdmissionPolicy 'select(.metadata.name == "maku-maku-run-pods") | (.spec.variables[] | select(.name == "images") | .expression | contains("'"'"'registry.example/agents/cc'"'"'"))' 'its repository joins the run-pod policy'
 # The browser sidecar image is opt-in (v5 Q16): absent by default; with its tag, it reaches the
 # controller's config with its resources, joins the run-pod policy's images, and the vision aliases
--- a/internal/factory/config/harness_test.go
+++ b/internal/factory/config/harness_test.go
@@ -78,5 +78,5 @@ func TestRunsHarnessesValidation(t *testing.T) {
 		"a default the list leaves out":    {withDefault("opencode") + "\nruns: {harnesses: [openhands, codex]}\n", "defaults.harness opencode needs its image"},
 		"the fallback left out":            {good + "\nruns: {harnesses: [codex]}\n", "runs.harnesses must hold openhands"},
-		"an unknown harness":               {good + "\nruns: {harnesses: [openhands, vim]}\n", `runs.harnesses: "vim" is not openhands, opencode or codex`},
+		"an unknown harness":               {good + "\nruns: {harnesses: [openhands, vim]}\n", `runs.harnesses: "vim" is not openhands, opencode, codex or claude-code`},
 		"presets":                          {good + "\nruns: {aliasPresets: {public: {tier-standard: openai}, internal: {tier-standard: anthropic}}}\n", ""},
 		"a preset of an unknown alias":     {good + "\nruns: {aliasPresets: {public: {gpt: openai}}}\n", `runs.aliasPresets.public: "gpt" is not a gateway alias`},
@@ -103,4 +103,5 @@ func TestHarnessCannot(t *testing.T) {
 		{HarnessCodex, "public", "tier-light", true}, {HarnessCodex, "public", "kimi-frontier", true},
 		{HarnessOpenHands, "public", "gemini-standard", false}, {"", "public", "gemini-standard", false},
+		{"claude-code", "internal", "tier-standard", false}, {"claude-code", "public", "tier-standard", true},
 	} {
 		if got := c.HarnessCannot(k.harness, k.class, k.model); got != k.want {
--- a/internal/harness/harness.go
+++ b/internal/harness/harness.go
@@ -59,5 +59,5 @@ func All() []Harness {
 			Only: []string{"openai"}, Limit: "it needs an alias the gateway serves from the openai preset"},
 		// The vendor supports Claude models only.
-		{Name: ClaudeCode, Title: "Claude Code", ImageKey: "claudeCode", Image: "maku-byo", Ephemeral: true, Unreleased: true,
+		{Name: ClaudeCode, Title: "Claude Code", ImageKey: "claudeCode", Image: "maku-byo", Ephemeral: true,
 			Only: []string{"anthropic"}, Limit: "it needs an alias the gateway serves from the anthropic preset"},
 	}
@@ -94,5 +94,5 @@ func Valid(name string) bool {
 }
 
-// OneOf spells the names for an error message: "openhands or opencode".
+// OneOf spells the names for an error message: "openhands, opencode, codex or claude-code".
 func OneOf() string {
 	names := Names()
--- a/internal/harness/harness_test.go
+++ b/internal/harness/harness_test.go
@@ -10,5 +10,5 @@ import (
 
 func TestValid(t *testing.T) {
-	for name, want := range map[string]bool{"openhands": true, "opencode": true, "codex": true, "": false, "OpenHands": false} {
+	for name, want := range map[string]bool{"openhands": true, "opencode": true, "codex": true, "claude-code": true, "": false, "OpenHands": false} {
 		if got := harness.Valid(name); got != want {
 			t.Errorf("Valid(%q) = %v", name, got)
@@ -18,5 +18,5 @@ func TestValid(t *testing.T) {
 
 func TestOneOf(t *testing.T) {
-	if got := harness.OneOf(); got != "openhands, opencode or codex" {
+	if got := harness.OneOf(); got != "openhands, opencode, codex or claude-code" {
 		t.Errorf("OneOf() = %q", got)
 	}
```

- [ ] **Step 2: Run them, and see the list of copies**

Run: `go test -count=1 ./internal/harness/ ./internal/runctl/ ./internal/bridge/; task chart:check`
Expected: FAIL for six CRD files, four image lists, three chart files, the umbrella's `$keys`, the dashboard, `TestImagesForEveryHarness/claude-code`, the bridge's name test and three `FAIL` lines of the maku chart, where `task chart:check` stops. The umbrella's own new case fails after those pass: a list with `claude-code` alone skips the `aliasPresets` check.

- [ ] **Step 3: The parts that carry logic**

```diff
--- a/charts/agent-factory/templates/_helpers.tpl
+++ b/charts/agent-factory/templates/_helpers.tpl
@@ -393,5 +393,5 @@ a harness named without its image, or an alias whose preset the factory has wron
 render, and not at the first run. $keys is internal/harness's list, which copies_test.go holds it to. */}}
 {{- define "afumbrella.harnesses" -}}
-{{- $keys := dict "openhands" "harness" "opencode" "opencode" "codex" "codex" -}}
+{{- $keys := dict "openhands" "harness" "opencode" "opencode" "codex" "codex" "claude-code" "claudeCode" -}}
 {{- $cfg := dig "config" dict (index .Values "maku-factory") -}}
 {{- $images := dig "runController" "images" dict .Values.maku -}}
@@ -408,5 +408,5 @@ render, and not at the first run. $keys is internal/harness's list, which copies
 {{- $gw := index .Values "maku-gateway" -}}
 {{- $presets := dig "runs" "aliasPresets" dict $cfg -}}
-{{- if and $gw.enabled (or $presets (has "codex" $listed)) -}}
+{{- if and $gw.enabled (or $presets (has "codex" $listed) (has "claude-code" $listed)) -}}
 {{- range $class := list "public" "internal" -}}
 {{- $want := dict -}}
--- a/charts/maku/templates/run-controller-config.yaml
+++ b/charts/maku/templates/run-controller-config.yaml
@@ -132,4 +132,8 @@ data:
       codex: {{ include "ap.image" (dict "root" . "image" $c.images.codex) | quote }}
       {{- end }}
+      {{- if and $c.images.claudeCode $c.images.claudeCode.tag }}
+      {{- $_ := required "runController.images.claudeCode.repository is the registry you pushed your own image to: Maku publishes none" $c.images.claudeCode.repository }}
+      claudeCode: {{ include "ap.image" (dict "root" . "image" $c.images.claudeCode) | quote }}
+      {{- end }}
       {{- if and $c.images.browser $c.images.browser.tag }}
       browser: {{ include "ap.image" (dict "root" . "image" $c.images.browser) | quote }}
--- a/charts/maku/templates/run-pod-policy.yaml
+++ b/charts/maku/templates/run-pod-policy.yaml
@@ -17,4 +17,5 @@
 {{- if and $c.images.opencode $c.images.opencode.tag }}{{ $images = append $images $c.images.opencode.repository }}{{ end -}}
 {{- if and $c.images.codex $c.images.codex.tag }}{{ $images = append $images $c.images.codex.repository }}{{ end -}}
+{{- if and $c.images.claudeCode $c.images.claudeCode.tag }}{{ $images = append $images $c.images.claudeCode.repository }}{{ end -}}
 {{- if and $c.images.browser $c.images.browser.tag }}{{ $images = append $images $c.images.browser.repository }}{{ end -}}
 {{- range $svc := list "postgres" "redis" }}{{ $img := index $c.images $svc }}{{ if and $img $img.tag }}{{ $images = append $images $img.repository }}{{ end }}{{ end -}}
--- a/charts/maku/values.yaml
+++ b/charts/maku/values.yaml
@@ -396,4 +396,7 @@ runController:
     # the default names codex, on an alias maku-gateway serves from the openai preset.
     codex: {repository: ghcr.io/smana/maku-codex, tag: ""}
+    # The image you built from ghcr.io/smana/maku-byo with your own Claude Code, on aliases of the
+    # anthropic preset. Maku publishes none: Claude Code is not open source.
+    claudeCode: {repository: "", tag: ""}
     # Optional browser sidecar image (v5 Q16, docs/browser-verification.md): set it to let a
     # Repository with spec.screenshots run its implementer and tester with a loopback-only browser.
--- a/internal/bridge/harness.go
+++ b/internal/bridge/harness.go
@@ -101,7 +101,8 @@ func (e *StatusError) Error() string {
 // Harness names accepted by NewHarnessForKind and AGENT_HARNESS.
 const (
-	HarnessOpenHands = harness.OpenHands
-	HarnessOpenCode  = harness.OpenCode
-	HarnessCodex     = harness.Codex
+	HarnessOpenHands  = harness.OpenHands
+	HarnessOpenCode   = harness.OpenCode
+	HarnessCodex      = harness.Codex
+	HarnessClaudeCode = harness.ClaudeCode
 )
 
@@ -130,5 +131,5 @@ var _ HarnessAPI = (*Harness)(nil)
 func NewHarnessForKind(kind, base, conversationID string) (HarnessAPI, error) {
 	switch kind {
-	case "", HarnessOpenHands, HarnessCodex: // codex_driver.py serves agent-server's routes
+	case "", HarnessOpenHands, HarnessCodex, HarnessClaudeCode: // their drivers serve agent-server's routes
 		return NewHarness(base, conversationID), nil
 	case HarnessOpenCode:
--- a/internal/bridge/manager.go
+++ b/internal/bridge/manager.go
@@ -375,5 +375,5 @@ func (m *Manager) watchStatus(ctx context.Context, w *runWorker, actor LiveActor
 func defaultActorHarness(actor LiveActor, hc *http.Client, statusFn func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
 	switch actor.Harness {
-	case "", HarnessOpenHands, HarnessCodex:
+	case "", HarnessOpenHands, HarnessCodex, HarnessClaudeCode:
 		h := NewHarness(defaultActorHarnessURL, actor.ConversationID)
 		h.hc = hc
--- a/internal/runctl/config.go
+++ b/internal/runctl/config.go
@@ -421,4 +421,7 @@ type Images struct {
 	// Codex is the opt-in Codex runner image, required when a run sets spec.harness: codex.
 	Codex string `json:"codex,omitempty"`
+	// ClaudeCode is the image the user built with their own Claude Code, required when a run sets
+	// spec.harness: claude-code.
+	ClaudeCode string `json:"claudeCode,omitempty"`
 	// Probe runs the preflight's netprobe pod: the run-controller's own image, required in
 	// kubernetes mode.
@@ -440,4 +443,6 @@ func (i Images) For(name string) string {
 	case harness.Codex:
 		return i.Codex
+	case harness.ClaudeCode:
+		return i.ClaudeCode
 	}
 	return ""
```

- [ ] **Step 4: The mechanical copies**

```bash
sed -i 's/Enum=openhands;opencode;codex$/Enum=openhands;opencode;codex;claude-code/' api/v1alpha1/agentrun_types.go api/factory/v1alpha1/task_types.go internal/factory/config/config.go internal/factory/config/evaluation.go
sed -i 's/openhands, opencode or codex/openhands, opencode, codex or claude-code/' api/factory/v1alpha1/task_types.go internal/factory/api/tasks.go internal/factory/fmetrics/fmetrics.go internal/factory/runs/runs.go charts/agent-factory/files/dashboards/agent-factory.json
sed -i 's/maku-browser, maku-codex/maku-browser, maku-byo, maku-codex/; s/maku-browser maku-codex/maku-browser maku-byo maku-codex/' .github/workflows/ci.yaml .github/workflows/release.yaml
task crd:gen
```

- [ ] **Step 5: The check that none was missed**

Run: `go test -race -count=1 ./internal/harness/ ./internal/runctl/ ./internal/bridge/ ./internal/factory/config/ ./internal/factory/api/ ./api/... && git grep -n 'opencode or codex' -- '*.go' '*.yaml' '*.json'`
Expected: `ok` for each, and no line from the grep.

Run: `task chart:check`
Expected: pass, no golden changed.

- [ ] **Step 6: Commit**

```bash
git add internal api config charts .github
git commit -m "feat(harness): accept the claude-code harness with the user's own image"
```

## Task 7: the docs

**Files:**
- Create: `website/content/docs/use/repositories/claude-code-harness.md`
- Modify: ADR-0065, the repositories index, the glossary, upgrading, design choices, providers, observability, and the metrics and API references

- [ ] **Step 1: Write the page**

````markdown
---
title: "Bring your own Claude Code"
linkTitle: "Claude Code harness"
weight: 42
description: "Run tasks on Claude Code with an image you build yourself: why Maku does not ship it, how to build and pin the image, the model aliases it needs, its limits, and how to go back."
diataxis: how-to
---

Maku can run its agents on Claude Code if you add it yourself. Claude Code is not open source, so Maku publishes no image that holds it and no script that downloads it ([why]({{< relref "/docs/decisions/0065-harnesses-that-are-not-open-source.md" >}})). Maku publishes `maku-byo`: its runner and the driver, without the agent.

You accept Anthropic's terms for Claude Code, and your organisation pays for its use. Read [their page on products and credentials](https://code.claude.com/docs/en/legal-and-compliance) before you start.

You need the [model gateway]({{< relref "/docs/install/gateway.md" >}}) (`maku-gateway.enabled: true`), an Anthropic API key and a private registry. A Claude subscription does not work here, and must not be used for this.

## Build the image

1. Get the `claude` binary for Linux musl, for the architecture of your nodes, in version 2.1.355. [Anthropic's setup page](https://code.claude.com/docs/en/setup#binary-integrity-and-code-signing) says where, and how to check its signature.
2. Put it beside this `Dockerfile`, as `claude`:

   ```dockerfile
   FROM ghcr.io/smana/maku-byo:<version>@sha256:<digest>
   COPY --chmod=0755 claude /opt/claude/claude
   ```

3. Build it, and push it to a registry that only your organisation can read:

   ```bash
   docker build -t registry.example.com/agents/claude-code:2.1.355 .
   docker push registry.example.com/agents/claude-code:2.1.355
   ```

To test the binary with Maku's driver first, clone Maku at the same version and run `task harness:claude:contract CLAUDE_DIR=<the directory that holds claude>`. It needs no key and calls no model.

## Set it up

```yaml
maku:
  runController:
    images:
      claudeCode:
        repository: registry.example.com/agents/claude-code
        tag: "2.1.355@sha256:<digest>"
maku-gateway:
  providers:
    anthropic: {preset: anthropic, existingSecret: anthropic-api-key}
  aliases:
    public:
      tier-standard: {provider: anthropic, model: <a Claude model>}
maku-factory:
  config:
    meter:
      prices:
        <a Claude model>: {input: 0, cacheRead: 0, output: 0} # USD per million tokens, from the price list
    runs:
      harnesses: [openhands, claude-code]
      aliasPresets:
        public: {tier-standard: anthropic} # every alias of the gateway, with its preset
```

The API key stays in the gateway. A run holds a short-lived token for one alias, and Claude Code reads it from a file.

## Choose it

| Scope | How |
|---|---|
| One task | The label `harness:claude-code` on the issue, by a maintainer, or `"harness": "claude-code"` in `POST /v1/tasks` |
| One run | `"harness": "claude-code"` in `POST /v1/runs` |
| Half of the tasks, to compare | `evaluation.treatmentHarness: claude-code` ([team evaluation]({{< relref "/docs/get-started/team-evaluation.md" >}})) |
| Every task | `defaults.harness: claude-code` |

Every role of the task needs an alias of the `anthropic` preset. At the first run without one, the whole task moves to the default harness, and its issue says so.

## Limits

- **Claude models only.** The vendor does not support other models behind a gateway.
- **Six tools and the run's MCP servers.** Bash, Read, Glob, Grep, Edit and Write. It has no web tool, no sub-agent and no plugin.
- **The repository's `.claude/` and `.mcp.json` are not read.** They could allow commands without the room, or run hooks. `CLAUDE.md` is not read either: the agent gets the first 32 KiB of [`AGENTS.md`]({{< relref "/docs/use/repositories/make-a-repository-ready.md" >}}), as the other harnesses do.
- **No suspension.** A run keeps its sandbox while it waits for an approval: its conversation ends with its pod.
- **You maintain the image.** Rebuild it when you upgrade Maku. Maku tests its driver against the version above and cannot test your image.

## Go back

Remove `claude-code` from `defaults`, `evaluation` and `runs.harnesses`. New tasks take the default harness. Remove `images.claudeCode` once no task on it is open.
````

- [ ] **Step 2: Update the pages that list the harnesses**

```diff
--- a/website/content/docs/concepts/glossary.md
+++ b/website/content/docs/concepts/glossary.md
@@ -82,5 +82,5 @@ Everything that happens in a room is an event in its log, assigned a gapless seq
 | **Sandbox** | Isolated Agent Substrate sandbox (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`; `pod` mode retained as fallback) behind default-deny network policy and an explicit egress allow-list |
 | **Run role** | A run's role is one of four: `implementer`, `reviewer`, `tester`, `triager`. The scoper is a `triager` run; the judge is a model call inside the implementer's run, not a run |
-| **Harness** | The agent loop inside the run container on `127.0.0.1:8000`: OpenHands agent-server by default, [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) or [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) when opted in |
+| **Harness** | The agent loop inside the run container on `127.0.0.1:8000`: OpenHands agent-server by default, [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) or your own [Claude Code]({{< relref "/docs/use/repositories/claude-code-harness.md" >}}) when opted in |
 | **Bridge** | `maku-bridge` (external bridge in Agent Substrate mode; sidecar `room-bridge` in `pod` mode): pushes harness events to the broker and delivers steering, interrupts and decisions back |
 | **Broker** | `maku-broker` (`room-broker`, see [naming](https://github.com/Smana/maku/blob/main/docs/superpowers/naming.md#technical-names)): authenticates writers, redacts, sequences and stores events, and serves the UI and APIs |
--- a/website/content/docs/decisions/0065-harnesses-that-are-not-open-source.md
+++ b/website/content/docs/decisions/0065-harnesses-that-are-not-open-source.md
@@ -42,6 +42,9 @@ ADR-0041's rule says nothing about a harness that a user adds to their own insta
 
 The images Maku publishes for Kubernetes stay fully open source: every program in them has an open
-source licence. A test holds this: a harness that the code lists as not open source may be in no list
-of published images.
+source licence. A test holds this: the image of a harness that is not open source has no default, and
+nothing in the published images, charts and scripts fetches the agent.
+
+Claude Code is the first harness added under this rule. Maku publishes `maku-byo`, the runner and the
+driver without the agent. The user adds their own copy and pushes the result to their own registry.
 
 Codex ships under this rule as an ordinary opt-in harness. It is never a default, and it runs only on
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -108,4 +108,6 @@ status field only, but an older CRD drops what the factory writes there.
   ([Codex harness]({{< relref "/docs/use/repositories/codex-harness.md" >}})). An alias of the gateway's
   `openai` preset now also serves `/v1/responses`, for runs only.
+- **Your own Claude Code, an opt-in harness.** Maku publishes `maku-byo`, its runner without the agent;
+  you add yours ([Bring your own Claude Code]({{< relref "/docs/use/repositories/claude-code-harness.md" >}})).
 - **A harness without its image is refused at install.** `defaults.harness` or
   `evaluation.treatmentHarness` naming a harness whose `runController.images` tag is empty now fails
--- a/website/content/docs/use/repositories/_index.md
+++ b/website/content/docs/use/repositories/_index.md
@@ -13,4 +13,5 @@ Prepare repositories so agents can build, verify, and coordinate changes cleanly
   {{< card link="opencode-harness/" title="OpenCode harness" subtitle="Run tasks on OpenCode: how a run's harness is chosen, what its image carries, and how to go back." >}}
   {{< card link="codex-harness/" title="Codex harness" subtitle="Run tasks on the Codex CLI: its image, its OpenAI alias, how to choose it, and how to go back." >}}
+  {{< card link="claude-code-harness/" title="Bring your own Claude Code" subtitle="Run tasks on Claude Code with an image you build: why, how, its Anthropic alias and its limits." >}}
   {{< card link="multi-repository/" title="Work across repositories" subtitle="Plan, confirm, and track one change that spans two repositories." >}}
   {{< card link="projects/" title="Group work in a project" subtitle="Label an umbrella issue, add sub-issues or file work into it, and follow the whole feature from the web UI, the terminal or your agent." >}}
```

These have lines too long to quote:

| Page | Find | Replace with |
|---|---|---|
| `concepts/design-choices.md`, row **Harness** | ``opt-in on `openai` aliases \| Headless Claude Code (`` | ``opt-in on `openai` aliases, [your own Claude Code]({{< relref "/docs/use/repositories/claude-code-harness.md" >}}) opt-in on `anthropic` aliases \| Shipping Claude Code (`` |
| `concepts/providers.md` | ``runs on the aliases of the `openai` preset only.`` | ``runs on the aliases of the `openai` preset only, and [Claude Code]({{< relref "/docs/use/repositories/claude-code-harness.md" >}}) on those of the `anthropic` preset.`` |
| `install/observability.md`, `reference/api.md`, `reference/metrics.md` (twice) | `` `openhands`, `opencode` or `codex` `` | `` `openhands`, `opencode`, `codex` or `claude-code` `` |

- [ ] **Step 3: Run the docs checks**

Run: `task docs`
Expected: pass.

- [ ] **Step 4: Commit, `task check`, open PR (c)**

```bash
git add website
git commit -m "docs(harness): bring your own Claude Code"
```

- [ ] **Step 5 (OWNER): make the new package public**

The first push of `main` creates `ghcr.io/smana/maku-byo`. Make it public in the registry's settings: users build from it.

## Task 8: the live evaluation (OWNER)

This needs an Anthropic API key, the owner's image, a live cluster and money.

- [ ] **Step 1 (OWNER): build and pin your image** with the page of Task 7, as a user would. Correct the page wherever it was not enough.

- [ ] **Step 2 (OWNER): one session by hand**

Label an issue `harness:claude-code`. In its room: send a message while it works, interrupt it, continue it, reject one command with a reason, approve the push.
Expected: a pull request with a reviewer's verdict. After the interruption the run stays paused until you continue it.

- [ ] **Step 3 (OWNER): ten tasks against the current default**

```yaml
maku-factory:
  config:
    defaults: {harness: opencode}
    evaluation: {mode: apply, controlPercent: 50, treatmentHarness: claude-code}
    runs:
      harnesses: [openhands, opencode, claude-code]
      aliasPresets: {public: {<each alias of the gateway>: <its preset>}}
```

The alias of the trial's tier is an `anthropic` one, for both arms. Write the ten issue numbers down before the first task starts. Then read:

```promql
sum by (harness, outcome) (increase(maku_factory_task_outcomes_total{cohort=~"control|treatment"}[30d]))
sum by (harness) (increase(maku_factory_task_usd_total{cohort=~"control|treatment"}[30d]))
```

Count stalls by hand, from the end of each implementer run: no stall series has a harness label.

- [ ] **Step 4: publish the result, whatever it is**, beside the Codex one: tasks, merged pull requests, USD per merged pull request, stalls, the issue numbers, the model and the Claude Code version.

- [ ] **Step 5: the Compare page**

Only now does the "Agents that do the work" row in `website/data/compare.json` change to include Claude Code ("Claude Code (bring your own)"), with the date and a link to the page.

---

## Self-review

| Spec | Where |
|---|---|
| H7, three questions, stop rule | Task 1 |
| H8, the user brings it, key empty by default | Tasks 4, 6, 7 |
| H8, Claude models only, key at the gateway, no subscription | `Only: anthropic` (Task 4), Task 7's page |
| H8, the two headers | Task 2, proven in Task 5 |
| H8, other traffic off | Task 3 (`claude_config.py`), proven in Task 5 |
| H8, Agent SDK and its licence | Verified above; Tasks 3 and 4 |
| H9 | ADR-0065 lands with Codex; Tasks 1 and 7 add to it |
| Acceptance 5 | `TestAClosedAgentIsNeverDistributed` (Task 4) |

**What CI cannot see.** A change to a file this driver shares with Codex can break it, and CI has no binary to notice. Before each release that touches `images/`, run `task harness:claude:contract` (**OWNER**).

What was run while planning, on a scratch copy with the Codex plan applied: the 22 contract tests and 5 unit tests on the real 2.1.355 binary for glibc, offline, with the SDK from its source archive; the probe against the built Go stub; the Go tests and linter of the changed packages; the `maku` and umbrella charts' `render.sh`; the proof's values rendered for both presets; the docs checks. What was not run: any Docker build, the musl or arm64 binary, k3d, gVisor, a real model call, the full `task check`.
