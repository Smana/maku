# SPDX-License-Identifier: Apache-2.0
"""Tests for substrate_bootstrap.py: the loopback :8084 Substrate control server."""
import json
import os
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
import unittest
import urllib.error
import urllib.request

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
import substrate_bootstrap as sb  # noqa: E402


def _http(base: str, method: str, path: str, body: bytes | dict | None = None, headers: dict | None = None):
    hdrs = dict(headers or {})
    if isinstance(body, dict):
        data = json.dumps(body).encode("utf-8")
        hdrs.setdefault("Content-Type", "application/json")
    else:
        data = body
    req = urllib.request.Request(base + path, data=data, method=method, headers=hdrs)
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:
            raw = resp.read()
            return resp.status, json.loads(raw.decode("utf-8")) if raw else {}
    except urllib.error.HTTPError as exc:
        raw = exc.read()
        return exc.code, json.loads(raw.decode("utf-8")) if raw else {}


class BootstrapServerTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="maku-sb-test-")
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.bootstrap_dir = os.path.join(self.tmp, "bootstrap")
        self.trust_bundle = os.path.join(self.tmp, "trust-bundle.pem")
        with open(self.trust_bundle, "w", encoding="utf-8") as f:
            f.write("-----BEGIN CERTIFICATE-----\nSUBSTRATE-CA\n-----END CERTIFICATE-----\n")
        self.extra_ca = os.path.join(self.tmp, "extra-ca.pem")
        with open(self.extra_ca, "w", encoding="utf-8") as f:
            f.write("-----BEGIN CERTIFICATE-----\nCORP-CA\n-----END CERTIFICATE-----\n")
        self.launched: list[dict] = []
        self.launch_event = threading.Event()
        self.server = None

    def _start_server(self, launcher=None, base_env=None):
        if launcher is None:
            def launcher(env):
                self.launched.append(env)
                self.launch_event.set()
                return None

        srv = sb.ControlServer(
            host="127.0.0.1",
            port=0,
            bootstrap_dir=self.bootstrap_dir,
            trust_bundle_path=self.trust_bundle,
            extra_ca_path=self.extra_ca,
            launcher=launcher,
            base_env=base_env,
        )
        srv.start()
        self.addCleanup(srv.stop)
        self.server = srv
        return srv.base_url

    def test_readyz_returns_200_while_idle(self):
        base = self._start_server()
        status, body = _http(base, "GET", "/maku/readyz")
        self.assertEqual(status, 200)
        self.assertEqual(body, {"ok": True})
        st_code, st = _http(base, "GET", "/maku/status")
        self.assertEqual(st_code, 200)
        self.assertEqual(st["phase"], "idle")

    def test_start_writes_files_merges_ca_injects_placeholders_and_unsets_secrets(self):
        base_env = {
            "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
            "BRIDGE_URL": "http://127.0.0.1:9999",
            "GITHUB_TOKEN_FILE": "/run/secrets/gh",
            "GIT_TOKEN_FILE": "/run/secrets/git",
            "GIT_TOKEN_REVOCABLE": "1",
            "LLM_API_KEY_FILE": "/run/secrets/llm",
            "MCP_TOKEN_FILE": "/run/secrets/mcp",
            "CLUSTER_MCP_TOKEN_FILE": "/run/secrets/cluster",
        }
        base = self._start_server(base_env=base_env)
        payload = {
            "runID": "abcdefgh",
            "role": "implementer",
            "repository": "acme/demo",
            "baseRef": "main",
            "branch": "maku/fix-1",
            "model": "agent-default",
            "lightModel": "tier-light",
            "effort": "high",
            "dataClass": "public",
            "conversationID": "conv-1",
            "roomID": "room-1",
            "taskID": "task-1",
            "taskURL": "https://github.com/acme/demo/issues/1",
            "task": "Fix the bug",
            "rules": "Follow AGENTS.md",
            "gatewayURL": "https://gateway.internal/v1",
            "roomToolsURL": "https://broker.internal:8090/mcp",
            "clusterToolsURL": "https://cluster.internal/mcp",
            "browserGateURL": "http://127.0.0.1:8086/mcp",
            "loop": {"checks": True, "search": True, "stallSteps": 80, "continuations": 2},
            "safeOutputs": ["pr", "push"],
            "forgeRead": True,
            "prDraft": True,
            "maxTokens": 500000,
            "maxMicroUSD": 2500000,
            "maxMinutes": 60,
            "waitInstallClose": True,
        }
        status, body = _http(base, "POST", "/maku/start", payload)
        self.assertEqual(status, 200)
        self.assertEqual(body["phase"], "booting")
        self.assertTrue(self.launch_event.wait(timeout=3))
        self.assertEqual(len(self.launched), 1)
        env = self.launched[0]

        with open(os.path.join(self.bootstrap_dir, "task.md"), encoding="utf-8") as f:
            self.assertEqual(f.read(), "Fix the bug")
        with open(os.path.join(self.bootstrap_dir, "rules.md"), encoding="utf-8") as f:
            self.assertEqual(f.read(), "Follow AGENTS.md")

        ca_file = os.path.join(self.bootstrap_dir, "ca-bundle.pem")
        self.assertTrue(os.path.isfile(ca_file))
        with open(ca_file, encoding="utf-8") as f:
            ca_text = f.read()
        self.assertIn("SUBSTRATE-CA", ca_text)
        self.assertIn("CORP-CA", ca_text)
        for var in ("SSL_CERT_FILE", "REQUESTS_CA_BUNDLE", "GIT_SSL_CAINFO", "CURL_CA_BUNDLE", "NODE_EXTRA_CA_CERTS"):
            self.assertEqual(env[var], ca_file)

        self.assertEqual(env["SUBSTRATE_MODE"], "1")
        self.assertEqual(env["GH_TOKEN"], "maku-egress-injected")
        self.assertEqual(env["LLM_API_KEY"], "maku-egress-injected")
        self.assertEqual(env["MCP_TOKEN"], "maku-egress-injected")
        for forbidden in (
            "BRIDGE_URL",
            "GITHUB_TOKEN_FILE",
            "GIT_TOKEN_FILE",
            "GIT_TOKEN_REVOCABLE",
            "LLM_API_KEY_FILE",
            "MCP_TOKEN_FILE",
            "CLUSTER_MCP_TOKEN_FILE",
        ):
            self.assertNotIn(forbidden, env)

        self.assertEqual(env["RUN_ID"], "abcdefgh")
        self.assertEqual(env["ROLE"], "implementer")
        self.assertEqual(env["REPOSITORY"], "acme/demo")
        self.assertEqual(env["BRANCH"], "maku/fix-1")
        self.assertEqual(env["LLM_BASE_URL"], "https://gateway.internal/v1")
        self.assertEqual(env["MCP_URL"], "https://broker.internal:8090/mcp")
        self.assertEqual(env["CLUSTER_MCP_URL"], "https://cluster.internal/mcp")
        self.assertEqual(env["BROWSER_MCP_URL"], "http://127.0.0.1:8086/mcp")
        self.assertEqual(env["AGENT_CHECKS"], "1")
        self.assertEqual(env["AGENT_SEARCH"], "1")
        self.assertEqual(json.loads(env["AGENT_LOOP"]), {"stallSteps": 80, "continuations": 2})
        self.assertEqual(env["SAFE_OUTPUTS"], "pr,push")
        self.assertEqual(env["FORGE_READ"], "1")
        self.assertEqual(env["AGENT_PR_DRAFT"], "1")
        self.assertEqual(env["AGENT_RUN_MAX_TOKENS"], "500000")
        self.assertEqual(env["AGENT_RUN_MAX_MICRO_USD"], "2500000")
        self.assertEqual(env["AGENT_RUN_SECONDS"], "3600")
        self.assertEqual(env["WAIT_INSTALL_CLOSE"], "1")

    def test_start_idempotent_same_run_id_and_409_different_run_id(self):
        base = self._start_server()
        req1 = {"runID": "abcdefgh", "role": "implementer", "repository": "acme/demo"}
        st1, body1 = _http(base, "POST", "/maku/start", req1)
        self.assertEqual(st1, 200)
        self.assertEqual(body1["phase"], "booting")

        st2, body2 = _http(base, "POST", "/maku/start", req1)
        self.assertEqual(st2, 200)
        self.assertEqual(body2["phase"], "booting")
        self.assertEqual(len(self.launched), 1, "idempotent replay must not launch a second runner")

        req2 = {"runID": "zzzzzzzz", "role": "implementer", "repository": "acme/demo"}
        st3, body3 = _http(base, "POST", "/maku/start", req2)
        self.assertEqual(st3, 409)
        self.assertEqual(body3, {"error": "already_started"})
        self.assertEqual(len(self.launched), 1)

    def test_start_rejects_oversized_body_with_413(self):
        base = self._start_server()
        oversized = b"x" * (sb.MAX_START_BODY_BYTES + 1)
        st, body = _http(base, "POST", "/maku/start", oversized, headers={"Content-Type": "application/json"})
        self.assertEqual(st, 413)
        self.assertIn("error", body)

    def test_start_rejects_invalid_json_and_missing_required_fields_with_400(self):
        base = self._start_server()
        st, _ = _http(base, "POST", "/maku/start", b"{not-json", headers={"Content-Type": "application/json"})
        self.assertEqual(st, 400)

        for missing_req in (
            {"role": "implementer", "repository": "acme/demo"},
            {"runID": "abcdefgh", "repository": "acme/demo"},
            {"runID": "abcdefgh", "role": "implementer"},
            {},
        ):
            st, body = _http(base, "POST", "/maku/start", missing_req)
            self.assertEqual(st, 400)
            self.assertIn("error", body)

    def test_status_tracks_phases_and_opencode_metadata(self):
        base = self._start_server()
        req = {"runID": "abcdefgh", "role": "implementer", "repository": "acme/demo"}
        st, _ = _http(base, "POST", "/maku/start", req)
        self.assertEqual(st, 200)

        state_file = os.path.join(self.bootstrap_dir, "state.json")
        for phase in ("installing", "install_done"):
            sb.update_status_file(state_file, phase=phase)
            code, body = _http(base, "GET", "/maku/status")
            self.assertEqual(code, 200)
            self.assertEqual(body["runID"], "abcdefgh")
            self.assertEqual(body["phase"], phase)

        # begin-agent unblocks install_done and transitions to running
        code, body = _http(base, "POST", "/maku/begin-agent", b"")
        self.assertEqual(code, 200)
        self.assertEqual(body, {"ok": True})
        self.assertTrue(self.server.begin_event.is_set())
        self.assertTrue(os.path.isfile(os.path.join(self.bootstrap_dir, "begin")))
        code, st_body = _http(base, "GET", "/maku/status")
        self.assertEqual(code, 200)
        self.assertEqual(st_body["phase"], "running")

        # OpenCode metadata + terminal status
        sb.update_status_file(
            state_file,
            phase="finished",
            exitCode=0,
            endReason="completed",
            opencodeSessionID="ses_abc123",
            opencodePassword="ephemeral-password",
            opencodeTerminal=True,
        )
        code, st_body = _http(base, "GET", "/maku/status")
        self.assertEqual(code, 200)
        self.assertEqual(st_body["phase"], "finished")
        self.assertEqual(st_body["exitCode"], 0)
        self.assertEqual(st_body["endReason"], "completed")
        self.assertEqual(st_body["opencodeSessionID"], "ses_abc123")
        self.assertEqual(st_body["opencodePassword"], "ephemeral-password")
        self.assertTrue(st_body["opencodeTerminal"])

    def test_stop_sends_sigterm_to_runner_process_group(self):
        marker = os.path.join(self.tmp, "sigterm-received")
        script = (
            "import signal, time, pathlib\n"
            f"p = pathlib.Path({marker!r})\n"
            "def h(s, f):\n"
            "    p.write_text('got-sigterm')\n"
            "    raise SystemExit(0)\n"
            "signal.signal(signal.SIGTERM, h)\n"
            "time.sleep(30)\n"
        )
        procs = []

        def launcher(env):
            proc = subprocess.Popen(
                [sys.executable, "-c", script],
                env=env,
                start_new_session=True,
            )
            procs.append(proc)
            return proc

        base = self._start_server(launcher=launcher)
        st, _ = _http(base, "POST", "/maku/start", {"runID": "abcdefgh", "role": "implementer", "repository": "acme/demo"})
        self.assertEqual(st, 200)
        # Give child python a moment to register its SIGTERM handler
        time.sleep(0.25)

        st, body = _http(base, "POST", "/maku/stop", b"")
        self.assertEqual(st, 200)
        self.assertEqual(body, {"ok": True})
        self.assertEqual(procs[0].wait(timeout=5), 0)
        self.assertTrue(os.path.isfile(marker))
        with open(marker, encoding="utf-8") as f:
            self.assertEqual(f.read(), "got-sigterm")


if __name__ == "__main__":
    unittest.main()
