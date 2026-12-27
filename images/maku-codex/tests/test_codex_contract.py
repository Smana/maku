"""The pinned Codex binary, driven by CodexDriver over its loopback API against scripted servers. No network, no model."""
import json
import os
import tempfile
import time
import unittest
import urllib.error
import urllib.request

import stubs
from codex_driver import CodexDriver
from harness_types import ConversationRequest

BINARY = os.environ.get("CODEX_APP_SERVER", "/usr/local/bin/codex-app-server")
CID = "11111111-2222-3333-4444-555555555555"


def commands() -> list[list[str]]:
    """The argv of every live process, from /proc: BusyBox's ps has no -e."""
    found = []
    for pid in filter(str.isdigit, os.listdir("/proc")):
        try:
            with open("/proc/%s/cmdline" % pid, encoding="utf-8", errors="replace") as f:
                found.append(f.read().rstrip("\0").split("\0"))
        except OSError:
            pass  # it ended meanwhile
    return found


class Session(unittest.TestCase):
    def begin(self, script: list, *, role: str = "implementer", room: bool = True, mcp: bool = False, env: dict | None = None,
              before=None):
        self.dir = tempfile.mkdtemp()
        self.repo = os.path.join(self.dir, "repo")
        self.token = os.path.join(self.dir, "token")
        self.set_token("token-one")
        self.provider = stubs.Provider(script)
        self.addCleanup(self.provider.close)
        environ = {**{k: os.environ[k] for k in ("PATH", "HOME") if k in os.environ}, "ROLE": role, "MODEL": "tier-standard", "CONVERSATION_ID": CID,
                   "LLM_BASE_URL": "http://127.0.0.1:%d/m/tier-standard/v1" % self.provider.port, "LLM_API_KEY_FILE": self.token,
                   **({"BRIDGE_URL": "http://127.0.0.1:1"} if room else {}), **(env or {})}
        if mcp:
            self.mcp = stubs.MCP()
            self.addCleanup(self.mcp.close)
            environ |= {"MCP_URL": "http://127.0.0.1:%d/mcp" % self.mcp.port, "MCP_TOKEN_FILE": self.token}
        self.driver = CodexDriver(environ, home=os.path.join(self.dir, "home"), repo_dir=self.repo, port=0, command=[BINARY])
        self.driver.start()
        self.addCleanup(self.driver.stop, 5)
        self.driver.wait_ready(20)
        if before:
            before(self.repo)
        self.driver.create_conversation(ConversationRequest(env=environ, task="the task", rules="the rules"))

    def set_token(self, value: str) -> None:
        with open(self.token, "w", encoding="utf-8") as f:
            f.write(value)

    def http(self, method: str, path: str = "", body: dict | None = None):
        url = "http://127.0.0.1:%d/api/conversations/%s%s" % (self.driver.api.port, CID, path)
        req = urllib.request.Request(url, method=method, data=None if body is None else json.dumps(body).encode())
        with urllib.request.urlopen(req, timeout=15) as resp:
            return json.loads(resp.read())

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


