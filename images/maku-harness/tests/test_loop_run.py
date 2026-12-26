"""agent_run's half of the loop policy (loops design L2, L3): the commit count and the stall rule on
a real clone, the checks and the judge's call against stand-ins, the drive, and the end's report.
Needs the openhands SDK for the message shape, so it runs in the image: docker build --target test.
"""
import http.client
import http.server
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import threading
import urllib.error
import unittest
from unittest import mock

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
import agent_run  # noqa: E402
import loop_policy as lp  # noqa: E402

POLICY = lp.Policy(stall_steps=80, continuations=2, judge_model="tier-light")
BRIEF = "TASK-DATA-n1\n## Acceptance check\n`task docs-links` passes.\nTASK-DATA-n1\n"
RUNS = [{"name": "check", "status": "completed", "conclusion": "success", "title": "All green"},
        {"name": "lint", "status": "in_progress", "conclusion": "", "title": ""}]


def git(cwd, *args):
    return subprocess.run(["git", "-C", cwd, *args], check=True, capture_output=True, text=True).stdout.strip()


class Clone:
    """origin with main, and the run's branch checked out from it as clone() does."""

    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.d)
        origin, seed = os.path.join(self.d, "origin.git"), os.path.join(self.d, "seed")
        subprocess.run(["git", "init", "-q", "--bare", "-b", "main", origin], check=True)
        subprocess.run(["git", "init", "-q", "-b", "main", seed], check=True)
        mock.patch.dict(os.environ, {"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@x", "GIT_COMMITTER_NAME": "t",
                                     "GIT_COMMITTER_EMAIL": "t@x", "GIT_CONFIG_GLOBAL": os.devnull,
                                     "GIT_CONFIG_NOSYSTEM": "1"}).start()
        self.addCleanup(mock.patch.stopall)
        self.commit(seed, "base")
        git(seed, "remote", "add", "origin", origin)
        git(seed, "push", "-q", "origin", "main")
        self.seed, self.repo = seed, os.path.join(self.d, "repo")
        subprocess.run(["git", "clone", "-q", origin, self.repo], check=True)
        git(self.repo, "checkout", "-q", "-B", "agent/x", "origin/main")
        mock.patch.object(agent_run, "REPO_DIR", self.repo).start()
        self.env = {"BRANCH": "agent/x", "BASE_REF": "main", "REPOSITORY": "o/r"}
        self.start = agent_run.head()

    def commit(self, cwd, name):
        with open(os.path.join(cwd, name), "w") as f:
            f.write(name)
        git(cwd, "add", name)
        git(cwd, "commit", "-q", "-m", name)


class UncommittedTest(Clone, unittest.TestCase):
    """#1179: a finished implementer whose edits were never committed says so; the factory escalates on it."""

    def edit(self, name="base"):
        with open(os.path.join(self.repo, name), "w") as f:
            f.write("edited")

    def test_an_edited_or_a_new_file_with_no_commit_is_uncommitted_work(self):
        env = {**self.env, "ROLE": "implementer"}
        self.assertFalse(agent_run.uncommitted(env), "a clean clone")
        self.edit("new")
        self.assertTrue(agent_run.uncommitted(env), "a new file")
        os.unlink(os.path.join(self.repo, "new"))
        self.edit()
        self.assertTrue(agent_run.uncommitted(env), "a modified file")
        self.assertFalse(agent_run.uncommitted({**env, "ROLE": "reviewer"}), "another role's scratch files")
        self.commit(self.repo, "work")
        self.edit("work")
        self.assertFalse(agent_run.uncommitted(env), "a branch with a commit has its own reasons")


class CommitsTest(Clone, unittest.TestCase):
    def test_the_agents_own_commits_count(self):
        self.assertEqual(agent_run.commits_since(self.env, self.start), 0)
        self.commit(self.repo, "a")
        self.assertEqual(agent_run.commits_since(self.env, self.start), 1)

    def test_a_rebase_onto_a_newer_base_counts_nothing(self):
        self.commit(self.seed, "upstream")
        git(self.seed, "push", "-q", "origin", "main")
        git(self.repo, "pull", "-q", "--rebase", "origin", "main")
        self.assertEqual(agent_run.commits_since(self.env, self.start), 0)

    def test_a_merge_of_the_base_counts_nothing_but_the_agents_commit_does(self):
        self.commit(self.repo, "a")
        self.commit(self.seed, "upstream")
        git(self.seed, "push", "-q", "origin", "main")
        git(self.repo, "fetch", "-q", "origin")
        git(self.repo, "merge", "-q", "--no-edit", "origin/main")
        self.assertEqual(agent_run.commits_since(self.env, self.start), 1)

    def test_a_commit_on_the_branch_counts_while_another_is_checked_out(self):
        self.commit(self.repo, "a")
        git(self.repo, "checkout", "-q", "origin/main")
        self.assertEqual(agent_run.commits_since(self.env, self.start), 1)

    def test_an_unknown_mark_or_a_hung_git_is_no_answer(self):
        self.assertIsNone(agent_run.commits_since(self.env, "0" * 40))
        with mock.patch("agent_run.subprocess.run", side_effect=subprocess.TimeoutExpired("git", 30)):
            self.assertIsNone(agent_run.commits_since(self.env, self.start))


class Steps:
    def __init__(self, n):
        self.steps, self.ticks = n, 0

    def __call__(self):
        self.ticks += 1


