# SPDX-License-Identifier: Apache-2.0
"""Tests for Substrate mode in agent_run, git_credential_agent, openhands_driver, and maku-opencode."""
import http.server
import io
import json
import os
import shutil
import socket
import sys
import tempfile
import threading
import unittest
import urllib.request
from unittest import mock

HARNESS_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
OPENCODE_DIR = os.path.abspath(os.path.join(HARNESS_DIR, "..", "maku-opencode"))
sys.path.insert(0, HARNESS_DIR)
if os.path.isdir(OPENCODE_DIR) and OPENCODE_DIR not in sys.path:
    sys.path.append(OPENCODE_DIR)

import agent_run  # noqa: E402
import git_credential_agent as gca  # noqa: E402
import openhands_driver  # noqa: E402
import substrate_bootstrap as sb  # noqa: E402

try:
    import mcp_proxy  # noqa: E402
    import opencode_driver  # noqa: E402
    HAS_OPENCODE = True
except ImportError:
    HAS_OPENCODE = False


class SubstrateCloseInstallTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="maku-sub-close-")
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.checks_dir = os.path.join(self.tmp, "checks")
        self.status_file = os.path.join(self.tmp, "state.json")
        self.begin_file = os.path.join(self.tmp, "begin")
        p = mock.patch.object(agent_run, "CHECKS_DIR", self.checks_dir)
        p.start()
        self.addCleanup(p.stop)

    def _base_env(self, **extra):
        return {
            "SUBSTRATE_MODE": "1",
            "WAIT_INSTALL_CLOSE": "1",
            "MAKU_STATUS_FILE": self.status_file,
            "MAKU_BEGIN_FILE": self.begin_file,
            "INSTALL_CLOSE_WAIT_S": "5",
            "SUBSTRATE_SENTINEL_WAIT_S": "5",
            **extra,
        }

    def test_close_install_waits_for_begin_and_proves_sentinel_nxdomain(self):
        env = self._base_env()
        probed = []
        calls = [0]

        def fake_resolve(host, port):
            probed.append((host, port))
            calls[0] += 1
            if calls[0] == 1:
                return [(socket.AF_INET, socket.SOCK_STREAM, 6, "", ("192.0.2.1", 443))]
            raise socket.gaierror(socket.EAI_NONAME, "Name or service not known")

        seen_install_done = threading.Event()

        def controller():
            for _ in range(50):
                st = sb.read_status_file(self.status_file)
                if st.get("phase") == "install_done":
                    seen_install_done.set()
                    with open(self.begin_file, "w", encoding="utf-8") as f:
                        f.write("begin\n")
                    return
                threading.Event().wait(0.02)

        t = threading.Thread(target=controller, daemon=True)
        t.start()
        agent_run.close_install(env, resolve=fake_resolve, sleep=lambda _: None)
        t.join(timeout=2)

        self.assertTrue(seen_install_done.is_set(), "must write phase=install_done before waiting")
        self.assertGreaterEqual(len(probed), 2)
        self.assertEqual(probed[0][0], "install-check.maku.invalid")
        self.assertTrue(os.path.isfile(os.path.join(self.checks_dir, "install-closed")))
        self.assertEqual(sb.read_status_file(self.status_file).get("phase"), "running")

    def test_close_install_fails_closed_if_sentinel_still_resolves(self):
        env = self._base_env(SUBSTRATE_SENTINEL_WAIT_S="1")
        with open(self.begin_file, "w", encoding="utf-8") as f:
            f.write("begin\n")
        now = [0.0]

        def fake_clock():
            now[0] += 0.4
            return now[0]

        def still_resolves(host, port):
            return [(socket.AF_INET, socket.SOCK_STREAM, 6, "", ("192.0.2.1", 443))]

        with self.assertRaises(agent_run.EgressInstallOpen) as cm:
            agent_run.close_install(env, resolve=still_resolves, sleep=lambda _: None, clock=fake_clock)
        self.assertIn("install-check.maku.invalid", str(cm.exception))
        self.assertFalse(os.path.isfile(os.path.join(self.checks_dir, "install-closed")))

    def test_close_install_fails_closed_if_begin_file_never_appears(self):
        env = self._base_env(INSTALL_CLOSE_WAIT_S="1")
        now = [0.0]

        def fake_clock():
            now[0] += 0.4
            return now[0]

        with self.assertRaises(agent_run.EgressInstallOpen) as cm:
            agent_run.close_install(env, sleep=lambda _: None, clock=fake_clock)
        self.assertIn("begin-agent", str(cm.exception))
        self.assertFalse(os.path.isfile(os.path.join(self.checks_dir, "install-closed")))


class SubstratePlaceholdersAndStatusTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="maku-sub-cred-")
        self.addCleanup(shutil.rmtree, self.tmp, True)

    def test_git_credential_agent_emits_placeholder_without_token_file(self):
        env = {"SUBSTRATE_MODE": "1"}
        with mock.patch.dict(os.environ, env, clear=True):
            out = io.StringIO()
            with mock.patch("sys.stdin", io.StringIO("protocol=https\nhost=github.com\n")), mock.patch("sys.stdout", out):
                rc = gca.main(["git-credential-agent", "get"])
            self.assertEqual(rc, 0)
            self.assertEqual(out.getvalue(), "username=x-access-token\npassword=maku-egress-injected\n")

            tok_out = io.StringIO()
            with mock.patch("sys.stdout", tok_out):
                rc = gca.main(["git-credential-agent", "token"])
            self.assertEqual(rc, 0)
            self.assertEqual(tok_out.getvalue(), "maku-egress-injected\n")

            self.assertEqual(gca.main(["git-credential-agent", "revoke"]), 0)

    def test_agent_run_and_openhands_placeholder_credentials(self):
        env = {"SUBSTRATE_MODE": "1"}
        self.assertEqual(agent_run.mcp_bearer(env), "Bearer maku-egress-injected")
        self.assertEqual(agent_run._api_key(env), "maku-egress-injected")
        self.assertEqual(openhands_driver._api_key(env), "maku-egress-injected")
        self.assertEqual(openhands_driver._mcp_bearer(env), "Bearer maku-egress-injected")

    def test_agent_run_final_read_skips_bridge_url_in_substrate_mode(self):
        hits = []

        class H(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                hits.append(self.path)
                self.send_response(200)
                self.end_headers()

            def log_message(self, *args):
                pass

        srv = http.server.HTTPServer(("127.0.0.1", 0), H)
        t = threading.Thread(target=srv.serve_forever, daemon=True)
        t.start()
        self.addCleanup(srv.shutdown)
        self.addCleanup(srv.server_close)

        flushed = []
        env = {"SUBSTRATE_MODE": "1", "BRIDGE_URL": f"http://127.0.0.1:{srv.server_port}"}
        ans = agent_run.final_read(env, steps=lambda: flushed.append(True), end="completed")
        self.assertEqual(ans, "")
        self.assertEqual(flushed, [True])
        self.assertEqual(hits, [], "Substrate mode must not POST to BRIDGE_URL/final-read")

    def test_agent_run_record_final_status_writes_terminal_fields(self):
        status_file = os.path.join(self.tmp, "state.json")
        env = {"SUBSTRATE_MODE": "1", "MAKU_STATUS_FILE": status_file}
        agent_run.record_substrate_final(env, code=0, end="completed")
        st = sb.read_status_file(status_file)
        self.assertEqual(st["phase"], "finished")
        self.assertEqual(st["exitCode"], 0)
        self.assertEqual(st["endReason"], "completed")

        agent_run.record_substrate_final(env, code=1, end="stalled")
        st = sb.read_status_file(status_file)
        self.assertEqual(st["phase"], "failed")
        self.assertEqual(st["exitCode"], 1)
        self.assertEqual(st["endReason"], "stalled")


@unittest.skipUnless(HAS_OPENCODE, "maku-opencode modules not on PYTHONPATH in this image")
class SubstrateOpenCodeTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="maku-sub-oc-")
        self.addCleanup(shutil.rmtree, self.tmp, True)

    def test_mcp_proxy_sends_placeholder_bearer_in_substrate_mode(self):
        got_headers = []

        class Upstream(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                got_headers.append(dict(self.headers))
                raw = b'{"jsonrpc":"2.0","id":1,"result":{}}'
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(raw)))
                self.end_headers()
                self.wfile.write(raw)

            def log_message(self, *args):
                pass

        upstream = http.server.HTTPServer(("127.0.0.1", 0), Upstream)
        t = threading.Thread(target=upstream.serve_forever, daemon=True)
        t.start()
        self.addCleanup(upstream.shutdown)
        self.addCleanup(upstream.server_close)

        with mock.patch.dict(os.environ, {"SUBSTRATE_MODE": "1"}, clear=False):
            proxy = mcp_proxy.MCPCredentialProxy(
                upstream_url=f"http://127.0.0.1:{upstream.server_port}/mcp",
                token_file=None,
            )
            url = proxy.start()
            self.addCleanup(proxy.stop)
            req = urllib.request.Request(
                url,
                data=b'{"jsonrpc":"2.0","id":1,"method":"ping"}',
                method="POST",
                headers={"Content-Type": "application/json"},
            )
            with urllib.request.urlopen(req, timeout=5) as resp:
                self.assertEqual(resp.status, 200)

        self.assertEqual(len(got_headers), 1)
        self.assertEqual(got_headers[0].get("Authorization"), "Bearer maku-egress-injected")

    def test_opencode_driver_reports_session_password_and_terminal_to_status_file(self):
        status_file = os.path.join(self.tmp, "state.json")
        root = os.path.join(self.tmp, "oc")
        env = {
            "SUBSTRATE_MODE": "1",
            "MAKU_STATUS_FILE": status_file,
            "ROLE": "implementer",
            "RUN_ID": "abcdefgh",
            "MODEL": "agent-default",
            "OPENCODE_WORKSPACE_ROOT": root,
            "OPENCODE_SESSION_ID_FILE": os.path.join(root, "session"),
            "OPENCODE_PASSWORD_FILE": os.path.join(root, "password"),
            "OPENCODE_TERMINAL_FILE": os.path.join(root, "terminal"),
            "OPENCODE_WORKDIR": os.path.join(self.tmp, "repo"),
        }
        driver = opencode_driver.OpenCodeDriver(env)
        with mock.patch.object(opencode_driver.subprocess, "Popen", return_value=mock.MagicMock()):
            driver.start()

        st = sb.read_status_file(status_file)
        self.assertTrue(st.get("opencodePassword"))
        self.assertEqual(st["opencodePassword"], driver.password)

        def fake_req(method, path, body=None, timeout=30):
            if method == "POST" and path == "/api/session":
                return {"data": {"id": "ses_sub123"}}
            return {}

        with mock.patch.object(driver, "_request", side_effect=fake_req):
            from harness_types import ConversationRequest
            sid = driver.create_conversation(ConversationRequest(env=env, task="do it", rules="rules"))

        self.assertEqual(sid, "ses_sub123")
        st = sb.read_status_file(status_file)
        self.assertEqual(st["opencodeSessionID"], "ses_sub123")
        self.assertEqual(st["opencodePassword"], driver.password)
        self.assertFalse(st["opencodeTerminal"])

        with mock.patch.object(driver, "interrupt"):
            driver.mark_stuck("ses_sub123", "repeat_tool")
        st = sb.read_status_file(status_file)
        self.assertTrue(st["opencodeTerminal"])


if __name__ == "__main__":
    unittest.main()