class ContractTest(Session):
    def test_a_command_gets_the_runs_environment(self):
        # PATH holds the tools mise installed, GIT_TOKEN_FILE is what git's credential helper reads.
        path = "/run-tools:" + os.environ["PATH"]
        self.begin([[stubs.command("c1", 'echo "[$PATH] [$GIT_TOKEN_FILE]"; shopt login_shell')]], room=False,
                   env={"PATH": path, "GIT_TOKEN_FILE": "/run/agent/git/token"})
        self.until("finished")
        said = next(e for e in self.events() if e["kind"] == "ObservationEvent")["observation"]["content"][0]["text"]
        self.assertIn("[%s] [/run/agent/git/token]" % path, said)
        self.assertRegex(said, r"login_shell\s+off")

    def test_the_checkouts_guidance_reaches_the_agent_through_the_rules_only(self):
        def lay_out(repo: str) -> None:  # the clone lands after the server starts, as in agent_run
            os.makedirs(os.path.join(repo, ".git"), exist_ok=True)
            with open(os.path.join(repo, "AGENTS.md"), "w", encoding="utf-8") as f:
                f.write("FROM-THE-CHECKOUT\n")

        self.begin([], before=lay_out)
        self.until("finished")
        sent = json.dumps([r["body"] for r in self.provider.requests])
        self.assertIn("the rules", sent)
        self.assertNotIn("FROM-THE-CHECKOUT", sent)

    def test_offers_only_the_tools_a_room_can_classify(self):
        self.begin([], mcp=True)
        self.until("finished")
        # Codex adds the three resource readers beside any MCP server. The run's servers offer no resource, and
        # the credential proxy is the only way to them.
        self.assertEqual(self.provider.tools(), [
            "apply_patch", "exec_command", "list_mcp_resource_templates", "list_mcp_resources", "mcp__platform",
            "message_user", "read_mcp_resource", "write_stdin"])

    def test_a_question_to_the_user_is_refused_and_the_turn_goes_on(self):
        ask = {"questions": [{"id": "q", "header": "h", "question": "which?", "options": [
            {"label": "a", "description": "a"}, {"label": "b", "description": "b"}]}]}
        self.begin([[stubs.function("c1", "request_user_input", ask, namespace="message_user")]])
        self.until("finished")
        self.assertEqual(len(self.provider.requests), 2)

    def test_calls_only_the_responses_route_with_the_mounted_token(self):
        self.begin([])
        self.until("finished")
        self.assertEqual(self.provider.other, [])
        got = self.provider.requests[0]
        self.assertEqual((got["path"], got["authorization"]), ("/m/tier-standard/v1/responses", "Bearer token-one"))
        self.assertEqual((got["body"]["model"], got["body"]["store"]), ("tier-standard", False))
        self.assertIn("the rules", self.provider.text(0))

    def test_rereads_the_token_after_a_401(self):
        def expired(_body):
            self.set_token("token-two")
            return 401
        self.begin([expired])
        self.until("finished")
        self.assertEqual([r["authorization"] for r in self.provider.requests], ["Bearer token-one", "Bearer token-two"])

    def test_holds_a_command_until_the_room_accepts(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        self.assertFalse(os.path.exists(os.path.join(self.repo, "made")))
        action = self.events()[-1]
        self.assertEqual((action["kind"], action["tool_name"], action["action"]), ("ActionEvent", "shell", {"command": "echo hi > made"}))
        self.answer(True)
        self.until("finished")
        self.assertTrue(os.path.exists(os.path.join(self.repo, "made")))
        self.assertEqual(self.kinds(), ["MessageEvent", "ActionEvent", "ObservationEvent", "MessageEvent"])

    def test_holds_a_patch_until_the_room_accepts(self):
        self.begin([[stubs.patch("c1", stubs.add_file("a.txt"))]])
        self.until("waiting_for_confirmation")
        action = self.events()[-1]
        self.assertEqual((action["tool_name"], os.path.basename(action["action"]["path"])), ("patch", "a.txt"))
        self.answer(True)
        self.until("finished")
        self.assertTrue(os.path.exists(os.path.join(self.repo, "a.txt")))

    def test_a_rejection_stops_the_call_and_its_reason_reaches_the_model(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        self.answer(False, "use the README instead")
        self.until("finished")
        self.assertFalse(os.path.exists(os.path.join(self.repo, "made")))
        rejected = next(e for e in self.events() if e["kind"] == "UserRejectObservation")
        self.assertEqual((rejected["tool_call_id"], rejected["rejection_reason"]), ("c1", "use the README instead"))
        self.assertIn("use the README instead", self.provider.text(1))
        self.assertEqual(self.kinds().count("MessageEvent"), 2, "the reason is not a second user message")

    def test_answers_every_call_of_a_step_at_once(self):
        self.begin([[stubs.command("c1", "echo a > a"), stubs.command("c2", "echo b > b")]])
        end = time.monotonic() + 20
        while self.kinds().count("ActionEvent") < 2 or len(self.driver._held) < 2:
            self.assertLess(time.monotonic(), end)
            time.sleep(0.02)
        self.answer(True)
        self.until("finished")
        self.assertEqual(sorted(os.listdir(self.repo)), ["a", "b"])

    def test_a_shell_cannot_be_fed_after_its_approval(self):
        def feed(body):
            session = json.dumps(body["input"]).split("session ID ")[1].split("\\n")[0]
            return [stubs.function("c2", "write_stdin", {"session_id": int(session), "chars": "echo no > made\n", "yield_time_ms": 300})]
        self.begin([[stubs.command("c1", "sleep 3; cat", yield_time_ms=300)], feed])
        self.until("waiting_for_confirmation")
        self.answer(True)
        self.until("finished")
        self.assertIn("stdin is closed for this session", self.provider.text(2))
        self.assertFalse(os.path.exists(os.path.join(self.repo, "made")))

    def test_a_terminal_is_refused(self):
        self.begin([[stubs.command("c1", "bash", tty=True)]])
        self.until("finished")
        self.assertIn("TTY execution is disabled", self.provider.text(1))
        self.assertNotIn("ActionEvent", self.kinds())

    def test_steers_a_running_turn(self):
        self.begin([[stubs.command("c1", "true")]], room=False)
        # request 1 is the one after the command: the message sent while request 0 waits is in it.
        self.until("finished")
        arrived, gate = self.provider.hold(2)
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "go on"}], "run": True})
        self.assertTrue(arrived.wait(10))
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "and look at X"}], "run": False})
        gate.set()
        self.until("finished")
        self.assertIn("and look at X", self.provider.text(3))

    def test_interrupts_and_continues(self):
        self.begin([])
        self.until("finished")
        arrived, gate = self.provider.hold(1)
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "go on"}], "run": True})
        self.assertTrue(arrived.wait(10))
        self.http("POST", "/interrupt")
        self.assertEqual(self.status(), "paused")
        self.assertEqual(self.kinds()[-1], "InterruptEvent")
        gate.set()
        self.http("POST", "/run")
        self.until("finished")

    def test_a_message_steered_into_an_interrupted_turn_opens_the_next_one(self):
        self.begin([])
        self.until("finished")
        arrived, gate = self.provider.hold(1)
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "go on"}], "run": True})
        self.assertTrue(arrived.wait(10))
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "and look at X"}], "run": False})
        self.http("POST", "/interrupt")
        gate.set()
        self.http("POST", "/run")
        self.until("finished")
        self.assertEqual(self.provider.text(2).count("and look at X"), 1)
        said = [e["llm_message"]["content"][0]["text"] for e in self.events() if e["kind"] == "MessageEvent" and e["source"] == "user"]
        self.assertEqual(said, ["the task", "go on", "and look at X"])

    def test_an_interrupt_ends_a_running_command(self):
        self.begin([[stubs.command("c1", "sleep 30; echo late > made")]], room=False)
        end = time.monotonic() + 10
        while not [c for c in commands() if c[:2] == ["sleep", "30"]]:
            self.assertLess(time.monotonic(), end, "the command never ran")
            time.sleep(0.02)
        self.http("POST", "/interrupt")
        self.assertEqual(self.status(), "paused")
        self.assertEqual([c for c in commands() if c[:2] == ["sleep", "30"]], [])

    def test_a_run_while_a_call_waits_never_accepts_it(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        with self.assertRaises(urllib.error.HTTPError) as refused:
            self.http("POST", "/run")
        refused.exception.close()
        self.assertEqual((refused.exception.code, self.status()), (409, "waiting_for_confirmation"))

    def test_a_restarted_bridge_finds_the_same_log_and_the_held_call(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        before = self.events()
        self.http("POST", "/confirmation_policy", {"policy": {"kind": "AlwaysConfirm"}})  # what a starting bridge sends
        self.assertEqual((self.events(), self.status()), (before, "waiting_for_confirmation"))
        self.answer(True)
        self.until("finished")
        self.assertEqual(self.events()[:len(before)], before)
        self.assertTrue(os.path.exists(os.path.join(self.repo, "made")))

    def test_a_steering_message_supersedes_a_held_call(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "stop that"}], "run": False})
        self.answer(False, "superseded")
        self.until("finished")
        self.assertIn("stop that", self.provider.text(1))
        self.assertFalse(os.path.exists(os.path.join(self.repo, "made")))

    def test_mcp_calls_are_held_like_commands(self):
        for accept in (True, False):
            with self.subTest(accept=accept):
                self.begin([[stubs.function("c1", "echo", {"text": "hi"}, namespace="mcp__platform")]], mcp=True)
                self.until("waiting_for_confirmation")
                action = self.events()[-1]
                self.assertEqual((action["tool_name"], action["action"]), ("platform_echo", {"text": "hi"}))
                self.answer(accept, "no")
                self.until("finished")
                self.assertEqual(len(self.mcp.calls), 1 if accept else 0)
                last = self.events()[2]
                self.assertEqual(last["kind"], "ObservationEvent" if accept else "UserRejectObservation")

    def test_roles_are_held_without_a_room(self):
        cases = {"implementer": True, "reviewer": False, "triager": False, "tester": False, "stranger": False}
        for role, edits in cases.items():
            with self.subTest(role=role):
                self.begin([[stubs.patch("c1", stubs.add_file("a.txt"))]], role=role, room=False)
                self.until("finished")
                self.assertEqual(os.path.exists(os.path.join(self.repo, "a.txt")), edits)

    def test_a_patch_outside_the_clone_is_denied(self):
        self.begin([[stubs.patch("c1", stubs.add_file("../out.txt"))]], room=False)
        self.until("finished")
        self.assertFalse(os.path.exists(os.path.join(self.dir, "out.txt")))
        self.assertIn("outside the repository clone", self.provider.text(1))

    def test_a_refused_model_call_ends_the_turn_as_an_error(self):
        self.begin([403] * 20)
        self.until("error")
        self.assertLessEqual(len(self.provider.requests), 6, "a refused run must not hammer the gateway")
        self.assertEqual(self.kinds()[-1], "ConversationErrorEvent")

    def test_counts_each_response_once(self):
        self.begin([[stubs.command("c1", "true")]], room=False)
        self.until("finished")
        got = [e["usage"] for e in self.driver.events(CID).items if e["kind"] == "UsageEvent"]
        self.assertEqual(got, [{"input": 800, "output": 60, "reasoning": 40, "cache": {"read": 200}}] * 2)

    def test_a_dead_server_is_an_error_not_a_wait(self):
        self.begin([[stubs.command("c1", "true")]])
        self.until("waiting_for_confirmation")
        self.driver.server.process.kill()
        self.until("error")
        self.assertEqual(self.events()[-1]["code"], "harness_exited")