class StallWatchTest(unittest.TestCase):
    def watch(self, steps, commits, state=None):
        state = state or lp.State(start="s")
        path = os.path.join(tempfile.mkdtemp(), "loop.json")
        with mock.patch("agent_run.commits_since", return_value=commits) as since, \
                mock.patch("agent_run.nudge") as nudge:
            tick = agent_run.stall_watch({}, steps, POLICY, state, path, cid="cid")
            try:
                tick()
            finally:
                self.since, self.nudge = since, nudge
        return state, path

    def test_below_the_limit_git_is_not_asked(self):
        steps = Steps(79)
        self.watch(steps, 0)
        self.assertEqual(steps.ticks, 1, "the step log still runs")
        self.since.assert_not_called()

    def test_no_commit_by_the_limit_is_warned_once(self):
        state, path = self.watch(Steps(80), 0)
        self.nudge.assert_called_once()
        self.assertIn("committed nothing", self.nudge.call_args.args[1])
        self.assertTrue(lp.State.load(path, "x").warned)
        self.watch(Steps(90), 0, state)
        self.nudge.assert_not_called()

    def test_still_no_commit_twenty_steps_later_is_a_stall(self):
        state, _ = self.watch(Steps(80), 0)
        with self.assertRaises(agent_run.Stalled):
            self.watch(Steps(80 + lp.STALL_GRACE_STEPS), 0, state)

    def test_a_commit_after_the_warning_spends_the_rule(self):
        state, _ = self.watch(Steps(80), 0)
        state, _ = self.watch(Steps(95), 1, state)
        self.assertTrue(state.committed)

    def test_a_commit_spends_the_rule_for_the_rest_of_the_run(self):
        state, path = self.watch(Steps(80), 1)
        self.assertTrue(state.committed)
        self.assertTrue(lp.State.load(path, "x").committed)
        self.watch(Steps(400), 0, state)
        self.since.assert_not_called()

    def test_git_that_cannot_tell_is_never_a_stall(self):
        state, _ = self.watch(Steps(80), None)
        self.assertFalse(state.committed)


class CheckRunsTest(unittest.TestCase):
    def gh(self, script):
        """A gh on PATH that records its arguments and runs script."""
        self.dir = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.dir)
        with open(os.path.join(self.dir, "gh"), "w") as f:
            f.write('#!/bin/sh\necho "$*" > "$(dirname "$0")/args"\n' + script)
        os.chmod(os.path.join(self.dir, "gh"), 0o755)
        mock.patch.dict(os.environ, {"PATH": self.dir + os.pathsep + os.environ["PATH"]}).start()
        self.addCleanup(mock.patch.stopall)

    def test_reads_name_status_conclusion_title_and_details_url(self):
        api = {"check_runs": [{"name": "check", "status": "completed", "conclusion": "failure",
                               "output": {"title": "2 errors", "summary": "long"}}]}
        self.gh("echo '%s'" % json.dumps(api))
        self.assertEqual(agent_run.check_runs({"REPOSITORY": "o/r"}, "abc"),
                         [{"name": "check", "status": "completed", "conclusion": "failure", "title": "2 errors",
                           "details_url": ""}])
        with open(os.path.join(self.dir, "args")) as f:
            self.assertEqual(f.read().strip(), "api repos/o/r/commits/abc/check-runs?per_page=100")

    def test_an_unknown_head_is_none(self):
        self.gh("echo 'No commit found for SHA' >&2; exit 1")
        self.assertIsNone(agent_run.check_runs({"REPOSITORY": "o/r"}, "abc"))

    def test_waits_for_pending_checks_then_stops_waiting(self):
        clock, slept = [0.0], []
        pending, done = [dict(RUNS[1])], [dict(RUNS[1], status="completed", conclusion="success")]

        def sleep(s):
            slept.append(s)
            clock[0] += s

        for answers, want, waited in (([pending, done], done, [30]),
                                       ([pending] * 20, pending, [30] * 10),
                                       ([[]] * 20, [], [30] * 2)):
            with self.subTest(want=want, waited=len(waited)):
                clock[0], slept[:] = 0.0, []
                with mock.patch("agent_run.check_runs", side_effect=answers):
                    self.assertEqual(agent_run.wait_checks({}, "abc", clock=lambda: clock[0], sleep=sleep), want)
                self.assertEqual(slept, waited)


class EvidenceTest(Clone, unittest.TestCase):
    def test_the_diff_against_the_base_and_the_heads_checks(self):
        self.commit(self.repo, "docs.md")
        sha = agent_run.head()
        with mock.patch("agent_run.wait_checks", return_value=RUNS[:1]) as checks:
            text, offered = agent_run.evidence(self.env, BRIEF)
        checks.assert_called_once_with(self.env, sha)
        self.assertEqual(offered, {"acceptance", "diff", "check:check", "file:docs.md"})
        self.assertIn("`task docs-links` passes.", text)
        self.assertIn("+docs.md", text)
        self.assertIn("CHECKS' OUTPUT on " + sha, text)


    def test_a_repository_without_workflows_is_said_so(self):
        self.commit(self.repo, "docs.md")
        with mock.patch("agent_run.wait_checks", return_value=[]):
            self.assertIn("the repository has no workflow", agent_run.evidence(self.env, BRIEF)[0])
            os.makedirs(os.path.join(self.repo, ".github/workflows"))
            self.commit(self.repo, ".github/workflows/ci.yaml")
            self.assertNotIn("the repository has no workflow", agent_run.evidence(self.env, BRIEF)[0])
        self.assertFalse(agent_run.no_workflows(""), "an unknown head claims nothing")


class PathFactsTest(Clone, unittest.TestCase):
    def test_a_named_path_is_checked_at_the_head(self):
        os.makedirs(os.path.join(self.repo, "docs"))
        self.commit(self.repo, "docs/here.md")
        got = agent_run.path_facts("Link to docs/missing.md; it must not be created.\nUpdate docs/here.md.", agent_run.head())
        self.assertEqual(got, [("docs/missing.md", "unmakeable", False), ("docs/here.md", "required", True)])
        self.assertEqual(agent_run.path_facts("x docs/missing.md", ""), [])


class FakeLLM(http.server.BaseHTTPRequestHandler):
    """The identity proxy's chat completions route as the judge's call reaches it."""
    requests, status, content, usage = [], 200, "", None

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["content-length"])))
        FakeLLM.requests.append((self.path, dict(self.headers), body))
        reply = {"model": "glm-5.3-flash", "choices": [{"message": {"role": "assistant", "content": FakeLLM.content}}]}
        if FakeLLM.usage is not None:
            reply["usage"] = FakeLLM.usage
        out = json.dumps(reply).encode()
        self.send_response(FakeLLM.status)
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def log_message(self, *args):
        pass


class FakeProxy:
    def setUp(self):
        FakeLLM.requests, FakeLLM.status, FakeLLM.content, FakeLLM.usage = [], 200, '{"verdict": "met"}', None
        server = http.server.HTTPServer(("127.0.0.1", 0), FakeLLM)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        self.url = "http://127.0.0.1:%d" % server.server_port


