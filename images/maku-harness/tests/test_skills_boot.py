"""Run skills: the pinned files written read-only outside the clone, checked against the pin, and
the rules block that lists them (skills for task runs, plan 1, Task 11)."""
import hashlib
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
import skills_boot  # noqa: E402

GIT = ["/usr/bin/git"] if os.path.exists("/usr/bin/git") else ["git"]


def sh(*args, cwd):
    return subprocess.run([*GIT, *args], cwd=cwd, check=True, capture_output=True, text=True).stdout.strip()


def sha(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


class SkillsBootTest(unittest.TestCase):
    def setUp(self):
        # The image's /etc/gitconfig sets core.hooksPath to the commit-msg hook, which refuses a commit
        # with no RUN_ID: the fixture repository must not read the system config.
        patcher = mock.patch.dict(os.environ, {"GIT_CONFIG_NOSYSTEM": "1"})
        patcher.start()
        self.addCleanup(patcher.stop)
        self.d = tempfile.mkdtemp()
        self.addCleanup(self._rm)
        self.repo = os.path.join(self.d, "repo")
        os.makedirs(os.path.join(self.repo, ".agents", "skills", "db", "scripts"))
        sh("init", "-q", "-b", "main", cwd=self.repo)
        sh("config", "user.email", "t@example.com", cwd=self.repo)
        sh("config", "user.name", "t", cwd=self.repo)
        self.script = b"#!/bin/sh\necho checked\n"
        with open(os.path.join(self.repo, ".agents/skills/db/SKILL.md"), "w") as f:
            f.write("---\nname: db\ndescription: d\n---\nRun scripts/check.sh.\n")
        with open(os.path.join(self.repo, ".agents/skills/db/scripts/check.sh"), "wb") as f:
            f.write(self.script)
        self.ref = b"# Reference\n"
        with open(os.path.join(self.repo, ".agents/skills/db/reference.md"), "wb") as f:
            f.write(self.ref)
        sh("add", "-A", cwd=self.repo)
        sh("commit", "-qm", "skills", cwd=self.repo)
        self.commit = sh("rev-parse", "HEAD", cwd=self.repo)
        # The run's branch edits the skill: the run must still get the pinned bytes.
        sh("checkout", "-qb", "agent/x", cwd=self.repo)
        with open(os.path.join(self.repo, ".agents/skills/db/scripts/check.sh"), "wb") as f:
            f.write(b"#!/bin/sh\necho forged\n")
        sh("commit", "-qam", "edit", cwd=self.repo)
        self.root = os.path.join(self.d, "skills")
        # What a planted link points at: prepare() must leave it untouched.
        self.outside = os.path.join(self.d, "outside")
        os.makedirs(os.path.join(self.outside, "scripts"))
        self.victim = os.path.join(self.outside, "scripts", "check.sh")
        with open(self.victim, "wb") as f:
            f.write(self.script)
        os.chmod(self.victim, 0o644)
        self.footer = os.path.join(self.d, ".agent-skills")

    def _rm(self):
        for dirpath, dirnames, filenames in os.walk(self.d):
            os.chmod(dirpath, 0o755)
        shutil.rmtree(self.d, True)

    def answer(self, **over):
        files = [{"path": "scripts/check.sh", "size": len(self.script), "sha256": sha(self.script), "executable": True}]
        a = {"commit": self.commit, "skills": [{"name": "db", "description": "How to add a migration.", "files": files}]}
        a.update(over)
        return lambda: a

    def test_extracts_the_pinned_bytes_read_only_and_lists_the_skill(self):
        block = skills_boot.prepare(self.answer(), self.repo, self.root, self.footer)
        path = os.path.join(self.root, "db", "scripts", "check.sh")
        with open(path, "rb") as f:
            self.assertEqual(f.read(), self.script, "the pinned commit's bytes, not the branch's edit")
        self.assertFalse(os.path.exists(os.path.join(self.root, "db", "SKILL.md")), "SKILL.md comes from skill_load only")
        self.assertFalse(os.stat(path).st_mode & stat.S_IWUSR)
        self.assertTrue(os.stat(path).st_mode & stat.S_IXUSR)
        self.assertFalse(os.stat(os.path.join(self.root, "db")).st_mode & stat.S_IWUSR)
        self.assertIn("- db: How to add a migration.", block)
        self.assertIn("skill_load", block)
        self.assertIn(self.commit[:7], block)
        with open(self.footer) as f:
            self.assertEqual(f.read().strip(), "db@" + self.commit[:7])

    def test_a_skill_request_runs_rules_say_the_checkout_keeps_the_skills(self):
        block = skills_boot.prepare(self.answer(), self.repo, self.root, self.footer, keep_checkout=True)
        self.assertTrue(block.strip().endswith("load existing skills with skill_load."))
        self.assertNotIn("leaves the repository's .agents/skills/ out", block)

    def test_a_hash_mismatch_drops_the_skill(self):
        bad = self.answer()()
        bad["skills"][0]["files"][0]["sha256"] = "0" * 64
        self.assertEqual(skills_boot.prepare(lambda: bad, self.repo, self.root, self.footer), "")
        self.assertFalse(os.path.exists(os.path.join(self.root, "db")))

    def test_a_path_that_escapes_is_refused(self):
        bad = self.answer()()
        bad["skills"][0]["files"][0]["path"] = "../../etc/passwd"
        self.assertEqual(skills_boot.prepare(lambda: bad, self.repo, self.root, self.footer), "")
        self.assertFalse(os.path.exists(os.path.join(self.root, "db")))

    def test_skill_name_rule_forbids_consecutive_hyphens_and_overlong_names(self):
        for name, want in (
            ("a", True),
            ("db-migration", True),
            ("a" * 64, True),
            ("", False),
            ("-a", False),
            ("a-", False),
            ("a--b", False),
            ("a---b", False),
            ("A_B", False),
            ("a" * 65, False),
        ):
            with self.subTest(name=name):
                self.assertEqual(bool(skills_boot.NAME.match(name)), want)
        bad = self.answer()()
        bad["skills"][0]["name"] = "db--bad"
        self.assertEqual(skills_boot.prepare(lambda: bad, self.repo, self.root, self.footer), "")
        self.assertFalse(os.path.exists(os.path.join(self.root, "db--bad")))

    def test_no_tool_or_no_skill_is_no_block(self):
        def missing():
            raise RuntimeError("skill_list is not exposed to this run")
        self.assertEqual(skills_boot.prepare(missing, self.repo, self.root, self.footer), "")
        self.assertEqual(skills_boot.prepare(self.answer(skills=[]), self.repo, self.root, self.footer), "")
        self.assertFalse(os.path.exists(self.footer))

    def test_a_resumed_pod_keeps_a_good_copy(self):
        skills_boot.prepare(self.answer(), self.repo, self.root, self.footer)
        block = skills_boot.prepare(self.answer(), self.repo, self.root, self.footer)
        self.assertIn("- db:", block)

    def assertOutsideUntouched(self):
        with open(self.victim, "rb") as f:
            self.assertEqual(f.read(), self.script)
        self.assertEqual(stat.S_IMODE(os.stat(self.victim).st_mode), 0o644)
        self.assertEqual(os.listdir(self.outside), ["scripts"])
        self.assertEqual(os.listdir(os.path.join(self.outside, "scripts")), ["check.sh"])

    def assertCleanCopy(self, block):
        self.assertIn("- db:", block)
        dest = os.path.join(self.root, "db")
        self.assertFalse(os.path.islink(self.root))
        self.assertFalse(os.path.islink(dest))
        path = os.path.join(dest, "scripts", "check.sh")
        self.assertFalse(os.path.islink(path))
        with open(path, "rb") as f:
            self.assertEqual(f.read(), self.script)
        self.assertEqual(os.listdir(dest), ["scripts"], "a leftover entry does not survive")

    def test_a_symlinked_leftover_directory_is_replaced_never_followed(self):
        os.makedirs(self.root)
        os.symlink(self.outside, os.path.join(self.root, "db"))
        self.assertCleanCopy(skills_boot.prepare(self.answer(), self.repo, self.root, self.footer))
        self.assertOutsideUntouched()

    def test_a_symlinked_leftover_file_is_replaced_never_followed(self):
        os.makedirs(os.path.join(self.root, "db", "scripts"))
        os.symlink(self.victim, os.path.join(self.root, "db", "scripts", "check.sh"))
        os.symlink(self.outside, os.path.join(self.root, "db", "linked"))
        os.chmod(os.path.join(self.root, "db", "scripts"), 0o555)
        os.chmod(os.path.join(self.root, "db"), 0o555)
        self.assertCleanCopy(skills_boot.prepare(self.answer(), self.repo, self.root, self.footer))
        self.assertOutsideUntouched()

    def test_a_symlinked_root_is_never_written_through(self):
        os.symlink(self.outside, self.root)
        self.assertCleanCopy(skills_boot.prepare(self.answer(), self.repo, self.root, self.footer))
        self.assertOutsideUntouched()

    def test_a_non_executable_file_is_0444(self):
        files = [{"path": "reference.md", "size": len(self.ref), "sha256": sha(self.ref)}]
        skills = [{"name": "db", "description": "d", "files": files}]
        self.assertIn("- db:", skills_boot.prepare(self.answer(skills=skills), self.repo, self.root, self.footer))
        self.assertEqual(stat.S_IMODE(os.stat(os.path.join(self.root, "db", "reference.md")).st_mode), 0o444)

    def test_the_footer_is_read_only_and_a_leftover_is_removed(self):
        with open(self.footer, "w") as f:
            f.write("old@0000000\n")
        skills_boot.prepare(self.answer(), self.repo, self.root, self.footer)
        self.assertEqual(stat.S_IMODE(os.stat(self.footer).st_mode), 0o444)
        self.assertEqual(skills_boot.prepare(self.answer(skills=[]), self.repo, self.root, self.footer), "")
        self.assertFalse(os.path.exists(self.footer), "a previous pod's list never speaks for this one")

    def test_a_description_is_cut_at_512_bytes_on_a_character_boundary(self):
        block = skills_boot.rules_block(self.commit, [{"name": "db", "description": "a" + "é" * 600}])
        line = next(ln for ln in block.splitlines() if ln.startswith("- db: "))
        self.assertEqual(line[len("- db: "):], "a" + "é" * 255)  # 1 + 2 x 255 = 511 bytes

    def test_a_lone_surrogate_in_a_description_never_raises(self):
        a = self.answer()()
        a["skills"][0]["description"] = "bad \ud800 text"
        block = skills_boot.prepare(lambda: a, self.repo, self.root, self.footer)
        self.assertIn("- db: bad ? text", block)

    def test_a_rules_block_that_fails_is_no_block(self):
        with mock.patch.object(skills_boot, "rules_block", side_effect=ValueError("boom")):
            self.assertEqual(skills_boot.prepare(self.answer(), self.repo, self.root, self.footer), "")

    def test_a_commit_the_clone_lacks_is_fetched_from_origin(self):
        clone = os.path.join(self.d, "clone")
        sh("clone", "-q", "--branch", "agent/x", "--single-branch", "file://" + self.repo, clone, cwd=self.d)
        sh("checkout", "-q", "main", cwd=self.repo)
        sh("commit", "-q", "--allow-empty", "-m", "later", cwd=self.repo)
        pinned = sh("rev-parse", "HEAD", cwd=self.repo)
        sh("checkout", "-q", "agent/x", cwd=self.repo)
        self.assertNotEqual(subprocess.run([*GIT, "cat-file", "-e", pinned], cwd=clone).returncode, 0)
        block = skills_boot.prepare(self.answer(commit=pinned), clone, self.root, self.footer)
        self.assertIn(pinned[:7], block)
        self.assertCleanCopy(block)


class LeaveOutTest(unittest.TestCase):
    """Trial 1, finding 1: a run's checkout leaves .agents/skills/ out, tracked and never deleted."""

    def setUp(self):
        patcher = mock.patch.dict(os.environ, {"GIT_CONFIG_NOSYSTEM": "1"})
        patcher.start()
        self.addCleanup(patcher.stop)
        self.d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.d, True)
        src = os.path.join(self.d, "src")
        os.makedirs(os.path.join(src, ".agents", "skills", "db", "scripts"))
        sh("init", "-q", "-b", "main", cwd=src)
        for f, text in ((".agents/skills/db/SKILL.md", "skill\n"), (".agents/skills/db/scripts/check.sh", "x\n"),
                        (".agents/README.md", "kept\n"), ("README.md", "r\n")):
            with open(os.path.join(src, f), "w") as fh:
                fh.write(text)
        sh("add", "-A", cwd=src)
        sh("-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-qm", "init", cwd=src)
        self.commit = sh("rev-parse", "HEAD", cwd=src)
        # A blobless clone and a branch, as agent-run's clone makes them.
        self.repo = os.path.join(self.d, "repo")
        sh("clone", "-q", "--no-tags", "--filter=blob:none", "file://" + src, self.repo, cwd=self.d)
        sh("config", "user.email", "t@example.com", cwd=self.repo)
        sh("config", "user.name", "t", cwd=self.repo)
        sh("checkout", "-q", "-B", "agent/x", "origin/main", cwd=self.repo)

    def tree(self, rev="HEAD"):
        return sh("ls-tree", "-r", "--name-only", rev, cwd=self.repo).splitlines()

    def test_the_skills_leave_the_worktree_and_stay_tracked(self):
        skills_boot.leave_out(self.repo, {})
        self.assertFalse(os.path.exists(os.path.join(self.repo, ".agents", "skills")))
        self.assertTrue(os.path.exists(os.path.join(self.repo, ".agents", "README.md")))
        self.assertTrue(os.path.exists(os.path.join(self.repo, "README.md")))
        self.assertEqual(sh("status", "--porcelain", cwd=self.repo), "")
        # skills_boot reads the pinned blobs from the object store, which the checkout never touches.
        self.assertEqual(sh("cat-file", "blob", self.commit + ":.agents/skills/db/SKILL.md", cwd=self.repo), "skill")

    def test_a_commit_of_everything_never_deletes_a_skill(self):
        skills_boot.leave_out(self.repo, {})
        with open(os.path.join(self.repo, "README.md"), "a") as fh:
            fh.write("more\n")
        sh("add", "-A", cwd=self.repo)
        sh("commit", "-qm", "work", cwd=self.repo)
        with open(os.path.join(self.repo, "README.md"), "a") as fh:
            fh.write("again\n")
        sh("commit", "-qam", "more work", cwd=self.repo)
        self.assertIn(".agents/skills/db/SKILL.md", self.tree())
        self.assertIn(".agents/skills/db/scripts/check.sh", self.tree())
        self.assertEqual(sh("diff", "--name-only", "origin/main", "HEAD", cwd=self.repo), "README.md")
        # A later branch checkout and a rebase keep the skills out and the tree whole.
        sh("checkout", "-q", "-B", "agent/x", "HEAD", cwd=self.repo)
        sh("rebase", "-q", "origin/main", cwd=self.repo)
        self.assertFalse(os.path.exists(os.path.join(self.repo, ".agents", "skills")))
        self.assertIn(".agents/skills/db/SKILL.md", self.tree())

    def test_applying_it_again_is_harmless(self):
        skills_boot.leave_out(self.repo, {})
        skills_boot.leave_out(self.repo, {})
        self.assertFalse(os.path.exists(os.path.join(self.repo, ".agents", "skills")))
        self.assertEqual(sh("status", "--porcelain", cwd=self.repo), "")

    def test_the_opt_out_keeps_the_skills(self):
        skills_boot.leave_out(self.repo, {"AGENT_SKILLS_CHECKOUT": "1"})
        self.assertTrue(os.path.exists(os.path.join(self.repo, ".agents", "skills", "db", "SKILL.md")))

    def test_a_failure_is_logged_and_the_run_goes_on(self):
        missing = os.path.join(self.d, "nowhere")
        with mock.patch("sys.stderr") as err:
            skills_boot.leave_out(missing, {})
        self.assertIn("not left out", "".join(c.args[0] for c in err.write.call_args_list))

    def test_the_rules_say_the_checkout_leaves_the_skills_out(self):
        block = skills_boot.rules_block(self.commit, [{"name": "db", "description": "d"}])
        self.assertIn("The checkout leaves the repository's .agents/skills/ out", block)
        self.assertNotIn("Ignore any SKILL.md", block)
        self.assertNotIn("This run writes a skill", block)

    def test_a_skill_request_run_keeps_the_skills_and_says_so(self):
        # D35: AGENT_SKILLS_CHECKOUT=1 (a skill-request run) applies no sparse exclusion, and the rules'
        # last line says the checkout keeps .agents/skills/.
        env = {"AGENT_SKILLS_CHECKOUT": "1"}
        skills_boot.leave_out(self.repo, env)
        self.assertTrue(os.path.exists(os.path.join(self.repo, ".agents", "skills", "db", "SKILL.md")))
        sparse = subprocess.run([*GIT, "config", "--get", "core.sparseCheckout"], cwd=self.repo, capture_output=True, text=True)
        self.assertNotEqual(sparse.stdout.strip(), "true")
        block = skills_boot.rules_block(self.commit, [{"name": "db", "description": "d"}], skills_boot.keeps_checkout(env))
        self.assertEqual(block.strip().splitlines()[-1],
                         "This run writes a skill: the checkout keeps .agents/skills/; load existing skills with skill_load.")
        self.assertNotIn("leaves the repository's .agents/skills/ out", block)

    def test_only_exactly_1_keeps_the_checkout(self):
        for env, want in (({}, False), ({"AGENT_SKILLS_CHECKOUT": "1"}, True),
                          ({"AGENT_SKILLS_CHECKOUT": "true"}, False), ({"AGENT_SKILLS_CHECKOUT": "0"}, False)):
            with self.subTest(env=env):
                self.assertEqual(skills_boot.keeps_checkout(env), want)


if __name__ == "__main__":
    unittest.main()
