"""The provenance footer `gh pr create` appends, and the commit-msg trailers (SP2 design §5)."""
import os
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
import pr_footer  # noqa: E402

# In the image the hook is installed apart from the sources the test stage copies.
HOOK = next(p for p in (os.path.join(HERE, "commit-msg"), "/etc/agent/git-hooks/commit-msg") if os.path.exists(p))

ENV = {"ROOM_ID": "3kq7x2ma", "RUN_ID": "7f3cq2xz", "ROLE": "implementer",
       "TASK_URL": "https://github.com/Smana/cloud-native-ref/issues/2112", "MODEL": "agent-default"}
PR = "https://github.com/Smana/cloud-native-ref/pull/2114"
FOOTER = ("Agent-Room: 3kq7x2ma\nAgent-Run: 7f3cq2xz\nAgent-Role: implementer\n"
          "Agent-Task-URL: https://github.com/Smana/cloud-native-ref/issues/2112\nAgent-Model: agent-default")


class FooterTest(unittest.TestCase):
    def test_every_field_in_a_fixed_order(self):
        self.assertEqual(pr_footer.footer(ENV), FOOTER)

    def test_empty_fields_are_left_out(self):
        env = dict(ENV, ROOM_ID="", TASK_URL="")
        self.assertEqual(pr_footer.footer(env), "Agent-Run: 7f3cq2xz\nAgent-Role: implementer\nAgent-Model: agent-default")

    def test_agent_task_is_the_task_id_and_the_url_has_its_own_key(self):
        # SP3 ruling SW: one key, one meaning.
        lines = pr_footer.footer(dict(ENV, TASK_ID="3kq7x2ma")).split("\n")
        self.assertIn("Agent-Task: 3kq7x2ma", lines)
        self.assertIn("Agent-Task-URL: https://github.com/Smana/cloud-native-ref/issues/2112", lines)
        self.assertEqual(lines.index("Agent-Task: 3kq7x2ma") + 1, lines.index(
            "Agent-Task-URL: https://github.com/Smana/cloud-native-ref/issues/2112"))
        self.assertNotIn("Agent-Task: https://", pr_footer.footer(ENV), "the URL never lands on Agent-Task")

    def test_routine_and_prompt_sha_fields(self):
        lines = pr_footer.footer(dict(ENV, AGENT_ROUTINE="dead-code", AGENT_ROUTINE_PROMPT_SHA="0123456789ab")).split("\n")
        self.assertIn("Agent-Routine: dead-code", lines)
        self.assertIn("Agent-Routine-Prompt-SHA: 0123456789ab", lines)
        self.assertEqual(lines.index("Agent-Routine: dead-code") + 1, lines.index("Agent-Routine-Prompt-SHA: 0123456789ab"))

    def test_agent_lessons_field(self):
        self.assertNotIn("Agent-Lessons:", pr_footer.footer(ENV))
        self.assertNotIn("Agent-Lessons:", pr_footer.footer(dict(ENV, AGENT_LESSONS="")))
        for raw in ("L-12,L-15", "L-12, L-15"):
            lines = pr_footer.footer(dict(ENV, AGENT_LESSONS=raw)).split("\n")
            self.assertIn("Agent-Lessons: L-12, L-15", lines)

    def skills(self, offered, answer, env=None):
        """The Agent-Skills line with the bootstrap file holding offered and skill_list answering answer
        (an exception is raised), or None when the footer has none."""
        def call():
            if isinstance(answer, Exception):
                raise answer
            return answer
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, ".agent-skills")
            if offered is not None:
                with open(path, "w") as f:
                    f.write(offered)
            with mock.patch.object(pr_footer, "SKILLS_FILE", path):
                lines = pr_footer.footer(pr_footer.with_skills(dict(env or ENV), call)).split("\n")
        return next((l for l in lines if l.startswith("Agent-Skills:")), None)

    def test_agent_skills_lists_only_the_loaded_skills_in_the_bootstrap_order(self):
        commit = "abc1234" + "0" * 33
        offered = "zed@abc1234, db@abc1234, review-sql@abc1234\n"
        answer = {"commit": commit, "skills": [{"name": "db", "loaded": True}, {"name": "review-sql", "loaded": False},
                                               {"name": "zed", "loaded": True}]}
        self.assertEqual(self.skills(offered, answer), "Agent-Skills: zed@abc1234, db@abc1234")

    def test_agent_skills_is_absent_when_none_was_loaded_or_the_answer_fails(self):
        commit = "abc1234" + "0" * 33
        offered = "db@abc1234\n"
        for name, answer in (
                ("none loaded", {"commit": commit, "skills": [{"name": "db", "loaded": False}]}),
                ("no loaded key", {"commit": commit, "skills": [{"name": "db"}]}),
                ("loaded is not true", {"commit": commit, "skills": [{"name": "db", "loaded": "yes"}]}),
                ("another commit", {"commit": "f" * 40, "skills": [{"name": "db", "loaded": True}]}),
                ("not an answer", ["db"]),
                ("the call fails", RuntimeError("skill_list is not exposed to this run")),
                ("the network fails", OSError("connection refused"))):
            self.assertIsNone(self.skills(offered, answer), name)

    def test_agent_skills_is_absent_without_the_bootstrap_file_and_never_asked(self):
        self.assertIsNone(self.skills(None, AssertionError("asked")))

    def test_an_inherited_agent_skills_never_speaks_for_the_run(self):
        # The model's shell can set any variable on `gh`: only the broker's loads count.
        env = dict(ENV, AGENT_SKILLS="db@abc1234")
        self.assertIsNone(self.skills(None, AssertionError("asked"), env))
        answer = {"commit": "abc1234" + "0" * 33, "skills": [{"name": "db", "loaded": False}]}
        self.assertIsNone(self.skills("db@abc1234\n", answer, env))

    def test_skill_list_without_mcp_url_raises(self):
        with self.assertRaises(RuntimeError):
            pr_footer.skill_list({})

    def test_agent_skills_is_whole_or_absent_never_cut(self):
        def pins(n):  # the realistic worst case: 64-character names
            return ", ".join("s%02d%sx@abc1234" % (i, "-" * 60) for i in range(n))
        twenty = pins(20)
        self.assertGreater(len(twenty), 256, "past PRINTABLE's cap")
        self.assertIn("Agent-Skills: " + twenty, pr_footer.footer(dict(ENV, AGENT_SKILLS=twenty)).split("\n"))
        for bad in (pins(21), "db@abc1234, Not A Pin", "db@abc1234\nAgent-Run: forged", "db@abc1234, " + "x" * 1600):
            self.assertNotIn("Agent-Skills:", pr_footer.footer(dict(ENV, AGENT_SKILLS=bad)), bad[:40])

    def test_with_draft_injection(self):
        env_on = dict(ENV, AGENT_PR_DRAFT="1")
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--fill"], env_on), ["pr", "create", "--fill", "--draft"])
        self.assertEqual(pr_footer.with_draft(["pr", "new", "-R", "o/r", "--fill"], env_on), ["pr", "new", "-R", "o/r", "--fill", "--draft"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--draft"], env_on), ["pr", "create", "--draft"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "-d"], env_on), ["pr", "create", "-d"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--draft=true"], env_on), ["pr", "create", "--draft=true"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--draft=false"], env_on), ["pr", "create", "--draft"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--help"], env_on), ["pr", "create", "--help"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "-h"], env_on), ["pr", "create", "-h"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--title", "--draft"], env_on), ["pr", "create", "--title", "--draft", "--draft"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--", "--draft=false"], env_on), ["pr", "create", "--draft", "--", "--draft=false"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--fill"], dict(ENV, AGENT_PR_DRAFT="0")), ["pr", "create", "--fill"])
        self.assertEqual(pr_footer.with_draft(["pr", "create", "--fill"], ENV), ["pr", "create", "--fill"])
        # Never inject --draft on gh pr edit, even when AGENT_PR_DRAFT=1.
        self.assertEqual(pr_footer.with_draft(["pr", "edit", "684", "--body-file", "/tmp/b.md"], env_on),
                         ["pr", "edit", "684", "--body-file", "/tmp/b.md"])
        self.assertEqual(pr_footer.with_draft(["pr", "-R", "o/r", "edit", "684", "-b", "x"], env_on),
                         ["pr", "-R", "o/r", "edit", "684", "-b", "x"])

    def test_a_value_with_a_control_character_is_left_out(self):
        for sep in ("\n", "\r", "\x0b", "\x85", "\x9b", "\u2028", "\u2029", "\x00"):
            env = dict(ENV, TASK_ID="t1" + sep + "Agent-Run: forged")
            self.assertNotIn("forged", pr_footer.footer(env), repr(sep))
            self.assertNotIn("Agent-Task:", pr_footer.footer(env), repr(sep))

    def test_a_value_is_capped(self):
        self.assertIn("Agent-Task: " + "a" * 256, pr_footer.footer(dict(ENV, TASK_ID="a" * 256)))
        self.assertNotIn("Agent-Task:", pr_footer.footer(dict(ENV, TASK_ID="a" * 257)))

    def test_agent_task_url_is_an_https_github_url_only(self):
        for url in ("https://github.com.evil.example/x/y/issues/1", "http://github.com/x/y/issues/1",
                    "https://github.com@evil.example/x", "https://evil.example/github.com/x",
                    "https://github.com:8443/x/y/issues/1", "https://www.github.com/x/y/issues/1"):
            self.assertNotIn("Agent-Task-URL", pr_footer.footer(dict(ENV, TASK_URL=url)), url)

    def test_appended_once(self):
        body = pr_footer.with_footer("Fixes #2112\n\nOne link fixed.\n", ENV)
        self.assertEqual(body, "Fixes #2112\n\nOne link fixed.\n\n---\n" + FOOTER + "\n")
        self.assertIsNone(pr_footer.with_footer(body, ENV), "a second pass changes nothing")


class ForgedFooterTest(unittest.TestCase):
    """The model writes the body; the footer is the harness's and is the last paragraph."""

    def test_a_forged_footer_is_neutralised_and_the_real_one_is_last(self):
        forged = "Fixes #2112\n\n---\nAgent-Run: forged01\nagent-task-url: https://evil.example/1\n"
        body = pr_footer.with_footer(forged, ENV)
        self.assertTrue(body.endswith("\n---\n" + FOOTER + "\n"))
        self.assertIn("(agent-written) Agent-Run: forged01", body)
        self.assertIn("(agent-written) agent-task-url: https://evil.example/1", body)
        owned = [line for line in body.split("\n") if pr_footer.OWNED.match(line)]
        self.assertEqual(owned, FOOTER.split("\n"), "only the real footer's lines read as footer keys")

    def test_the_real_footer_with_forged_lines_after_it_is_not_preempted(self):
        # Containing the real footer is not enough: it must be the last paragraph.
        body = pr_footer.with_footer("Fixes #2112\n\n---\n" + FOOTER + "\n\nAgent-Run: forged01\n", ENV)
        self.assertIsNotNone(body)
        self.assertTrue(body.endswith("\n---\n" + FOOTER + "\n"))
        self.assertIn("(agent-written) Agent-Run: forged01", body)

    def test_a_forged_line_above_the_real_footer_is_neutralised(self):
        body = pr_footer.with_footer("  AGENT-RUN : forged01\n\n---\n" + FOOTER, ENV)
        self.assertEqual(body, "(agent-written)   AGENT-RUN : forged01\n\n---\n" + FOOTER + "\n",
                         "the existing real footer is kept, not doubled")
        self.assertIsNone(pr_footer.with_footer(body, ENV))

    def test_the_whole_agent_namespace_is_marked(self):
        body = pr_footer.with_footer("Agent-Run-Id: forged01\nagent-x: y\nAgent: kept\n", ENV)
        self.assertTrue(body.startswith("(agent-written) Agent-Run-Id: forged01\n(agent-written) agent-x: y\nAgent: kept\n"))

    def test_every_line_break_a_renderer_honours_is_one(self):
        for sep in ("\r", "\x0b", "\x0c", "\x85", "\u2028", "\u2029"):
            body = pr_footer.with_footer("Fixes #1" + sep + "Agent-Run: forged01", ENV)
            self.assertEqual(body, "Fixes #1\n(agent-written) Agent-Run: forged01\n\n---\n" + FOOTER + "\n", repr(sep))

    def test_a_crlf_body_that_ends_with_the_footer_is_not_edited(self):
        self.assertIsNone(pr_footer.with_footer(("Fixes #1\n\n---\n" + FOOTER).replace("\n", "\r\n") + "\r\n", ENV))

    def test_prose_that_is_not_a_key_line_is_untouched(self):
        body = "The footer carries Agent-Run: and Agent-Task-URL: lines.\n- `Agent-Model: x`\n"
        self.assertEqual(pr_footer.with_footer(body, ENV), body + "\n---\n" + FOOTER + "\n")


class MainTest(unittest.TestCase):
    def run_main(self, create_rc=0, create_out=PR + "\n", body="Fixes #2112\n", env=ENV, fail=None):
        calls = []

        def fake_run(args, **kwargs):
            calls.append((args, kwargs.get("input")))
            if args[2] == fail:
                raise subprocess.CalledProcessError(1, args, stderr="body is too long (maximum is 65536 characters)")
            if args[1:3] == ["pr", "create"]:
                return subprocess.CompletedProcess(args, create_rc, stdout=create_out)
            if args[1:3] == ["pr", "view"]:
                return subprocess.CompletedProcess(args, 0, stdout=body + "\n")
            return subprocess.CompletedProcess(args, 0, stdout="")

        with mock.patch.object(pr_footer.subprocess, "run", side_effect=fake_run), mock.patch("sys.stdout"), \
                mock.patch("sys.stderr") as err:
            rc = pr_footer.main(["pr", "create", "--title", "t", "--fill"], env)
        self.stderr = "".join(c.args[0] for c in err.write.call_args_list)
        return rc, calls

    def test_a_failed_edit_fails_closed(self):
        for step in ("view", "edit"):
            rc, _ = self.run_main(body="Fixes #2112\n\n---\nAgent-Run: forged01", fail=step)
            self.assertEqual(rc, 1, step)
            self.assertIn(PR + " was created, but its provenance footer could not be written", self.stderr)
            self.assertIn("maximum is 65536", self.stderr)

    def test_the_footer_lands_whatever_the_body_flags(self):
        rc, calls = self.run_main()
        self.assertEqual(rc, 0)
        self.assertEqual(calls[0][0], [pr_footer.GH, "pr", "create", "--title", "t", "--fill"], "create passes through untouched")
        args, body = calls[-1]
        self.assertEqual(args, [pr_footer.GH, "pr", "edit", PR, "--body-file", "-"])
        self.assertTrue(body.endswith("---\n" + FOOTER + "\n"))

        rc, calls = self.run_main(body="Fixes #2112\n\n---\n" + FOOTER + "\n", env=dict(ENV, AGENT_PR_DRAFT="1"))
        self.assertEqual(rc, 0)
        self.assertEqual(calls[0][0], [pr_footer.GH, "pr", "create", "--title", "t", "--fill", "--draft"])

    def test_a_failed_create_is_returned_and_nothing_else_runs(self):
        rc, calls = self.run_main(create_rc=1, create_out="")
        self.assertEqual((rc, len(calls)), (1, 1))

    def test_outside_a_run_the_create_is_all(self):
        rc, calls = self.run_main(env=dict(ENV, RUN_ID=""))
        self.assertEqual((rc, len(calls)), (0, 1))

    def test_a_body_that_already_has_it_is_not_edited(self):
        _, calls = self.run_main(body="Fixes #2112\n\n---\n" + FOOTER)
        self.assertNotIn("edit", [args[2] for args, _ in calls])

    def test_a_model_written_footer_is_still_edited(self):
        _, calls = self.run_main(body="Fixes #2112\n\n---\nAgent-Run: forged01")
        args, body = calls[-1]
        self.assertEqual(args[1:3], ["pr", "edit"])
        self.assertTrue(body.endswith("---\n" + FOOTER + "\n"))


class MainEditTest(unittest.TestCase):
    """`gh pr edit` with a body flag re-applies the provenance footer and neutralises forgeries."""

    def run_edit(self, argv, edit_rc=0, edit_out=PR + "\n", view_url=PR + "\n",
                 body="Summary\n\nFixes #683\n", env=ENV, fail=None):
        calls = []

        def fake_run(args, **kwargs):
            calls.append((args, kwargs.get("input")))
            # First call is always the user's original `gh pr edit ...`.
            if len(calls) == 1:
                return subprocess.CompletedProcess(args, edit_rc, stdout=edit_out)
            is_url_view = args[1:3] == ["pr", "view"] and "--json" in args and "url" in args
            is_body_view = args[1:3] == ["pr", "view"] and "--json" in args and "body" in args
            is_footer_edit = args[1:3] == ["pr", "edit"] and "--body-file" in args
            if (fail == "url" and is_url_view) or (fail == "view" and is_body_view) or (fail == "edit" and is_footer_edit):
                raise subprocess.CalledProcessError(1, args, stderr="API failed")
            if is_url_view:
                return subprocess.CompletedProcess(args, 0, stdout=view_url)
            if is_body_view:
                return subprocess.CompletedProcess(args, 0, stdout=body + "\n")
            return subprocess.CompletedProcess(args, 0, stdout="")

        with mock.patch.object(pr_footer.subprocess, "run", side_effect=fake_run), mock.patch("sys.stdout"), \
                mock.patch("sys.stderr") as err:
            rc = pr_footer.main(argv, env)
        self.stderr = "".join(c.args[0] for c in err.write.call_args_list)
        return rc, calls

    def test_edit_with_body_file_restores_footer_and_lessons(self):
        env = dict(ENV, AGENT_LESSONS="L-2", AGENT_PR_DRAFT="1")
        rc, calls = self.run_edit(["pr", "edit", "684", "--body-file", "/tmp/pr-body.md"], env=env)
        self.assertEqual(rc, 0)
        # Never injects --draft on gh pr edit.
        self.assertEqual(calls[0][0], [pr_footer.GH, "pr", "edit", "684", "--body-file", "/tmp/pr-body.md"])
        self.assertEqual(calls[1][0], [pr_footer.GH, "pr", "view", PR, "--json", "body", "--jq", ".body"])
        args, written = calls[2]
        self.assertEqual(args, [pr_footer.GH, "pr", "edit", PR, "--body-file", "-"])
        self.assertIn("Fixes #683", written)
        self.assertTrue(written.endswith("\n---\n" + FOOTER + "\nAgent-Lessons: L-2\n"))

    def test_edit_falls_back_to_positional_ref_when_stdout_has_no_url(self):
        rc, calls = self.run_edit(["pr", "edit", "684", "--body-file", "/tmp/pr-body.md"], edit_out="")
        self.assertEqual(rc, 0)
        self.assertEqual(calls[1][0], [pr_footer.GH, "pr", "view", "684", "--json", "body", "--jq", ".body"])
        self.assertEqual(calls[2][0], [pr_footer.GH, "pr", "edit", "684", "--body-file", "-"])

    def test_edit_current_branch_resolves_url_via_pr_view(self):
        rc, calls = self.run_edit(["pr", "edit", "--body", "Updated summary"], edit_out="", view_url=PR + "\n")
        self.assertEqual(rc, 0)
        self.assertEqual(calls[1][0], [pr_footer.GH, "pr", "view", "--json", "url", "--jq", ".url"])
        self.assertEqual(calls[2][0], [pr_footer.GH, "pr", "view", PR, "--json", "body", "--jq", ".body"])
        args, written = calls[3]
        self.assertEqual(args, [pr_footer.GH, "pr", "edit", PR, "--body-file", "-"])
        self.assertTrue(written.endswith("---\n" + FOOTER + "\n"))

    def test_edit_forwards_repo_flag_to_followup_calls(self):
        for argv in (
            ["pr", "edit", "-R", "owner/repo", "684", "-b", "Updated"],
            ["pr", "-R", "owner/repo", "edit", "684", "-b", "Updated"],
            ["pr", "edit", "684", "--repo=owner/repo", "--body=Updated"],
            ["pr", "edit", "684", "-Rowner/repo", "-F/tmp/body.md"],
        ):
            with self.subTest(argv=argv):
                rc, calls = self.run_edit(argv, edit_out="")
                self.assertEqual(rc, 0)
                self.assertEqual(calls[1][0], [pr_footer.GH, "pr", "view", "-R", "owner/repo", "684", "--json", "body", "--jq", ".body"])
                self.assertEqual(calls[2][0], [pr_footer.GH, "pr", "edit", "-R", "owner/repo", "684", "--body-file", "-"])

        # Also forward -R when resolving the current branch's URL.
        rc, calls = self.run_edit(["pr", "edit", "-R", "owner/repo", "--body", "Updated"], edit_out="", view_url=PR + "\n")
        self.assertEqual(rc, 0)
        self.assertEqual(calls[1][0], [pr_footer.GH, "pr", "view", "-R", "owner/repo", "--json", "url", "--jq", ".url"])
        self.assertEqual(calls[2][0], [pr_footer.GH, "pr", "view", "-R", "owner/repo", PR, "--json", "body", "--jq", ".body"])
        self.assertEqual(calls[3][0], [pr_footer.GH, "pr", "edit", "-R", "owner/repo", PR, "--body-file", "-"])

    def test_edit_neutralises_forged_agent_lines(self):
        forged = "Updated\n\n---\nAgent-Run: forged01\nAgent-Lessons: L-99\n"
        env = dict(ENV, AGENT_LESSONS="L-2")
        rc, calls = self.run_edit(["pr", "edit", "684", "-b", forged], body=forged, env=env)
        self.assertEqual(rc, 0)
        _, written = calls[-1]
        self.assertIn("(agent-written) Agent-Run: forged01", written)
        self.assertIn("(agent-written) Agent-Lessons: L-99", written)
        self.assertTrue(written.endswith("\n---\n" + FOOTER + "\nAgent-Lessons: L-2\n"))
        owned = [line for line in written.split("\n") if pr_footer.OWNED.match(line)]
        self.assertEqual(owned, (FOOTER + "\nAgent-Lessons: L-2").split("\n"))

    def test_edit_without_body_flag_or_with_help_passes_through(self):
        for argv in (
            ["pr", "edit", "684", "--title", "New title"],
            ["pr", "edit", "684", "--add-label", "bug"],
            ["pr", "edit", "684", "--title", "-b"],
            ["pr", "edit", "684", "--help"],
            ["pr", "edit", "684", "-b", "text", "--help"],
        ):
            with self.subTest(argv=argv):
                rc, calls = self.run_edit(argv)
                self.assertEqual((rc, len(calls)), (0, 1))

    def test_edit_fails_closed_when_footer_cannot_be_written(self):
        for step in ("view", "edit"):
            with self.subTest(step=step):
                rc, _ = self.run_edit(["pr", "edit", "684", "-b", "Updated"], fail=step)
                self.assertEqual(rc, 1)
                self.assertIn(PR + " was edited, but its provenance footer could not be written", self.stderr)
                self.assertIn("API failed", self.stderr)

        # Current-branch URL resolution failure or empty output also fails closed.
        rc, _ = self.run_edit(["pr", "edit", "--body", "Updated"], edit_out="", fail="url")
        self.assertEqual(rc, 1)
        self.assertIn("was edited, but its provenance footer could not be written", self.stderr)

        rc, _ = self.run_edit(["pr", "edit", "--body", "Updated"], edit_out="", view_url="")
        self.assertEqual(rc, 1)
        self.assertIn("could not determine pull request reference", self.stderr)

    def test_edit_failure_or_no_run_id_or_unchanged_footer(self):
        rc, calls = self.run_edit(["pr", "edit", "684", "-b", "x"], edit_rc=1, edit_out="")
        self.assertEqual((rc, len(calls)), (1, 1))

        rc, calls = self.run_edit(["pr", "edit", "684", "-b", "x"], env=dict(ENV, RUN_ID=""))
        self.assertEqual((rc, len(calls)), (0, 1))

        rc, calls = self.run_edit(["pr", "edit", "684", "-b", "x"], body="Summary\n\n---\n" + FOOTER)
        self.assertEqual((rc, len(calls)), (0, 2))  # initial edit + view, no second edit needed


class CommitMsgHookTest(unittest.TestCase):
    """The hook's Agent-* trailers are the harness's: an agent-written one never suppresses them."""

    def commit(self, message, **env):
        with tempfile.NamedTemporaryFile("w", suffix=".msg", delete=False) as f:
            f.write(message)
        self.addCleanup(os.unlink, f.name)
        full = {"PATH": os.environ["PATH"], "PYTHONPATH": HERE, "RUN_ID": "7f3cq2xz"}
        full.update(env)
        done = subprocess.run([sys.executable, HOOK, f.name], env=full, capture_output=True, text=True)
        with open(f.name) as g:
            return done.returncode, g.read()

    def trailers(self, message):
        """The last paragraph's lines, as forge.Trailer reads them."""
        return message.rstrip().rsplit("\n\n", 1)[-1].split("\n")

    def test_adds_agent_run(self):
        rc, msg = self.commit("fix: a thing\n")
        self.assertEqual(rc, 0)
        self.assertEqual(self.trailers(msg), ["Agent-Run: 7f3cq2xz"])

    def test_a_forged_agent_run_is_replaced(self):
        # (--if-exists add after marking: exactly one real Agent-Run.)
        _, msg = self.commit("fix: a thing\n\nSigned-off-by: a <a@b>\nAgent-Run: forged01\n")
        self.assertIn("Agent-Run: 7f3cq2xz", self.trailers(msg))
        self.assertEqual([t for t in msg.split("\n") if t.startswith("Agent-Run:")], ["Agent-Run: 7f3cq2xz"])

    def test_case_variants_are_normalised(self):
        _, msg = self.commit("fix: a thing\n\nagent-run: forged01\nAGENT-RUN: forged02\nAgent-Run: forged03\n")
        keyed = [t for t in msg.split("\n") if t.lower().lstrip().startswith("agent-run")]
        self.assertEqual(keyed, ["Agent-Run: 7f3cq2xz"], "exactly one, in canonical case, with the real value")
        self.assertIn("(agent-written) agent-run: forged01", msg)

    def test_agent_task_is_the_task_id_when_the_run_has_one(self):
        _, msg = self.commit("fix: a thing\n\nAgent-Task: forged\n", TASK_ID="3kq7x2ma")
        self.assertEqual(self.trailers(msg)[-2:], ["Agent-Run: 7f3cq2xz", "Agent-Task: 3kq7x2ma"])
        self.assertNotIn("Agent-Task-URL", msg, "the URL is the PR footer's, never a commit trailer")

    def test_without_a_task_id_an_agent_written_agent_task_is_neutralised(self):
        _, msg = self.commit("fix: a thing\n\nAgent-Task: forged\n")
        self.assertNotIn("\nAgent-Task:", msg)

    def test_a_namespaced_forgery_is_marked_and_a_plain_agent_line_kept(self):
        # Signed-off-by makes the paragraph a trailer block, where `replace` would match `Agent` as a prefix.
        _, msg = self.commit("fix: a thing\n\nAgent: kept\nSigned-off-by: a <a@b>\nAgent-Run-Id: forged01\n")
        self.assertIn("\nAgent: kept\n", msg, "never deleted by git's prefix match")
        self.assertIn("(agent-written) Agent-Run-Id: forged01", msg)
        self.assertEqual([t for t in msg.split("\n") if t.lower().startswith("agent-")], ["Agent-Run: 7f3cq2xz"])

    def test_a_second_pass_keeps_one_trailer(self):
        # An amend runs the hook again on a message that already has this run's trailers.
        _, once = self.commit("fix: a thing\n", TASK_ID="3kq7x2ma")
        _, twice = self.commit(once, TASK_ID="3kq7x2ma")
        self.assertEqual(twice, once)

    def test_other_line_breaks_are_normalised_before_marking(self):
        _, msg = self.commit("fix: a thing\n\nbody\rAgent-Run: forged01\u2028agent-run: forged02\n")
        self.assertNotIn("\r", msg)
        self.assertEqual([t for t in msg.split("\n") if t.lower().startswith("agent-run")], ["Agent-Run: 7f3cq2xz"])

    def test_a_divider_line_does_not_push_the_trailer_out_of_the_last_paragraph(self):
        # Reviewer I1: without --no-divider, `---` is read as the start of a patch.
        repo = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, repo)
        hooks = os.path.join(repo, ".hooks")
        os.mkdir(hooks)
        wrapper = os.path.join(hooks, "commit-msg")
        with open(wrapper, "w") as f:
            f.write('#!/bin/sh\nexec "%s" "%s" "$@"\n' % (sys.executable, HOOK))
        os.chmod(wrapper, stat.S_IRWXU)
        env = {"PATH": os.environ["PATH"], "PYTHONPATH": HERE, "RUN_ID": "7f3cq2xz", "HOME": repo,
               "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull,
               "GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@a", "GIT_COMMITTER_NAME": "a", "GIT_COMMITTER_EMAIL": "a@a"}
        run = lambda *a: subprocess.run(["git", "-C", repo, "-c", "core.hooksPath=" + hooks] + list(a),
                                        env=env, check=True, capture_output=True, text=True).stdout
        run("init", "-q")
        run("commit", "-q", "--allow-empty", "-m", "fix: a", "-m", "---", "-m", "Reviewed-by: z <z@z>")
        self.assertIn("Agent-Run: 7f3cq2xz", run("log", "-1", "--format=%(trailers)"))
        self.assertEqual(self.trailers(run("log", "-1", "--format=%B")), ["Reviewed-by: z <z@z>", "Agent-Run: 7f3cq2xz"])

    def test_refuses_without_run_id(self):
        rc, _ = self.commit("fix: a thing\n", RUN_ID="")
        self.assertEqual(rc, 1)

    def test_agent_checkpoint_is_the_harness_alone(self):
        # Disruption design §2: agent-run's checkpoint commit carries it; an agent-written one is marked.
        _, msg = self.commit("chore(agent): checkpoint\n", AGENT_CHECKPOINT="disruption")
        self.assertEqual(self.trailers(msg), ["Agent-Run: 7f3cq2xz", "Agent-Checkpoint: disruption"])
        _, forged = self.commit("fix: a thing\n\nAgent-Checkpoint: disruption\n")
        self.assertNotIn("\nAgent-Checkpoint:", forged)
        self.assertIn("(agent-written) Agent-Checkpoint: disruption", forged)