class AskJudgeTest(FakeProxy, unittest.TestCase):
    def test_a_fresh_context_with_no_tools_on_the_proxys_judge_path(self):
        answer = agent_run.ask_judge({"LLM_BASE_URL": self.url + "/v1"}, "tier-light", "evidence")
        self.assertEqual(answer, ('{"verdict": "met"}', "glm-5.3-flash"))
        [(path, headers, body)] = FakeLLM.requests
        self.assertEqual(path, "/judge/v1/chat/completions", "the proxy pins the judge's alias there (P4)")
        self.assertEqual(headers["Authorization"], "Bearer " + agent_run.PLACEHOLDER_KEY)
        self.assertEqual(body["model"], "tier-light")
        self.assertEqual([m["role"] for m in body["messages"]], ["system", "user"])
        self.assertEqual(body["messages"][1]["content"], "evidence")
        self.assertEqual(body["reasoning_effort"], "low")
        self.assertNotIn("tools", body)
        self.assertNotIn("temperature", body)

    def test_judge_base_url_goes_direct_with_judge_model_and_the_agents_key(self):
        with tempfile.NamedTemporaryFile("w") as key:
            key.write("sk-real\n")
            key.flush()
            env = {"LLM_BASE_URL": "http://127.0.0.1:1/v1", "JUDGE_BASE_URL": self.url + "/v1/", "JUDGE_MODEL": "glm-5.3",
                   "LLM_API_KEY_FILE": key.name}
            answer = agent_run.ask_judge(env, "tier-light", "evidence")
        self.assertEqual(answer, ('{"verdict": "met"}', "glm-5.3-flash"))
        [(path, headers, body)] = FakeLLM.requests
        self.assertEqual(path, "/v1/chat/completions")
        self.assertEqual(headers["Authorization"], "Bearer sk-real")
        self.assertEqual(body["model"], "glm-5.3", "JUDGE_MODEL, not the loop's alias")

    def test_judge_api_key_file_is_the_judges_own_bearer(self):
        # The run-controller's gateway mode: the judge's alias has its own audience, so its own token,
        # read at the judge's call; the run's own calls keep LLM_API_KEY_FILE's.
        with tempfile.TemporaryDirectory() as d:
            run_key, judge_key = os.path.join(d, "token"), os.path.join(d, "judge-token")
            for path, value in ((run_key, "run-token\n"), (judge_key, "judge-token-1\n")):
                with open(path, "w") as f:
                    f.write(value)
            env = {"JUDGE_BASE_URL": self.url + "/m/tier-light/v1", "JUDGE_MODEL": "tier-light",
                   "LLM_API_KEY_FILE": run_key, "JUDGE_API_KEY_FILE": judge_key}
            self.assertIsNotNone(agent_run.ask_judge(env, "tier-light", "evidence"))
            with open(judge_key, "w") as f:  # read at each call, never cached
                f.write("judge-token-2")
            self.assertIsNotNone(agent_run.ask_judge(env, "tier-light", "evidence"))
            self.assertEqual(agent_run._api_key(env), "run-token", "the run's own calls keep LLM_API_KEY_FILE")
        self.assertEqual([h["Authorization"] for _, h, _ in FakeLLM.requests], ["Bearer judge-token-1", "Bearer judge-token-2"])
        self.assertEqual(FakeLLM.requests[0][0], "/m/tier-light/v1/chat/completions")

    def test_the_judges_tokens_add_up_over_a_run(self):
        env, used = {"LLM_BASE_URL": self.url + "/v1"}, {}
        FakeLLM.usage = {"prompt_tokens": 9000, "completion_tokens": 200, "prompt_tokens_details": {"cached_tokens": 1000}}
        agent_run.ask_judge(env, "tier-light", "evidence", used)
        FakeLLM.content = ""  # an empty answer was paid for too
        FakeLLM.usage = {"prompt_tokens": 1000, "completion_tokens": 50}
        agent_run.ask_judge(env, "tier-light", "evidence", used)
        want = {"model": "glm-5.3-flash", "inputTokens": 10000, "cachedTokens": 1000, "outputTokens": 250}
        self.assertEqual(used, want)
        for usage in (None, "many", {"prompt_tokens": None}, {"prompt_tokens": -5, "completion_tokens": True}):
            with self.subTest(usage=usage):  # an endpoint that reports none, or nonsense: nothing is added
                FakeLLM.usage = usage
                self.assertIsNotNone(agent_run.ask_judge(env, "tier-light", "evidence", used))
                self.assertEqual(used, want)

    def test_judge_base_url_without_judge_model_is_no_answer(self):
        with mock.patch("sys.stderr", new=io.StringIO()) as err:
            self.assertIsNone(agent_run.ask_judge({"JUDGE_BASE_URL": self.url + "/v1"}, "tier-light", "e"))
        self.assertIn("without JUDGE_MODEL", err.getvalue())
        self.assertEqual(FakeLLM.requests, [])

    def test_a_refused_or_missing_judge_path_is_no_answer(self):
        # 403: JUDGE_MODEL none, or outside the profile. 404: a proxy before P4. 429: the run's budget.
        for status in (403, 404, 429):
            with self.subTest(status=status):
                FakeLLM.status = status
                with mock.patch("sys.stderr", new=io.StringIO()) as err:
                    self.assertIsNone(agent_run.ask_judge({"LLM_BASE_URL": self.url + "/v1/"}, "tier-light", "e"))
                self.assertIn("agent-run judge unavailable: HTTP Error %d" % status, err.getvalue())

    def test_no_proxy_or_no_v1_is_no_answer(self):
        with mock.patch("sys.stderr", new=io.StringIO()):
            self.assertIsNone(agent_run.ask_judge({"LLM_BASE_URL": "http://127.0.0.1:1/v1"}, "tier-light", "e"))
        with mock.patch("sys.stderr", new=io.StringIO()) as err:
            self.assertIsNone(agent_run.ask_judge({"LLM_BASE_URL": self.url + "/api"}, "tier-light", "e"))
        self.assertIn("has no /v1", err.getvalue())
        self.assertEqual(FakeLLM.requests, [], "nothing is sent beside /api")


