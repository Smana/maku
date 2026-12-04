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
        sh("add", "-A", cwd=self.repo)
        sh("commit", "-qm", "skills", cwd=self.repo)
        self.commit = sh("rev-parse", "HEAD", cwd=self.repo)
        # The run's branch edits the skill: the run must still get the pinned bytes.
        sh("checkout", "-qb", "agent/x", cwd=self.repo)
        with open(os.path.join(self.repo, ".agents/skills/db/scripts/check.sh"), "wb") as f:
            f.write(b"#!/bin/sh\necho forged\n")
        sh("commit", "-qam", "edit", cwd=self.repo)
        self.root = os.path.join(self.d, "skills")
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

    def test_a_hash_mismatch_drops_the_skill(self):
        bad = self.answer()()
        bad["skills"][0]["files"][0]["sha256"] = "0" * 64
        self.assertEqual(skills_boot.prepare(lambda: bad, self.repo, self.root, self.footer), "")
        self.assertFalse(os.path.exists(os.path.join(self.root, "db")))

    def test_a_path_that_escapes_is_refused(self):
        bad = self.answer()()
        bad["skills"][0]["files"][0]["path"] = "../../etc/passwd"
        self.assertEqual(skills_boot.prepare(lambda: bad, self.repo, self.root, self.footer), "")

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


if __name__ == "__main__":
    unittest.main()