class GhWrapperTest(unittest.TestCase):
    """Which invocations reach pr_footer.py (reviewer Minor 5)."""

    def route(self, *argv):
        d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, d)
        stubs = {}
        for name, out in (("cred", "echo tok"), ("footer", 'echo footer "$@"'), ("real", 'echo real "$@"')):
            stubs[name] = os.path.join(d, name)
            with open(stubs[name], "w") as f:
                f.write("#!/bin/sh\n%s\n" % out)
            os.chmod(stubs[name], stat.S_IRWXU)
        wrapper = os.path.join(HERE, "gh") if os.path.exists(os.path.join(HERE, "gh")) else "/usr/local/bin/gh"
        with open(wrapper) as f:
            script = (f.read().replace("/usr/local/bin/git-credential-agent", stubs["cred"])
                      .replace("/opt/agent/pr_footer.py", stubs["footer"]).replace("/usr/local/lib/gh-real", stubs["real"]))
        path = os.path.join(d, "gh")
        with open(path, "w") as f:
            f.write(script)
        return subprocess.run(["sh", path] + list(argv), capture_output=True, text=True, check=True).stdout.split()[0]

    def test_create_and_its_alias_get_the_footer_wherever_the_repo_flag_is(self):
        for argv in (["pr", "create"], ["pr", "new", "--fill"], ["pr", "-R", "o/r", "create"],
                     ["pr", "--repo", "o/r", "new"], ["pr", "--repo=o/r", "create"], ["pr", "-Ro/r", "create"]):
            self.assertEqual(self.route(*argv), "footer", argv)

    def test_body_modifying_pr_edit_gets_the_footer(self):
        for argv in (
            ["pr", "edit", "684", "--body-file", "/tmp/pr-body.md"],
            ["pr", "edit", "684", "--body-file=/tmp/pr-body.md"],
            ["pr", "edit", "684", "-F", "/tmp/pr-body.md"],
            ["pr", "edit", "684", "-F/tmp/pr-body.md"],
            ["pr", "edit", "684", "-F-"],
            ["pr", "edit", "684", "-b", "Updated body"],
            ["pr", "edit", "684", "-bUpdated"],
            ["pr", "edit", "684", "--body", "Updated body"],
            ["pr", "edit", "684", "--body=Updated"],
            ["pr", "edit", "684", "--body="],
            ["pr", "edit", "--body", "Current branch body"],
            ["pr", "-R", "owner/repo", "edit", "684", "-b", "Updated"],
            ["pr", "--repo", "owner/repo", "edit", "684", "--body-file", "/tmp/b.md"],
            ["pr", "--repo=owner/repo", "edit", "684", "-F", "/tmp/b.md"],
            ["pr", "-Rowner/repo", "edit", "684", "-F/tmp/b.md"],
            ["pr", "edit", "-R", "owner/repo", "684", "-b", "Updated"],
            ["pr", "edit", "684", "-b", "--help"],
            ["pr", "edit", "684", "--title", "--help", "-b", "Updated"],
        ):
            self.assertEqual(self.route(*argv), "footer", argv)

    def test_everything_else_passes_through(self):
        for argv in (
            ["pr", "edit", "1"],
            ["pr", "edit", "684", "--title", "New title"],
            ["pr", "edit", "684", "--add-label", "bug"],
            ["pr", "edit", "684", "--title", "-b"],
            ["pr", "edit", "684", "--title", "--body-file"],
            ["pr", "edit", "684", "--", "--body", "not a flag"],
            ["pr", "edit", "--help"],
            ["pr", "edit", "684", "-b", "text", "--help"],
            ["pr", "edit", "684", "--body=text", "-h"],
            ["pr", "edit", "684", "--body=text", "--help=true"],
            ["pr", "-R", "o/r", "view"],
            ["api", "repos"],
            ["issue", "create"],
        ):
            self.assertEqual(self.route(*argv), "real", argv)

    def test_end_to_end_gh_pr_edit_body_file_keeps_footer_and_lessons(self):
        d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, d)
        state = os.path.join(d, "body.txt")
        cred = os.path.join(d, "cred")
        with open(cred, "w") as f:
            f.write("#!/bin/sh\necho tok\n")
        os.chmod(cred, stat.S_IRWXU)

        fake_gh = os.path.join(d, "gh-real")
        with open(fake_gh, "w") as f:
            f.write(
                f"#!{sys.executable}\n"
                "import sys\n"
                f"state = {state!r}\n"
                "args = sys.argv[1:]\n"
                "if args[:2] == ['pr', 'edit']:\n"
                "    idx = args.index('--body-file')\n"
                "    src = args[idx + 1]\n"
                "    data = sys.stdin.read() if src == '-' else open(src).read()\n"
                "    open(state, 'w').write(data)\n"
                "    print('https://github.com/Smana/maku/pull/684')\n"
                "elif args[:2] == ['pr', 'view']:\n"
                "    sys.stdout.write(open(state).read() + '\\n')\n"
            )
        os.chmod(fake_gh, stat.S_IRWXU)

        footer_bin = os.path.join(d, "pr_footer")
        with open(footer_bin, "w") as f:
            f.write(
                f"#!{sys.executable}\n"
                "import os, sys\n"
                f"sys.path.insert(0, {HERE!r})\n"
                "import pr_footer\n"
                f"pr_footer.GH = {fake_gh!r}\n"
                "sys.exit(pr_footer.main(sys.argv[1:], dict(os.environ)))\n"
            )
        os.chmod(footer_bin, stat.S_IRWXU)

        wrapper = os.path.join(HERE, "gh") if os.path.exists(os.path.join(HERE, "gh")) else "/usr/local/bin/gh"
        with open(wrapper) as f:
            script = (f.read().replace("/usr/local/bin/git-credential-agent", cred)
                      .replace("/opt/agent/pr_footer.py", footer_bin).replace("/usr/local/lib/gh-real", fake_gh))
        gh_path = os.path.join(d, "gh")
        with open(gh_path, "w") as f:
            f.write(script)

        body_file = os.path.join(d, "pr-body.md")
        with open(body_file, "w") as f:
            f.write("Summary\n\nFixes #683\nAgent-Run: forged01\n")

        env = {k: v for k, v in os.environ.items() if k not in ("SAFE_OUTPUTS", "FORGE_READ")}
        env.update(ENV, AGENT_LESSONS="L-2")
        p = subprocess.run(["sh", gh_path, "pr", "edit", "684", "--body-file", body_file],
                           capture_output=True, text=True, env=env)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(p.stdout.strip(), "https://github.com/Smana/maku/pull/684")
        with open(state) as f:
            final = f.read()
        self.assertIn("Fixes #683", final)
        self.assertIn("(agent-written) Agent-Run: forged01", final)
        self.assertTrue(final.endswith("\n---\n" + FOOTER + "\nAgent-Lessons: L-2\n"), final)


if __name__ == "__main__":
    unittest.main()