class AskJudgeFailuresTest(FakeProxy, unittest.TestCase):
    def ask(self, env):
        with mock.patch("sys.stderr", new=io.StringIO()) as err:
            return agent_run.ask_judge(env, "tier-light", "e"), err.getvalue()

    def test_a_content_list_part_without_string_text_is_skipped_not_a_crash(self):
        FakeLLM.content = [{"type": "text", "text": 5}, {"type": "text", "text": '{"verdict": "met"}'}, 7, {"type": "image"}]
        answer, _ = self.ask({"LLM_BASE_URL": self.url + "/v1"})
        self.assertEqual(answer, ('{"verdict": "met"}', "glm-5.3-flash"))
        FakeLLM.content = [{"type": "text", "text": None}]
        self.assertEqual(self.ask({"LLM_BASE_URL": self.url + "/v1"})[0], ("", "glm-5.3-flash"))

    def test_a_truncated_response_is_no_answer(self):
        with mock.patch("http.client.HTTPResponse.read", side_effect=http.client.IncompleteRead(b"x")):
            answer, err = self.ask({"LLM_BASE_URL": self.url + "/v1"})
        self.assertIsNone(answer)
        self.assertIn("judge unavailable", err)

    def test_an_unreadable_key_file_is_no_answer(self):
        answer, err = self.ask({"LLM_BASE_URL": self.url + "/v1", "LLM_API_KEY_FILE": "/nonexistent/key"})
        self.assertIsNone(answer)
        self.assertIn("judge unavailable", err)
        self.assertEqual(FakeLLM.requests, [])

    def test_a_redirect_is_no_answer_and_is_not_followed(self):
        FakeLLM.status = 302
        answer, err = self.ask({"LLM_BASE_URL": self.url + "/v1"})
        self.assertIsNone(answer)
        self.assertIn("HTTP Error 302", err)
        self.assertEqual(len(FakeLLM.requests), 1)

    def test_a_host_only_base_is_no_answer(self):
        for base in ("http://v1", "http://127.0.0.1:1/api?x=/v1"):
            with self.subTest(base=base):
                answer, _ = self.ask({"LLM_BASE_URL": base})
                self.assertIsNone(answer)
        self.assertEqual(FakeLLM.requests, [])


class ContinueTest(unittest.TestCase):
    def test_the_message_is_a_send_message_request_the_sdk_accepts(self):
        from openhands.agent_server.models import SendMessageRequest
        calls = []
        with mock.patch("agent_run.http", side_effect=lambda *a, **k: calls.append(a) or {}):
            agent_run.continue_conversation("cid", "go on")
        method, path, body = calls[0]
        self.assertEqual((method, path), ("POST", "/api/conversations/cid/events"))
        req = SendMessageRequest.model_validate(body)
        self.assertTrue(req.run)
        self.assertEqual(req.content[0].text, "go on")


class LoopForTest(unittest.TestCase):
    def loop_for(self, env):
        with mock.patch("sys.stderr", new=io.StringIO()) as err:
            return agent_run.loop_for(env), err.getvalue()

    def test_unset_is_todays_run(self):
        self.assertEqual(self.loop_for({"ROLE": "implementer"}), (None, ""))

    def test_set_on_an_implementer_switches_it_on(self):
        self.assertEqual(self.loop_for({"ROLE": "implementer", "AGENT_LOOP": "{}"}), (POLICY, ""))

    def test_another_role_or_a_malformed_value_leaves_it_off_and_says_why(self):
        policy, err = self.loop_for({"ROLE": "reviewer", "AGENT_LOOP": "{}"})
        self.assertIsNone(policy)
        self.assertIn("loop policy off: the reviewer role has none", err)
        policy, err = self.loop_for({"ROLE": "implementer", "AGENT_LOOP": '{"stallSteps": 0}'})
        self.assertIsNone(policy)
        self.assertIn("loop policy off: AGENT_LOOP stallSteps must be", err)