ROLES = ("implementer", "reviewer", "tester", "triager")
PROVIDERS = ("openai",)  # internal/harness lists the same: Codex speaks the Responses API only
CAPABILITIES = ("tools", "edit", "mcp", "steer", "interrupt", "resume", "usage", "final_read")


class MatrixTest(Session):
    """Every role on every provider Codex may use, one session each: no cell is skipped."""

    def test_matrix(self):
        covered = set()
        for provider in PROVIDERS:
            for role in ROLES:
                with self.subTest(provider=provider, role=role):
                    covered |= {(provider, role, c) for c in self.cells(role)}
        self.assertEqual(covered, {(p, r, c) for p in PROVIDERS for r in ROLES for c in CAPABILITIES})

    def cells(self, role: str) -> list[str]:
        self.begin([
            [stubs.command("c1", "echo ran")], [stubs.patch("c2", stubs.add_file("a.txt"))],
            [stubs.function("c3", "echo", {"text": "hi"}, namespace="mcp__platform")], [stubs.message("first turn done")],
        ], role=role, mcp=True)
        for _ in range(3 if role == "implementer" else 2):  # the others' patch is denied before the room sees it
            self.until("waiting_for_confirmation")
            self.answer(True)
        self.until("finished")
        results = {e["tool_call_id"]: e["kind"] for e in self.events() if e.get("source") == "environment"}
        edited = role == "implementer"
        self.assertEqual(results, {"c1": "ObservationEvent", "c2": "ObservationEvent" if edited else "UserRejectObservation",
                                   "c3": "ObservationEvent"})
        self.assertEqual((os.path.exists(os.path.join(self.repo, "a.txt")), len(self.mcp.calls)), (edited, 1))
        self.assertEqual(self.events()[-1]["llm_message"]["content"][0]["text"], "first turn done")
        self.assertEqual(sum(e["kind"] == "UsageEvent" for e in self.driver.events(CID).items), 4)
        arrived, gate = self.provider.hold(4)
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "go on"}], "run": True})
        self.assertTrue(arrived.wait(10))
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "and look at X"}], "run": False})
        self.http("POST", "/interrupt")
        self.assertEqual(self.status(), "paused")
        gate.set()
        self.http("POST", "/run")
        self.until("finished")
        self.assertIn("and look at X", self.provider.text(5))
        return ["tools", "edit", "mcp", "steer", "interrupt", "resume", "usage", "final_read"]


if __name__ == "__main__":
    unittest.main()