class DriveTest(unittest.TestCase):
    """drive() over a scripted conversation: each poll is one finish, each judge call one answer."""

    def drive(self, polls, answers, policy=POLICY, commits=1, offered=None, notes=None, env=None):
        self.sent, self.interrupted, state = [], [], lp.State(start="s")
        path = os.path.join(tempfile.mkdtemp(), "loop.json")

        def http(method, path_, body=None, timeout=30):
            if path_.endswith("/interrupt"):
                self.interrupted.append(path_)
            return {"execution_status": "idle"}

        polls = iter(polls)

        def poll(cid, on_tick=None):
            p = next(polls)
            if p == "stall":
                raise agent_run.Stalled()
            return p

        with mock.patch("agent_run.poll", side_effect=poll), mock.patch("agent_run.http", side_effect=http), \
                mock.patch("agent_run.evidence", return_value=("e", offered or {"diff"})), \
                mock.patch("agent_run.ask_judge", side_effect=answers), \
                mock.patch("agent_run.commits_since", return_value=commits), mock.patch("agent_run.head", return_value="h"), \
                mock.patch("agent_run.continue_conversation", side_effect=lambda cid, text: self.sent.append(text)), \
                mock.patch("sys.stdout", new=io.StringIO()) as out:
            result = agent_run.drive(env or {}, "cid", Steps(0), policy, state, "task", path, notes)
        self.out = out.getvalue()
        return result, state

    def drive_raw(self, polls, answers=(), send=None, interrupt=None, evidence=None, commits=None):
        """drive() where evidence, the judge, git or a POST may raise."""
        polls = iter(polls)

        def poll(cid, on_tick=None):
            p = next(polls)
            if p == "stall":
                raise agent_run.Stalled()
            return p

        def http_(method, path_, body=None, timeout=30):
            if interrupt and path_.endswith("/interrupt"):
                raise interrupt
            return {"execution_status": "idle"}

        def cont(cid, text):
            if send:
                raise send

        ev = {"side_effect": evidence} if evidence else {"return_value": ("e", {"diff"})}
        cs = {"side_effect": commits} if commits else {"return_value": 1}
        with mock.patch("agent_run.poll", side_effect=poll), mock.patch("agent_run.http", side_effect=http_), \
                mock.patch("agent_run.continue_conversation", side_effect=cont), mock.patch("agent_run.head", return_value="h"), \
                mock.patch("agent_run.evidence", **ev), mock.patch("agent_run.commits_since", **cs), \
                mock.patch("agent_run.ask_judge", side_effect=answers), mock.patch("sys.stdout", new=io.StringIO()):
            return agent_run.drive({}, "cid", Steps(0), POLICY, lp.State(start="s", sent=1), "task",
                                   os.path.join(tempfile.mkdtemp(), "loop.json"))

    def answer(self, verdict, reason="r"):
        return json.dumps({"verdict": verdict, "reason": reason, "evidence": ["diff"]}), "glm-5.3-flash"

    def test_met_at_the_first_finish_is_todays_finish(self):
        self.assertEqual(self.drive([0], [self.answer("met")])[0], (0, None, ""))
        self.assertIn("agent-run judge 1: met by glm-5.3-flash, evidence diff: r", self.out)

    def test_drill_e_met_on_a_failing_check_is_overridden_and_logged(self):
        # gcp-0, 2026-10-27: the judge said met with check:validate failing ("the drill's intended outcome").
        offered = lp.Offered(["diff", "check:validate"])
        offered.failing = ("check:validate",)
        met = json.dumps({"verdict": "met", "reason": "check:validate failing is the drill's intended outcome",
                          "evidence": ["check:validate"]}), "glm-5.3"
        result, state = self.drive([0, 0], [met, met], offered=offered, policy=lp.Policy(80, 1, "tier-light"))
        self.assertEqual(result[:2], (1, "not_met"))
        self.assertEqual(state.sent, 1)
        self.assertIn("override met -> not_yet, failing check:validate", self.out)
        self.assertIn("check:validate", self.sent[0])

    def test_every_judge_verdict_reaches_the_room_after_the_override(self):
        offered = lp.Offered(["diff", "check:validate"])
        offered.failing = ("check:validate",)
        met = json.dumps({"verdict": "met", "reason": "intended", "evidence": ["check:validate"]}), "glm-5.3"
        posted = []

        class Notes:
            def judge(self, kind, reason, evidence, used):
                posted.append((kind, evidence))

        self.drive([0, 0], [met, self.answer("met")], offered=offered, notes=Notes(), policy=lp.Policy(80, 1, "tier-light"))
        self.assertEqual(posted, [("not_yet", ("check:validate",)), ("not_yet", ("diff",))])
        posted.clear()
        self.drive([0], [self.answer("met")], notes=Notes())  # no failing check: met stands, and is posted
        self.assertEqual(posted, [("met", ("diff",))])

    def test_each_verdict_reports_the_judges_tokens_so_far(self):
        posted = []

        class Notes:
            def judge(self, kind, reason, evidence, used):
                posted.append((kind, dict(used)))

        answers = iter([self.answer("not_yet", "lint fails"), self.answer("met")])

        def ask(env, model, message, used):
            used["inputTokens"] = used.get("inputTokens", 0) + 9000
            return next(answers)

        self.drive([0, 0], ask, notes=Notes())
        self.assertEqual(posted, [("not_yet", {"inputTokens": 9000}), ("met", {"inputTokens": 18000})])

    def test_a_resumed_run_goes_on_counting_the_judges_tokens(self):
        # The pod that resumes a suspended run posts under the same run id, and the last total posted is the one charged.
        posted, path = [], os.path.join(tempfile.mkdtemp(), "loop.json")
        notes = mock.Mock(judge=lambda kind, reason, evidence, used: posted.append(used["inputTokens"]))
        tokens = iter([90_000, 20_000])

        def ask(env, model, message, used):
            agent_run.add_judge_usage(used, {"model": "m", "usage": {"prompt_tokens": next(tokens), "completion_tokens": 1}})
            return self.answer("not_yet", "lint fails")

        class Suspended(BaseException):
            pass

        for resumed in (False, True):
            state = lp.State.load(path, "s", resumed=resumed)
            with mock.patch("agent_run.poll", return_value=0), mock.patch("agent_run.evidence", return_value=("e", {"diff"})), \
                    mock.patch("agent_run.ask_judge", side_effect=ask), mock.patch("agent_run.commits_since", return_value=1), \
                    mock.patch("agent_run.head", return_value="h"), mock.patch("sys.stdout", new=io.StringIO()), \
                    mock.patch("agent_run.continue_conversation", side_effect=Suspended), self.assertRaises(Suspended):
                agent_run.drive({}, "cid", Steps(0), POLICY, state, "task", path, notes)
        self.assertEqual(posted, [90_000, 110_000])

    def test_no_verdict_with_a_known_failing_check_is_not_met(self):
        # The run must not end 0 on a failing check just because the judge gave no answer or its round failed.
        offered = lp.Offered(["diff", "check:validate"])
        offered.failing = ("check:validate",)
        for name, answers in (("no answer", [None]), ("the judge call raised", TypeError("boom"))):
            with self.subTest(name), mock.patch("sys.stderr", new=io.StringIO()):
                result, _ = self.drive([0], answers, offered=offered)
                self.assertEqual(result[:2], (1, "not_met"))
                self.assertIn("check:validate", result[2])
        # evidence read nothing failing: today's end
        with mock.patch("sys.stderr", new=io.StringIO()):
            self.assertEqual(self.drive([0], [None])[0], (0, None, ""))
            self.assertEqual(self.drive([0], TypeError("boom"))[0], (0, None, ""))

    def test_not_yet_continues_in_the_same_conversation_then_met(self):
        result, state = self.drive([0, 0], [self.answer("not_yet", "lint fails"), self.answer("met")])
        self.assertEqual(result, (0, None, ""))
        [text] = self.sent
        self.assertIn("\nlint fails\n", text)
        self.assertEqual((state.sent, state.mark), (1, "h"))

    def test_impossible_and_spent_continuations_exit_1_with_their_reason(self):
        self.assertEqual(self.drive([0], [self.answer("impossible", "needs a cluster")])[0], (1, "judge_impossible", "needs a cluster"))
        result, _ = self.drive([0, 0, 0], [self.answer("not_yet", "x")] * 3)
        self.assertEqual(result, (1, "not_met", "x"))

    def test_room_26jhssij_the_same_not_yet_after_two_commitless_rounds_on_a_settled_head_ends_judge_impossible(self):
        settled = lp.Offered(["diff", "check:ci"])  # pushed, a check run, nothing failing, pending or missing
        settled.runs = ({"name": "ci", "status": "completed", "conclusion": "success"},)
        policy = lp.Policy(80, 5, "tier-light")
        result, state = self.drive([0, 0, 0], [self.answer("not_yet", "run the validator")] * 3, policy=policy,
                                   commits=0, offered=settled)
        self.assertEqual(result[:2], (1, "judge_impossible"))
        self.assertIn("run the validator", result[2])
        self.assertEqual(state.sent, 2)
        # a reason that changes is a fixable not_yet: the run ends stalled and steps up
        answers = [self.answer("not_yet", r) for r in ("add a test", "run the validator", "add a test")]
        result, _ = self.drive([0, 0, 0], answers, policy=policy, commits=0, offered=settled)
        self.assertEqual(result[:2], (1, "stalled"))

    def test_settled_needs_a_pushed_head_with_check_runs_none_failing_or_pending_and_no_path_missing(self):
        run = ({"name": "ci", "status": "completed", "conclusion": "success"},)

        def offered(**kw):
            o = lp.Offered(["diff"])
            o.runs = run
            for k, v in kw.items():
                setattr(o, k, v)
            return o

        cases = [
            ("a pushed head with a green check run", offered(), True),
            ("no check runs at all", offered(runs=()), False),
            ("unpushed", offered(unpushed=True), False),
            ("a failing check", offered(failing=("check:ci",)), False),
            ("a pending check", offered(pending=("check:ci",)), False),
            ("a missing path", offered(missing=("path:a",)), False),
            ("an unmakeable path", offered(unmakeable=("path:a",)), False),
            ("unreadable evidence", {"diff"}, False),
        ]
        for name, o, want in cases:
            with self.subTest(name):
                self.assertEqual(agent_run.settled(o), want)

    def test_a_failing_check_keeps_the_continuations_going(self):
        failing = lp.Offered(["diff", "check:ci"])
        failing.failing = ("check:ci",)
        result, _ = self.drive([0, 0, 0], [self.answer("not_yet", "ci fails")] * 3, commits=0, offered=failing)
        self.assertEqual(result[:2], (1, "stalled"))

    def test_clean_zero_commit_ends_no_change_with_exit_0(self):
        with mock.patch("agent_run.clean_no_change", return_value=True):
            result, state = self.drive([0, 0], [self.answer("not_yet", "nothing changed")] * 2, commits=0)
        self.assertEqual(result[:2], (0, "no_change"))
        self.assertEqual(state.sent, 1)

    def test_a_stall_interrupts_the_agent_and_asks_no_judge(self):
        with mock.patch("agent_run.checkpoint", return_value="pushed a checkpoint commit") as cp:
            result, _ = self.drive(["stall"], [], env={"ROLE": "implementer"})
        self.assertEqual(result, (1, "stalled", "no commit after 100 steps"))
        self.assertEqual(self.interrupted, ["/api/conversations/cid/interrupt"])
        cp.assert_called_once()

    def test_an_error_a_stuck_agent_or_no_judge_end_as_today(self):
        self.assertEqual(self.drive([1], [])[0], (1, None, ""))
        self.assertEqual(self.drive([0], [], policy=lp.Policy(80, 2, None))[0], (0, None, ""))
        self.assertEqual(self.drive([0], [None])[0], (0, None, ""))

    def test_an_unwritable_state_does_not_fail_the_run(self):
        with mock.patch.object(lp.State, "save", side_effect=OSError("read-only file system")), \
                mock.patch("sys.stderr", new=io.StringIO()):
            result, state = self.drive([0, 0], [self.answer("not_yet"), self.answer("met")])
        self.assertEqual((result, state.sent), ((0, None, ""), 1))

    def test_any_failure_in_the_judge_round_is_todays_end(self):
        boom = TypeError("x")
        with mock.patch("sys.stderr", new=io.StringIO()):
            for name, kw in (("evidence", {"evidence": boom}), ("ask_judge", {"answers": boom}), ("commits_since", {"commits": boom})):
                with self.subTest(name=name):
                    self.assertEqual(self.drive_raw([0], **kw), (0, None, ""))

    def test_a_failed_continuation_is_not_met(self):
        # an HTTPError, a 429 from SDK 1.56 (message saved, no run started) or a dropped connection
        for exc in (urllib.error.HTTPError("u", 429, "full", {}, None), OSError("reset"), http.client.BadStatusLine("x")):
            with self.subTest(exc=type(exc).__name__), mock.patch("sys.stderr", new=io.StringIO()):
                result = self.drive_raw([0], [self.answer("not_yet", "lint fails")], send=exc)
                self.assertEqual(result, (1, "not_met", "lint fails"))

    def test_an_interrupt_that_raises_an_http_exception_still_ends_stalled(self):
        with mock.patch("sys.stderr", new=io.StringIO()):
            result = self.drive_raw(["stall"], interrupt=http.client.BadStatusLine("x"))
        self.assertEqual(result, (1, "stalled", "no commit after 100 steps"))

    def test_a_malformed_base_is_no_judge_answer(self):
        with mock.patch("sys.stderr", new=io.StringIO()):
            self.assertIsNone(agent_run.ask_judge({"LLM_BASE_URL": "http://[bad/v1"}, "m", "msg"))

    def test_the_state_is_saved_for_a_resumed_pod(self):
        _, state = self.drive([0, 0], [self.answer("not_yet"), self.answer("met")])
        self.assertEqual(state.sent, 1)


class ContinuationBoxTest(unittest.TestCase):
    """A continuation is boxed in time (gcp-0, 2026-10-29, task xlcx2775): the judge said not_yet on a failing
    check:validate whose log the sandbox could not fetch, and continuation 1 of 2 ran 36 minutes with no commit
    and no finish, into the run's wall clock, which escalated as `deadline`."""

    def drive(self, polls, answers, commits=0, deadline=45 * 60, state=None, hold=None, settled="paused", unpushed=0):
        self.now, self.sent, self.interrupted, self.gets = [0.0], [], [], []
        state = state or lp.State(start="s", committed=True)
        polls = iter(polls)

        def poll(cid, on_tick=None):
            p = next(polls)
            if p == "forever":  # the conversation never finishes: only a tick can end it
                while True:
                    self.now[0] += agent_run.POLL_INTERVAL_S
                    on_tick()
            return p

        def http(method, path_, body=None, timeout=30):
            if path_.endswith("/interrupt"):
                self.interrupted.append(self.now[0])
                return {}
            self.gets.append(self.now[0])  # the settle after the interrupt
            return {"execution_status": settled}

        def sleep(s):
            self.now[0] += s

        with mock.patch("agent_run.poll", side_effect=poll), mock.patch("agent_run.http", side_effect=http), \
                mock.patch("agent_run.evidence", return_value=("e", {"diff"})), \
                mock.patch("agent_run.ask_judge", side_effect=answers), \
                mock.patch("agent_run.commits_since", return_value=commits), mock.patch("agent_run.head", return_value="h"), \
                mock.patch("agent_run.unpushed", return_value=unpushed), \
                mock.patch("agent_run.continue_conversation", side_effect=lambda cid, text: self.sent.append(text)), \
                mock.patch("sys.stdout", new=io.StringIO()):
            return agent_run.drive({}, "cid", Steps(0), POLICY, state, "task",
                                   os.path.join(tempfile.mkdtemp(), "loop.json"), hold=hold,
                                   deadline=deadline, clock=lambda: self.now[0], sleep=sleep)

    def answer(self, verdict, reason="check:validate failed"):
        return json.dumps({"verdict": verdict, "reason": reason, "evidence": ["diff"]}), "glm-5.3-flash"

    def test_drill_xlcx2775_a_commitless_continuation_ends_stalled_at_its_box(self):
        result = self.drive([0, "forever"], [self.answer("not_yet")])
        self.assertEqual(result, (1, "stalled", "continuation 1 of 2 added no commit in 15 minutes"))
        [at] = self.interrupted
        self.assertLessEqual(at, agent_run.CONTINUATION_S + agent_run.POLL_INTERVAL_S)
        [text] = self.sent
        self.assertIn("You have 15 minutes for this continuation", text)
        self.assertIn("cannot see or fix from the sandbox", text)

    def test_a_continuation_that_committed_but_never_finished_ends_not_met(self):
        result = self.drive([0, "forever"], [self.answer("not_yet")], commits=1)
        self.assertEqual(result, (1, "not_met",
                                  "continuation 1 of 2 did not finish within 15 minutes (its commits are pushed); it was sent for: "
                                  "check:validate failed"))

    def test_the_box_never_runs_into_the_runs_deadline(self):
        # 10 minutes left: the box is what is left less the margin the end needs.
        result = self.drive([0, "forever"], [self.answer("not_yet")], deadline=10 * 60)
        self.assertEqual(result[:2], (1, "stalled"))
        [at] = self.interrupted
        self.assertLessEqual(at, 10 * 60 - agent_run.CONTINUATION_MARGIN_S + agent_run.POLL_INTERVAL_S)
        self.assertIn("You have 7 minutes for this continuation", self.sent[0])

    def test_too_little_time_left_sends_no_continuation(self):
        result = self.drive([0], [self.answer("not_yet")], deadline=agent_run.CONTINUATION_MARGIN_S + 60)
        self.assertEqual(result, (1, "not_met", "check:validate failed; too little of the run's time was left for a continuation"))
        self.assertEqual(self.sent, [])

    def test_a_continuation_that_finishes_inside_its_box_is_judged_as_before(self):
        self.assertEqual(self.drive([0, 0], [self.answer("not_yet"), self.answer("met")]), (0, None, ""))

    def test_review_1_a_slow_hold_shrinks_the_box_so_it_never_overruns_the_deadline(self):
        # The contract hold can take minutes (the toolchain, then the contract): the box is what is left after it.
        def hold():
            self.now[0] += 10 * 60
            return {"result": "red", "failing": ["t::a"]}
        result = self.drive([0, "forever"], [], deadline=20 * 60, hold=hold)
        self.assertEqual(result[:2], (1, "stalled"))
        [at] = self.interrupted
        self.assertLessEqual(at, 20 * 60 - agent_run.CONTINUATION_MARGIN_S + agent_run.POLL_INTERVAL_S)
        self.assertIn("You have 7 minutes for this continuation", self.sent[0])

    def test_review_1_the_box_is_clamped_to_the_deadline(self):
        # A backstop: whatever the caller computed, the box ends CONTINUATION_MARGIN_S before the deadline.
        with mock.patch("agent_run.box_for", return_value=agent_run.CONTINUATION_S):
            self.drive([0, "forever"], [self.answer("not_yet")], deadline=10 * 60)
        [at] = self.interrupted
        self.assertLessEqual(at, 10 * 60 - agent_run.CONTINUATION_MARGIN_S + agent_run.POLL_INTERVAL_S)

    def test_review_3_the_interrupt_waits_for_the_conversation_to_settle(self):
        self.drive([0, "forever"], [self.answer("not_yet")], settled="running")
        [at] = self.interrupted
        self.assertTrue(self.gets, "the conversation is read after the interrupt")
        self.assertGreaterEqual(self.gets[-1] - at, agent_run.SETTLE_S - agent_run.SETTLE_POLL_S)
        self.assertLessEqual(self.gets[-1] - at, agent_run.SETTLE_S)
        self.drive([0, "forever"], [self.answer("not_yet")], settled="paused")
        self.assertEqual(len(self.gets), 1, "a paused conversation has settled")

    def test_review_3_unpushed_commits_are_named(self):
        result = self.drive([0, "forever"], [self.answer("not_yet")], commits=2, unpushed=1)
        self.assertIn("(1 of its commits is not pushed)", result[2])
        result = self.drive([0, "forever"], [self.answer("not_yet")], commits=2, unpushed=None)
        self.assertIn("(whether its commits are pushed is unknown)", result[2])

    def test_no_deadline_still_boxes_a_continuation(self):
        result = self.drive([0, "forever"], [self.answer("not_yet")], deadline=None)
        self.assertEqual(result, (1, "stalled", "continuation 1 of 2 added no commit in 15 minutes"))


class PollOrderTest(unittest.TestCase):
    """Review 2: a finish read on the poll that crosses the box is a finish, never a spent box."""

    def test_a_terminal_status_wins_over_the_ticks_raise(self):
        ticks = []

        def tick():
            ticks.append(1)
            raise agent_run.BoxSpent()

        statuses = iter(["running", "finished"])
        with mock.patch("agent_run.http", side_effect=lambda *a, **k: {"execution_status": next(statuses)}), \
                mock.patch("agent_run.time.sleep"), mock.patch("sys.stderr", new=io.StringIO()):
            with self.assertRaises(agent_run.BoxSpent):
                agent_run.poll("cid", on_tick=tick)  # a running read ticks, and the spent box ends it
            statuses = iter(["finished"])
            self.assertEqual(agent_run.poll("cid", on_tick=tick), 0)
        self.assertEqual(len(ticks), 2, "the finished poll still ticks: the step log reads it")


class FakeBridge(http.server.BaseHTTPRequestHandler):
    bodies = []

    def do_POST(self):
        FakeBridge.bodies.append((self.headers.get("Content-Type"), self.rfile.read(int(self.headers.get("Content-Length", 0)))))
        body = b'{"events": 1, "unmirrored": 0, "sealed": false}'
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


class FinalReadTest(unittest.TestCase):
    def test_the_end_reason_rides_on_the_final_read(self):
        FakeBridge.bodies = []
        server = http.server.HTTPServer(("127.0.0.1", 0), FakeBridge)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        env = {"BRIDGE_URL": "http://127.0.0.1:%d" % server.server_port}
        agent_run.final_read(env, end="stalled")
        agent_run.final_read(env)
        self.assertEqual(FakeBridge.bodies[0], ("application/json", b'{"endReason": "stalled"}'))
        self.assertEqual(FakeBridge.bodies[1][1], b"", "with no end, the request is today's")


class FinalNoteTest(unittest.TestCase):
    def notes(self, answers):
        notes = agent_run.ProgressNotes("http://unused", "implementer", clock=lambda: 1000.0)
        notes.sent, notes.last = agent_run.MAX_NOTES, 990.0
        sent = []
        with mock.patch.object(notes, "send", side_effect=lambda text: sent.append(text) or answers.pop(0)):
            slept = []
            notes.final("the run ended stalled: " + "x" * 400, sleep=slept.append)
        return sent, slept

    def test_posted_past_the_cap_after_the_brokers_minute(self):
        sent, slept = self.notes([True])
        self.assertEqual(slept, [50.0])
        self.assertTrue(sent[0].startswith("Harness (implementer): the run ended stalled: xxx"))
        self.assertEqual(len(sent[0]), 280)

    def test_a_rate_limited_note_is_tried_once_more(self):
        sent, slept = self.notes([False, True])
        self.assertEqual(len(sent), 2)
        self.assertEqual(slept, [50.0, 60.0])


class MainLoopTest(unittest.TestCase):
    """main() with AGENT_LOOP: the start is read before the conversation runs, drive replaces poll,
    and the end reason reaches the note and the final read."""

    def main(self, env_extra, drive_result=(1, "stalled", "no commit after 80 steps"), resumed=False, state_file=None):
        with tempfile.TemporaryDirectory() as d:
            task = os.path.join(d, "task.md")
            with open(task, "w") as f:
                f.write("task")
            env = {"TASK_FILE": task, "RULES_FILE": task, "ROLE": "implementer", "BRIDGE_URL": "http://b",
                   "MCP_URL": "http://m", **env_extra}
            order = []
            if state_file is not None:
                with open(os.path.join(d, "loop.json"), "w") as f:
                    f.write(state_file)
            with mock.patch.dict(os.environ, env, clear=True), \
                    mock.patch("agent_run.LOOP_STATE", os.path.join(d, "loop.json")), \
                    mock.patch("agent_run.subprocess.Popen"), mock.patch("agent_run.wait_ready"), \
                    mock.patch("agent_run.persisted", return_value=resumed), mock.patch("agent_run.clone", return_value=False), \
                    mock.patch("agent_run.build_request", return_value={}), \
                    mock.patch("agent_run.head", side_effect=lambda: order.append("head") or "h0"), \
                    mock.patch("agent_run.http", side_effect=lambda *a, **k: order.append("post") or {"id": "c1"}), \
                    mock.patch("agent_run.poll", return_value=0) as poll, \
                    mock.patch("agent_run.drive", return_value=drive_result) as drive, \
                    mock.patch("agent_run.StepLog"), mock.patch("agent_run.ProgressNotes") as notes, \
                    mock.patch("agent_run.final_read") as final_read, \
                    mock.patch("agent_run.stop", return_value="stopped"), mock.patch("agent_run.revoke"), \
                    mock.patch("sys.stdout", new=io.StringIO()), mock.patch("sys.stderr", new=io.StringIO()):
                code = agent_run.main()
                saved = lp.State.load(os.path.join(d, "loop.json"), "none")
        return code, order, poll, drive, notes.return_value, final_read, saved

    def test_off_is_todays_run(self):
        code, order, poll, drive, notes, final_read, _ = self.main({})
        self.assertEqual((code, order), (0, ["post"]))
        poll.assert_called_once()
        drive.assert_not_called()
        notes.final.assert_not_called()
        final_read.assert_called_once_with(mock.ANY, end=None)

    def test_a_finished_run_with_uncommitted_edits_says_so(self):
        with mock.patch("agent_run.uncommitted", return_value=True):
            self.main({})[4].final.assert_called_once_with(agent_run.UNCOMMITTED_NOTE)
            stalled = self.main({"AGENT_LOOP": "{}"})[4]
        stalled.final.assert_called_once_with("the run ended stalled: no commit after 80 steps")

    def test_on_the_start_is_read_first_and_the_end_reaches_the_room(self):
        code, order, poll, drive, notes, final_read, saved = self.main({"AGENT_LOOP": "{}"})
        self.assertEqual(code, 1)
        self.assertEqual(order, ["head", "post"], "the start is read before the conversation runs")
        self.assertEqual(saved.start, "h0")
        poll.assert_not_called()
        notes.final.assert_called_once_with("the run ended stalled: no commit after 80 steps")
        final_read.assert_called_once_with(mock.ANY, end="stalled")

    def test_a_resumed_pod_with_no_state_file_never_stalls_falsely(self):
        saved = self.main({"AGENT_LOOP": "{}"}, resumed=True)[-1]
        self.assertEqual((saved.start, saved.committed), ("h0", True))
        saved = self.main({"AGENT_LOOP": "{}"}, resumed=True, state_file='{"start": 3}')[-1]
        self.assertTrue(saved.committed)

    def test_a_first_pod_starts_with_the_stall_rule_live(self):
        self.assertFalse(self.main({"AGENT_LOOP": "{}"})[-1].committed)


if __name__ == "__main__":
    unittest.main()


class ServerEnvDeadlineTest(unittest.TestCase):
    def test_the_deadline_is_passed_to_agent_server_as_wall_clock_time(self):
        with mock.patch("time.time", return_value=1000.0):
            out = agent_run.server_env({"AGENT_RUN_SECONDS": "600", "OH_SECRET_KEY": "k"})
        self.assertEqual(out["AGENT_RUN_DEADLINE"], "1600.0")
        self.assertNotIn("AGENT_RUN_DEADLINE", agent_run.server_env({"OH_SECRET_KEY": "k"}))
        self.assertNotIn("AGENT_RUN_DEADLINE", agent_run.server_env({"AGENT_RUN_SECONDS": "soon", "OH_SECRET_KEY": "k"}))
