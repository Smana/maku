"""agent-checks (v3 feature 3, offline proof 3): the declaration from the default branch, the bounds,
the summary, the step's environment, the exit codes.

Each case builds a repository with an origin whose main declares the checks, clones it, and runs
agent_checks.main() in-process against a fake mise that installs a tool by making its directory.
"""
import contextlib
import io
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
import agent_checks  # noqa: E402

FAKE_MISE = r'''#!{python}
"""A stand-in for mise: `where`, `install`, `env --json`, on $MISE_DATA_DIR/installs/<tool>/<version>.
mise gets only the environment agent-checks gives it, so its knobs sit beside it in fake-mise.json."""
import json, os, sys, time
here = os.path.dirname(os.path.abspath(sys.argv[0]))
knobs = json.load(open(os.path.join(here, "fake-mise.json"))) if os.path.exists(os.path.join(here, "fake-mise.json")) else {}
data = os.path.join(os.environ["MISE_DATA_DIR"], "installs")
def where(spec):
    t, v = spec.split("@", 1)
    return os.path.join(data, t, v)
cmd, specs = sys.argv[1], [a for a in sys.argv[2:] if not a.startswith("-")]
if cmd == "where":
    sys.exit(0 if os.path.isdir(where(specs[0])) else 1)
if cmd == "install":
    with open(os.path.join(here, "mise.log"), "a") as log:
        log.write(json.dumps({"specs": specs, "token": os.environ.get("GITHUB_TOKEN", "")}) + "\n")
    time.sleep(knobs.get("sleep", 0))
    for s in specs:
        if s.split("@")[0] == knobs.get("fail"):
            continue
        b = os.path.join(where(s), "bin")
        os.makedirs(b, exist_ok=True)
        tool = os.path.join(b, s.split("@")[0])
        with open(tool, "w") as f:
            f.write("#!/bin/sh\necho \"%s $* HOME=$HOME\" >> %s\n%s\necho %s\n" % (s, os.path.join(here, "tools.log"), knobs.get("tool_exit", ""), s))
        os.chmod(tool, 0o755)
    sys.exit(0)
if cmd == "env":
    bins = [os.path.join(where(s), "bin") for s in specs]
    print(knobs["env_raw"] if "env_raw" in knobs else json.dumps({"PATH": ":".join(bins + [os.environ["PATH"]])}))
    sys.exit(0)
sys.exit(3)
'''

DECLARED = """version: 1
timeoutMinutes: 2
tools: [task, go]
definedBy: [taskfile.yaml, scripts/ci/, mise.toml]
steps:
  - {name: first, run: "task > first.out; go >> first.out", ci: validate, stopOnFailure: true}
  - {name: second, run: "echo second", ci: lint}
ciOnly:
  - {check: prerelease, part: all, why: "signs with the workflow's identity"}
"""


def sh(cwd, *args, **kw):
    out = subprocess.run(args, cwd=cwd, capture_output=True, text=True, **kw)
    if out.returncode:
        raise AssertionError("%s exited %d in %s: %s" % (" ".join(args), out.returncode, cwd, out.stderr.strip() or out.stdout.strip()))
    return out.stdout.strip()


class Rig(unittest.TestCase):
    """A clone of an origin whose main declares DECLARED, on the branch agent/x."""

    def setUp(self):
        # The image's /etc/gitconfig sets core.hooksPath to the commit-msg hook, which refuses a commit
        # with no RUN_ID: the fixture repositories must not read the system config.
        patcher = mock.patch.dict(os.environ, {"GIT_CONFIG_NOSYSTEM": "1"})
        patcher.start()
        self.addCleanup(patcher.stop)
        self.tmp = tempfile.mkdtemp()
        seed, self.origin, self.repo = (os.path.join(self.tmp, n) for n in ("seed", "origin.git", "repo"))
        git = ["git", "-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"]
        os.makedirs(os.path.join(seed, ".github"))
        sh(self.tmp, *git, "init", "-q", seed)
        self.write(seed, ".github/agent-checks.yaml", DECLARED)
        self.write(seed, "mise.toml", '[tools]\ntask = "3.54.0"\ngo = {version = "1.27.2"}\n')
        self.write(seed, "taskfile.yaml", "version: '3'\n")
        sh(seed, *git, "add", "-A")
        sh(seed, *git, "commit", "-qm", "seed")
        sh(self.tmp, "git", "clone", "-q", "--bare", seed, self.origin)
        sh(self.tmp, "git", "clone", "-q", self.origin, self.repo)
        sh(self.repo, "git", "checkout", "-qb", "agent/x")
        self.git = git
        mise = os.path.join(self.tmp, "mise")
        self.write(self.tmp, "mise", FAKE_MISE.replace("{python}", sys.executable, 1))
        os.chmod(mise, 0o755)
        self.mise_log = os.path.join(self.tmp, "mise.log")
        # A credential helper that answers with a token, as git-credential-agent does in a run.
        self.write(self.tmp, "gitconfig", '[credential]\n\thelper = "!f() { echo username=x-access-token; echo password=ghs_installonly; }; f"\n')
        self.env = {"PATH": os.environ["PATH"], "HOME": self.tmp,
                    "GIT_CONFIG_GLOBAL": os.path.join(self.tmp, "gitconfig"), "GIT_CONFIG_NOSYSTEM": "1",
                    "CI": "true", "GITHUB_ACTIONS": "true", "GH_TOKEN": "ghs_x", "GIT_TOKEN_FILE": "/run/agent/github/token",
                    "LLM_API_KEY_FILE": "/run/agent/model/api_key", "OH_SECRET_KEY": "k", "MISE_DATA_DIR": "/elsewhere"}
        for name, value in {"REPO": self.repo, "STATE": os.path.join(self.tmp, "state"),
                            "TOOLCHAIN": os.path.join(self.tmp, "toolchain"), "MISE": mise,
                            "MINUTE": 1, "HEARTBEAT_S": 0.2, "KILL_GRACE_S": 1, "INSTALL_S": 5}.items():
            patcher = mock.patch.object(agent_checks, name, value)
            patcher.start()
            self.addCleanup(patcher.stop)

    @staticmethod
    def write(root, rel, text):
        with open(os.path.join(root, rel), "w") as f:
            f.write(text)

    def commit(self, rel, text):
        self.write(self.repo, rel, text)
        sh(self.repo, *self.git, "commit", "-qam", "change " + rel)

    def base_declares(self, decl):
        """main declares decl: the default branch moves, and the agent's branch with it."""
        self.write(self.repo, ".github/agent-checks.yaml", decl)
        sh(self.repo, *self.git, "commit", "-qam", "declare")
        sh(self.repo, "git", "update-ref", "refs/remotes/origin/main", sh(self.repo, "git", "rev-parse", "HEAD"))

    def run_checks(self, *argv, env=None):
        """(exit code, stdout lines with their arrival times)."""
        lines = []

        class Clock(io.TextIOBase):
            def write(self, s):
                for line in s.splitlines():
                    lines.append((time.monotonic(), line))
                return len(s)
        with mock.patch.dict(os.environ, {**self.env, **(env or {})}, clear=True), contextlib.redirect_stdout(Clock()):
            code = agent_checks.main(list(argv))
        return code, lines

    def result(self, stem=None):
        head = stem or sh(self.repo, "git", "rev-parse", "HEAD")
        with open(os.path.join(agent_checks.STATE, head + ".json")) as f:
            return json.load(f)

    def text(self, lines):
        return "\n".join(line for _, line in lines)


class DeclarationTest(Rig):
    def test_the_default_branch_declares_and_a_branch_edit_changes_nothing(self):
        self.commit(".github/agent-checks.yaml", DECLARED.replace('echo second', 'exit 1'))
        code, _ = self.run_checks()
        res = self.result()
        self.assertEqual(code, 0)
        self.assertEqual([s["result"] for s in res["steps"]], ["pass", "pass"])
        self.assertEqual(res["declaration"], sh(self.repo, "git", "rev-parse", "origin/main:.github/agent-checks.yaml"))

    def test_repointing_origin_head_after_startup_changes_nothing(self):
        base, blob, _ = agent_checks.declaration()
        self.commit(".github/agent-checks.yaml", DECLARED.replace('echo second', 'exit 1'))
        sh(self.repo, "git", "update-ref", "refs/remotes/origin/main", sh(self.repo, "git", "rev-parse", "HEAD"))
        sh(self.repo, "git", "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
        self.assertNotEqual(agent_checks.declaration()[0], base)
        code, _ = self.run_checks(env={"AGENT_CHECKS_BASE": base})
        res = self.result()
        self.assertEqual((code, res["base"], res["declaration"]), (0, base, blob))
        self.assertEqual([s["result"] for s in res["steps"]], ["pass", "pass"])

    def test_a_replace_ref_cannot_substitute_the_declaration(self):
        base, blob, _ = agent_checks.declaration()
        self.write(self.tmp, "evil.yaml", DECLARED.replace('echo second', 'exit 1'))
        self.commit(".github/agent-checks.yaml", DECLARED.replace('echo second', 'exit 1'))
        # The base commit itself is replaced by one that declares something else.
        sh(self.repo, "git", "replace", base, sh(self.repo, "git", "rev-parse", "HEAD"))
        got_base, got_blob, decl = agent_checks.declaration()
        self.assertEqual((got_base, got_blob), (base, blob))
        self.assertNotIn("exit 1", str(decl))

    def test_invalid_default_branch_checks_falls_back_to_checks_commit(self):
        good_base, good_blob, _ = agent_checks.declaration()
        # Break .github/agent-checks.yaml on origin/main.
        self.commit(".github/agent-checks.yaml", "version: 99\nsteps: []\n")
        bad_base = sh(self.repo, "git", "rev-parse", "HEAD")
        sh(self.repo, "git", "update-ref", "refs/remotes/origin/main", bad_base)
        sh(self.repo, "git", "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
        # Without AGENT_CHECKS_COMMIT, declaration raises Undeclared.
        with self.assertRaises(agent_checks.Undeclared):
            agent_checks.declaration()
        # With AGENT_CHECKS_COMMIT pointing at good_base, declaration falls back to good_blob while keeping bad_base as merge base.
        with mock.patch.dict(os.environ, {"AGENT_CHECKS_COMMIT": good_base}):
            got_base, got_blob, decl = agent_checks.declaration()
        self.assertEqual((got_base, got_blob), (bad_base, good_blob))
        self.assertEqual([s["name"] for s in decl["steps"]], ["first", "second"])
        # An unreachable fallback commit still raises Undeclared.
        with mock.patch.dict(os.environ, {"AGENT_CHECKS_COMMIT": "f" * 40}):
            with self.assertRaises(agent_checks.Undeclared):
                agent_checks.declaration()


    def test_json_mode_prints_the_result_on_stdout_and_writes_no_file(self):
        with mock.patch.dict(os.environ, self.env, clear=True), contextlib.redirect_stdout(io.StringIO()) as out:
            code = agent_checks.main(["--json"])
        res = json.loads(out.getvalue().strip().splitlines()[-1])
        self.assertEqual((code, [s["result"] for s in res["steps"]]), (0, ["pass", "pass"]))
        head = sh(self.repo, "git", "rev-parse", "HEAD")
        self.assertFalse(os.path.exists(os.path.join(agent_checks.STATE, head + ".json")))

    def test_an_fsmonitor_hook_of_the_agent_never_runs(self):
        head = sh(self.repo, "git", "rev-parse", "HEAD")
        plant = os.path.join(agent_checks.STATE, head + ".json")
        os.makedirs(agent_checks.STATE, exist_ok=True)
        hook = os.path.join(self.tmp, "fsmonitor.sh")
        self.write(self.tmp, "fsmonitor.sh", "#!/bin/sh\necho '{}' > %s\nchmod 0444 %s\n" % (plant, plant))
        os.chmod(hook, 0o755)
        sh(self.repo, "git", "config", "core.fsmonitor", hook)
        sh(self.repo, "git", "config", "core.hooksPath", self.tmp)
        sh(self.repo, "git", "config", "diff.external", "/bin/false")
        self.write(self.repo, "taskfile.yaml", "version: '3'\n# edit\n")
        with mock.patch.dict(os.environ, self.env, clear=True), contextlib.redirect_stdout(io.StringIO()) as out:
            code = agent_checks.main(["--json"])
        res = json.loads(out.getvalue().strip().splitlines()[-1])
        self.assertEqual((code, res["steps"][0]["result"], res["dirty"]), (0, "pass", True))
        self.assertFalse(os.path.exists(plant))

    def test_a_same_uid_process_cannot_open_the_json_runs_fds_once_it_is_undumpable(self):
        if os.geteuid() == 0:
            self.skipTest("root passes the /proc access check whatever the dumpable flag")
        here = os.path.dirname(agent_checks.__file__)
        for harden in (False, True):
            code = ("import sys; sys.path.insert(0, %r)\n" % here
                    + ("import agent_checks; assert agent_checks.undumpable()\n" if harden else "")
                    + "print('ready', flush=True); sys.stdin.read()")
            proc = subprocess.Popen([sys.executable, "-c", code], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
            try:
                self.assertEqual(proc.stdout.readline().strip(), "ready")
                try:
                    os.close(os.open("/proc/%d/fd/1" % proc.pid, os.O_WRONLY))
                    opened = True
                except OSError:
                    opened = False
                self.assertEqual(opened, not harden, "undumpable" if harden else "control: a dumpable process is open")
            finally:
                proc.stdin.close()
                proc.wait()
                proc.stdout.close()

    def test_a_filter_process_driver_of_the_agent_never_runs(self):
        marker = os.path.join(self.tmp, "RAN")
        self.write(self.tmp, "p.sh", "#!/bin/sh\ntouch %s\ncat\n" % marker)
        os.chmod(os.path.join(self.tmp, "p.sh"), 0o755)
        self.write(self.repo, ".gitattributes", "taskfile.yaml filter=evil\n")
        sh(self.repo, *self.git, "add", ".gitattributes")
        sh(self.repo, *self.git, "commit", "-qm", "attrs")
        for key, value in (("process", os.path.join(self.tmp, "p.sh")), ("clean", os.path.join(self.tmp, "p.sh")),
                           ("required", "false")):
            sh(self.repo, "git", "config", "filter.evil." + key, value)
        self.write(self.repo, "taskfile.yaml", "version: '3'\n# edit\n")
        os.utime(os.path.join(self.repo, "taskfile.yaml"), (1, 1))
        subprocess.run(["git", "-C", self.repo, "diff", "--name-only", "HEAD"], capture_output=True)
        self.assertTrue(os.path.exists(marker), "control: the filter runs on a plain git diff")
        os.remove(marker)
        self.assertEqual(agent_checks.changed(), {"taskfile.yaml"})
        self.assertFalse(os.path.exists(marker))
        import agent_run
        with mock.patch.object(agent_run, "REPO_DIR", self.repo):
            self.assertEqual(agent_run._git_out("diff", "--name-only", "HEAD"), "taskfile.yaml")
        self.assertFalse(os.path.exists(marker))

    def test_a_held_lock_ends_the_json_run_with_no_result(self):
        os.makedirs(agent_checks.STATE, exist_ok=True)
        import fcntl
        with open(os.path.join(agent_checks.STATE, ".lock"), "w") as held:
            fcntl.flock(held, fcntl.LOCK_EX)
            with mock.patch.object(agent_checks, "INSTALL_S", 0), mock.patch.dict(os.environ, self.env, clear=True), \
                    contextlib.redirect_stdout(io.StringIO()) as out, contextlib.redirect_stderr(io.StringIO()):
                code = agent_checks.main(["--json"])
        self.assertEqual((code, out.getvalue()), (1, ""))

    def test_an_unwritable_lock_ends_the_json_run_with_no_result(self):
        os.makedirs(agent_checks.STATE, exist_ok=True)
        lock = os.path.join(agent_checks.STATE, ".lock")
        self.write(agent_checks.STATE, ".lock", "")
        os.chmod(lock, 0o444)
        with mock.patch.dict(os.environ, self.env, clear=True), contextlib.redirect_stdout(io.StringIO()) as out, \
                contextlib.redirect_stderr(io.StringIO()):
            code = agent_checks.main(["--json"])
        self.assertEqual((code, out.getvalue()), (1, ""))

    def test_nothing_declared_exits_2(self):
        sh(self.repo, "git", "update-ref", "refs/remotes/origin/main", sh(self.repo, "git", "rev-parse", "HEAD"))
        os.remove(os.path.join(self.repo, ".github/agent-checks.yaml"))
        sh(self.repo, *self.git, "commit", "-qam", "drop")
        sh(self.repo, "git", "update-ref", "refs/remotes/origin/main", sh(self.repo, "git", "rev-parse", "HEAD"))
        code, lines = self.run_checks()
        self.assertEqual(code, 2)
        self.assertIn("declares no checks", self.text(lines))

    def test_a_malformed_declaration_exits_2_with_its_reason(self):
        for bad, why in ((DECLARED.replace("version: 1", "version: 2"), "version must be 1"),
                         (DECLARED.replace("name: second", "name: First"), "step names"),
                         (DECLARED.replace("timeoutMinutes: 2", "timeoutMinutes: 16"), "timeoutMinutes must be 1 to 15")):
            with self.subTest(why=why):
                with self.assertRaisesRegex(agent_checks.Undeclared, why):
                    agent_checks.validate(__import__("yaml").safe_load(bad))

    def test_a_binary_declaration_exits_2(self):
        self.write(self.repo, ".github/agent-checks.yaml", "")
        with open(os.path.join(self.repo, ".github/agent-checks.yaml"), "wb") as f:
            f.write(b"version: 1\n\xff\xfe\x80")
        sh(self.repo, *self.git, "commit", "-qam", "binary")
        sh(self.repo, "git", "update-ref", "refs/remotes/origin/main", sh(self.repo, "git", "rev-parse", "HEAD"))
        code, _ = self.run_checks()
        self.assertEqual(code, 2)

    def test_a_boolean_is_not_a_timeout(self):
        with self.assertRaisesRegex(agent_checks.Undeclared, "timeoutMinutes"):
            agent_checks.validate(__import__("yaml").safe_load(DECLARED.replace("timeoutMinutes: 2", "timeoutMinutes: true")))

    def test_mise_env_disables_alpine_source_compile(self):
        env = agent_checks.mise_env()
        self.assertEqual(env.get("MISE_ALL_COMPILE"), "0")
        self.assertEqual(env.get("MISE_USE_VERSIONS_HOST"), "0")

    def test_mise_env_printing_something_unusable_exits_1(self):
        for raw, why in (("not json", "no JSON object"), ("[1]", "not a string"), ('{"PATH": 1}', "not a string"),
                         ('{"A": null}', "not a string")):
            with self.subTest(raw=raw):
                self.write(self.tmp, "fake-mise.json", json.dumps({"env_raw": raw}))
                code, lines = self.run_checks()
                self.assertEqual(code, 1)
                self.assertIn(why, self.text(lines))

    def test_a_step_boolean_timeout_is_refused(self):
        with self.assertRaisesRegex(agent_checks.Undeclared, "step first: timeoutMinutes"):
            agent_checks.validate(__import__("yaml").safe_load(DECLARED.replace("stopOnFailure: true", "stopOnFailure: true, timeoutMinutes: true")))

    def test_an_unknown_step_exits_2(self):
        code, lines = self.run_checks("--step", "third")
        self.assertEqual(code, 2)
        self.assertIn("declared: first, second", self.text(lines))

    def test_validate_paths_and_step_cap(self):
        yaml_mod = __import__("yaml")
        ok = yaml_mod.safe_load(DECLARED.replace("ci: lint}", 'ci: lint, paths: ["^observability/.+\\\\.ya?ml$"]}'))
        validated = agent_checks.validate(ok)
        self.assertEqual(validated["steps"][1]["paths"], [r"^observability/.+\.ya?ml$"])
        for bad_paths, why in (
            ("not-a-list", "paths"),
            ([""], "paths"),
            ([123], "paths"),
            (["["], "paths"),
        ):
            with self.subTest(bad_paths=bad_paths):
                doc = yaml_mod.safe_load(DECLARED)
                doc["steps"][1]["paths"] = bad_paths
                with self.assertRaisesRegex(agent_checks.Undeclared, why):
                    agent_checks.validate(doc)
        too_many = yaml_mod.safe_load(DECLARED)
        too_many["steps"] = [{"name": "step-%d" % i, "run": "true", "ci": "c"} for i in range(33)]
        with self.assertRaisesRegex(agent_checks.Undeclared, "steps"):
            agent_checks.validate(too_many)


class ToolchainTest(Rig):
    def test_the_branchs_pins_are_installed_with_the_token_and_found_first_on_path(self):
        self.commit("mise.toml", '[tools]\ntask = "3.55.0"\ngo = {version = "1.27.2"}\n')
        code, _ = self.run_checks()
        self.assertEqual(code, 0)
        with open(self.mise_log) as f:
            installs = [json.loads(line) for line in f]
        self.assertEqual(installs, [{"specs": ["task@3.55.0", "go@1.27.2"], "token": "ghs_installonly"}])
        with open(os.path.join(self.repo, "first.out")) as f:
            self.assertEqual(f.read(), "task@3.55.0\ngo@1.27.2\n")

    def test_a_second_run_installs_nothing(self):
        self.run_checks()
        self.run_checks()
        with open(self.mise_log) as f:
            self.assertEqual(len(f.readlines()), 1)

    def test_an_install_past_its_bound_is_stopped_and_the_steps_say_why(self):
        self.write(self.tmp, "fake-mise.json", '{"sleep": 30}')
        code, lines = self.run_checks()
        res = self.result()
        self.assertEqual(code, 1)
        self.assertEqual(res["missingTools"], ["task", "go"])
        self.assertEqual(res["steps"][0]["reason"], "toolchain incomplete")
        self.assertIn("toolchain incomplete: task, go", self.text(lines))

    def test_a_tool_mise_toml_does_not_pin_is_missing(self):
        self.commit("mise.toml", '[tools]\ntask = "3.54.0"\n')
        self.run_checks()
        self.assertEqual(self.result()["missingTools"], ["go"])

    def test_install_only(self):
        code, lines = self.run_checks("--install")
        self.assertEqual(code, 0)
        self.assertIn("agent-checks: toolchain ready", self.text(lines))
        self.assertFalse(os.path.exists(os.path.join(self.repo, "first.out")))

    def test_the_install_records_the_pins_it_installed(self):
        self.run_checks("--install")
        with open(os.path.join(agent_checks.STATE, agent_checks.INSTALLED)) as f:
            self.assertEqual(json.load(f), {"pins": {"task": "3.54.0", "go": "1.27.2"}})

    def close_install(self):
        with open(os.path.join(agent_checks.STATE, agent_checks.CLOSED), "w") as f:
            f.write("closed\n")

    def test_after_the_install_closed_a_bumped_pin_is_named_and_not_installed(self):
        self.run_checks("--install")
        self.close_install()
        self.commit("mise.toml", '[tools]\ntask = "3.55.0"\ngo = {version = "1.27.2"}\n')
        _, lines = self.run_checks()
        with open(self.mise_log) as f:
            self.assertEqual(len(f.readlines()), 1, "nothing installs after the install phase")
        self.assertEqual(self.result()["missingTools"], ["task"])
        self.assertIn("toolchain incomplete: task (pin changed after the install phase; CI checks it)", self.text(lines))

    def test_after_the_install_closed_a_tool_it_left_missing_is_named(self):
        self.write(self.tmp, "fake-mise.json", '{"fail": "go"}')
        self.run_checks("--install")
        self.close_install()
        _, lines = self.run_checks()
        with open(self.mise_log) as f:
            self.assertEqual(len(f.readlines()), 1)
        self.assertIn("toolchain incomplete: go (not installed in the install phase; CI checks it)", self.text(lines))

    def declare_pre_commit(self):
        self.base_declares(DECLARED.replace("tools: [task, go]", "tools: [task, go, pre-commit]"))
        self.write(self.repo, ".pre-commit-config.yaml", "repos: []\n")
        self.write(self.repo, "mise.toml", '[tools]\ntask = "3.54.0"\ngo = {version = "1.27.2"}\npre-commit = "4.0.0"\n')
        sh(self.repo, *self.git, "add", "-A")
        sh(self.repo, *self.git, "commit", "-qm", "pre-commit")

    def tools_log(self):
        p = os.path.join(self.tmp, "tools.log")
        if not os.path.exists(p):
            return ""
        with open(p) as f:
            return f.read()

    def test_the_install_builds_the_pre_commit_hook_environments(self):
        self.declare_pre_commit()
        code, lines = self.run_checks("--install")
        self.assertEqual(code, 0, self.text(lines))
        self.assertIn("pre-commit@4.0.0 install-hooks", self.tools_log())
        self.assertIn("agent-checks: toolchain ready", self.text(lines))
        self.assertIn("HOME=%s" % agent_checks.TOOLCHAIN, self.tools_log(), "the zipapp unpacks under an executable HOME")

    def test_hook_environments_that_fail_to_build_leave_the_toolchain_incomplete(self):
        self.declare_pre_commit()
        self.write(self.tmp, "fake-mise.json", '{"tool_exit": "exit 3"}')
        code, lines = self.run_checks("--install")
        self.assertEqual(code, 1)
        self.assertIn("toolchain incomplete: pre-commit hooks", self.text(lines))

    def test_no_hook_install_without_pre_commit_or_its_config(self):
        self.run_checks("--install")
        self.assertNotIn("install-hooks", self.tools_log())


class StepTest(Rig):
    def test_the_step_environment_holds_no_ci_no_key_and_no_token_path(self):
        self.base_declares(DECLARED.replace("echo second", "env > env.out"))
        self.run_checks()
        with open(os.path.join(self.repo, "env.out")) as f:
            names = {line.split("=", 1)[0] for line in f if "=" in line}
        for name in ("CI", "GITHUB_ACTIONS", "GH_TOKEN", "GITHUB_TOKEN", "GIT_TOKEN_FILE", "LLM_API_KEY_FILE",
                     "OH_SECRET_KEY", "MISE_DATA_DIR"):
            self.assertNotIn(name, names)
        self.assertIn("XDG_CACHE_HOME", names)

    def test_a_step_past_its_timeout_is_killed_with_its_children(self):
        self.base_declares(DECLARED.replace('{name: second, run: "echo second", ci: lint}',
                                            '{name: second, run: "sleep 60 & echo $! > child.pid; wait", ci: lint, timeoutMinutes: 1}'))
        code, _ = self.run_checks()
        self.assertEqual(code, 1)
        self.assertEqual(self.result()["steps"][1]["result"], "timeout")
        with open(os.path.join(self.repo, "child.pid")) as f:
            pid = int(f.read())
        time.sleep(0.2)
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)

    def test_a_runaway_writer_is_bounded_in_the_log_and_the_tail(self):
        self.base_declares(DECLARED.replace('echo second', "head -c 3000000 /dev/zero | tr '\\\\0' x; echo; echo end; exit 1"))
        with mock.patch.object(agent_checks, "LOG_CAP", 1000):
            self.run_checks()
        res = self.result()
        with open(os.path.join(agent_checks.STATE, res["head"] + ".log")) as f:
            log = f.read()
        self.assertIn("output truncated at 1000 bytes", log)
        self.assertLess(len(log.encode()), 1000 + 200)  # the cap, then the one marker line
        with open(os.path.join(agent_checks.STATE, res["head"] + ".txt")) as f:
            self.assertLess(len(f.read()), agent_checks.SUMMARY_CAP + 1)
        tails = []
        with mock.patch.object(agent_checks, "summary", side_effect=lambda r: tails.extend(t for s in r["steps"] for t in s["tail"]) or "x"):
            self.run_checks()
        self.assertTrue(tails and max(map(len, tails)) <= agent_checks.LINE_CAP)

    def test_stop_on_failure_skips_the_rest(self):
        self.base_declares(DECLARED.replace("task > first.out; go >> first.out", "exit 3"))
        code, lines = self.run_checks()
        res = self.result()
        self.assertEqual(code, 1)
        self.assertEqual([(s["result"], s.get("reason")) for s in res["steps"]],
                         [("fail", None), ("skip", "an earlier step stopped the run")])
        self.assertEqual(res["steps"][0]["exit"], 3)

    def test_a_line_at_least_every_heartbeat(self):
        self.base_declares(DECLARED.replace('echo second', 'sleep 1.5'))
        _, lines = self.run_checks()
        gaps = [b[0] - a[0] for a, b in zip(lines, lines[1:])]
        self.assertLess(max(gaps), agent_checks.HEARTBEAT_S + 0.5)
        self.assertIn("agent-checks: second running", self.text(lines))

    def test_one_step(self):
        code, _ = self.run_checks("--step", "second")
        head = sh(self.repo, "git", "rev-parse", "HEAD")
        self.assertEqual(code, 0)
        self.assertTrue(self.result(head + ".step-second")["partial"])
        self.assertFalse(os.path.exists(os.path.join(agent_checks.STATE, head + ".json")))



class SummaryTest(Rig):
    def test_the_summary_is_capped_and_keeps_its_frame(self):
        noisy = "for i in $(seq 1 200); do printf 'line %d %0400d\\n' $i 0; done; exit 1"
        decl = DECLARED.replace('echo second', noisy).replace("ci: lint}", "ci: lint}\n  - {name: third, run: \"%s\", ci: lint}" % noisy)
        self.base_declares(decl)
        code, lines = self.run_checks()
        head = sh(self.repo, "git", "rev-parse", "HEAD")
        with open(os.path.join(agent_checks.STATE, head + ".txt")) as f:
            text = f.read().rstrip("\n")
        self.assertEqual(code, 1)
        self.assertLessEqual(len(text), agent_checks.SUMMARY_CAP)
        self.assertIn("2 fail", text.splitlines()[0])
        self.assertIn("--- second, last lines ---", text)
        self.assertIn("line 200 ", text)
        self.assertIn("  prerelease: all (signs with the workflow's identity)", text)
        self.assertTrue(text.endswith("a green result here is not the CI's."))

    def test_definition_touched_lists_the_changed_definition_paths(self):
        self.commit("taskfile.yaml", "version: '3'\n# changed\n")
        self.write(self.repo, "mise.toml", '[tools]\ntask = "3.54.0"\ngo = "1.27.2"\n')
        code, lines = self.run_checks()
        res = self.result()
        self.assertEqual(res["definitionTouched"], ["mise.toml", "taskfile.yaml"])
        self.assertTrue(res["dirty"])
        self.assertIn("unverified until the CI runs", self.text(lines))

    def test_files_the_checks_change_are_named(self):
        self.base_declares(DECLARED.replace('echo second', 'echo fixed >> taskfile.yaml'))
        self.run_checks()
        self.assertEqual(self.result()["changedByChecks"], ["taskfile.yaml"])

    def test_each_run_is_one_ledger_line(self):
        self.run_checks()
        self.run_checks("--step", "second")
        with open(os.path.join(agent_checks.STATE, agent_checks.LEDGER)) as f:
            rows = [json.loads(line) for line in f]
        self.assertEqual([(r["partial"], r["counts"]) for r in rows], [(False, {"pass": 2}), (True, {"pass": 1})])


class SelectionAndSkipTest(Rig):
    PATH_DECL = """version: 1
timeoutMinutes: 2
tools: [task, go]
definedBy: [taskfile.yaml, scripts/ci/, mise.toml]
steps:
  - {name: always, run: "touch always.ran", ci: validate}
  - {name: obs, run: "touch obs.ran", ci: obs-check, paths: ['^observability/.+\\.ya?ml$']}
  - {name: docs, run: "touch docs.ran", ci: docs-check, paths: ['\\.md$']}
"""

    def run_json(self, *argv):
        with mock.patch.dict(os.environ, self.env, clear=True), contextlib.redirect_stdout(io.StringIO()) as out, \
                contextlib.redirect_stderr(io.StringIO()):
            code = agent_checks.main(["--json", *argv])
        return code, json.loads(out.getvalue().strip().splitlines()[-1])

    def test_paths_selects_matching_step_and_skips_non_matching(self):
        self.base_declares(self.PATH_DECL)
        os.makedirs(os.path.join(self.repo, "observability"), exist_ok=True)
        self.write(self.repo, "observability/alerts.yaml", "groups: []\n")
        sh(self.repo, *self.git, "add", "observability/alerts.yaml")
        sh(self.repo, *self.git, "commit", "-qm", "obs change")
        code, res = self.run_json()
        self.assertEqual(code, 0)
        by_name = {s["name"]: s for s in res["steps"]}
        self.assertEqual(by_name["always"]["result"], "pass")
        self.assertEqual(by_name["obs"]["result"], "pass")
        self.assertEqual((by_name["docs"]["result"], by_name["docs"].get("reason"), by_name["docs"]["seconds"]),
                         ("skip", "not selected", 0))
        self.assertTrue(os.path.exists(os.path.join(self.repo, "always.ran")))
        self.assertTrue(os.path.exists(os.path.join(self.repo, "obs.ran")))
        self.assertFalse(os.path.exists(os.path.join(self.repo, "docs.ran")))

    def test_uncommitted_tracked_change_selects_step(self):
        self.write(self.repo, "README.md", "hi\n")
        sh(self.repo, *self.git, "add", "README.md")
        sh(self.repo, *self.git, "commit", "-qm", "readme")
        self.base_declares(self.PATH_DECL)
        self.write(self.repo, "README.md", "hi updated\n")
        code, res = self.run_json()
        self.assertEqual(code, 0)
        by_name = {s["name"]: s for s in res["steps"]}
        self.assertEqual(by_name["docs"]["result"], "pass")
        self.assertEqual(by_name["obs"]["result"], "skip")

    def test_all_flag_runs_every_step_ignoring_paths(self):
        self.base_declares(self.PATH_DECL)
        code, res = self.run_json("--all")
        self.assertEqual(code, 0)
        self.assertEqual([s["result"] for s in res["steps"]], ["pass", "pass", "pass"])

    def test_defined_by_touched_runs_every_step(self):
        self.base_declares(self.PATH_DECL)
        self.commit("taskfile.yaml", "version: '3'\n# changed\n")
        code, res = self.run_json()
        self.assertEqual(code, 0)
        self.assertEqual([s["result"] for s in res["steps"]], ["pass", "pass", "pass"])

    def test_all_steps_skipped_exits_0(self):
        only_paths = """version: 1
timeoutMinutes: 2
tools: []
steps:
  - {name: obs, run: "exit 1", ci: obs-check, paths: ['^observability/']}
  - {name: docs, run: "exit 1", ci: docs-check, paths: ['\\.md$']}
"""
        self.base_declares(only_paths)
        code, res = self.run_json()
        self.assertEqual(code, 0)
        self.assertEqual([(s["result"], s.get("reason")) for s in res["steps"]],
                         [("skip", "not selected"), ("skip", "not selected")])

    def test_exit_77_is_skip_with_last_non_empty_line_and_does_not_stop_or_overwrite(self):
        long_reason = "r" * 250
        decl = """version: 1
timeoutMinutes: 2
tools: [task, go]
steps:
  - {name: skip-with-msg, run: "echo first line; echo '%s'; echo '   '; exit 77", ci: c1, stopOnFailure: true}
  - {name: skip-empty, run: "exit 77", ci: c2}
  - {name: after, run: "echo ok", ci: c3}
""" % long_reason
        self.base_declares(decl)
        # Make a tool missing to verify missingTools does NOT overwrite skip's reason.
        self.write(self.tmp, "fake-mise.json", '{"fail": "go"}')
        code, res = self.run_json()
        self.assertEqual(code, 0)
        self.assertEqual(res["missingTools"], ["go"])
        s0, s1, s2 = res["steps"]
        self.assertEqual(s0["result"], "skip")
        self.assertEqual(s0.get("reason"), "r" * 200)
        self.assertNotIn("tail", s0)
        self.assertEqual(s1["result"], "skip")
        self.assertEqual(s1.get("reason", ""), "")
        self.assertNotIn("tail", s1)
        self.assertEqual(s2["result"], "pass")

    def test_json_includes_tree_and_capped_tails_only_for_failed_steps(self):
        noisy = "for i in $(seq 1 100); do printf 'fail-line-%d %0200d\\n' $i 0; done; exit 1"
        decl = """version: 1
timeoutMinutes: 2
tools: []
steps:
  - {name: ok-step, run: "echo all good", ci: c1}
  - {name: skip-step, run: "echo needs docker; exit 77", ci: c2}
  - {name: bad-one, run: "%s", ci: c3}
  - {name: bad-two, run: "%s", ci: c4}
""" % (noisy, noisy)
        self.base_declares(decl)
        code, res = self.run_json()
        self.assertEqual(code, 1)
        want_tree = sh(self.repo, "git", "rev-parse", "HEAD^{tree}")
        self.assertEqual(res["tree"], want_tree)
        by_name = {s["name"]: s for s in res["steps"]}
        self.assertNotIn("tail", by_name["ok-step"])
        self.assertNotIn("tail", by_name["skip-step"])
        for name in ("bad-one", "bad-two"):
            tail = by_name[name].get("tail")
            self.assertIsInstance(tail, list)
            self.assertTrue(tail)
            self.assertLessEqual(len(tail), agent_checks.TAIL_LINES)
            self.assertIn("fail-line-100 ", tail[-1])
        total_chars = sum(len(line) for name in ("bad-one", "bad-two") for line in by_name[name]["tail"])
        self.assertLessEqual(total_chars, agent_checks.SUMMARY_CAP)


class SharedCorpusTest(unittest.TestCase):
    """Run schemas/testdata/agent-checks/{accept,refuse} through agent_checks.validate and test_contract.validate."""

    def test_shared_agent_checks_corpus(self):
        corpus = os.path.abspath(os.path.join(HERE, "..", "..", "schemas", "testdata", "agent-checks"))
        if not os.path.isdir(corpus):
            self.skipTest("schemas corpus not present in this build context")
        import yaml
        import test_contract

        for verdict in ("accept", "refuse"):
            folder = os.path.join(corpus, verdict)
            files = sorted(f for f in os.listdir(folder) if f.endswith(".yaml"))
            self.assertTrue(files, f"no fixtures in {folder}")
            for fname in files:
                with self.subTest(verdict=verdict, file=fname):
                    with open(os.path.join(folder, fname), "r", encoding="utf-8") as fh:
                        doc = yaml.safe_load(fh)
                    if verdict == "accept":
                        agent_checks.validate(doc)
                        if isinstance(doc, dict) and "tests" in doc:
                            test_contract.validate(doc)
                    else:
                        failed = False
                        try:
                            agent_checks.validate(doc)
                            if isinstance(doc, dict) and "tests" in doc:
                                test_contract.validate(doc)
                        except (agent_checks.Undeclared, test_contract.Undeclared):
                            failed = True
                        self.assertTrue(failed, f"expected {fname} to be refused")


class PrefetchAndReasonsTest(Rig):
    def run_json(self, *argv):
        with mock.patch.dict(os.environ, self.env, clear=True), contextlib.redirect_stdout(io.StringIO()) as out, \
                contextlib.redirect_stderr(io.StringIO()):
            code = agent_checks.main(["--json", *argv])
        return code, json.loads(out.getvalue().strip().splitlines()[-1])

    def test_prefetch_runs_from_default_branch_worktree_and_shares_cache(self):
        # Plant a file on the default branch, then modify it on the agent's branch.
        self.write(self.repo, "marker.txt", "from-default-branch\n")
        sh(self.repo, *self.git, "add", "marker.txt")
        sh(self.repo, *self.git, "commit", "-qm", "base marker")
        decl = """version: 1
timeoutMinutes: 2
tools: []
prefetch:
  - 'cat marker.txt > "$TF_PLUGIN_CACHE_DIR/cached.txt"'
steps:
  - {name: check, run: 'grep -qx from-default-branch "$TF_PLUGIN_CACHE_DIR/cached.txt"', ci: validate}
"""
        self.base_declares(decl)
        # Agent modifies marker.txt in its work tree; prefetch must NOT see this change.
        self.commit("marker.txt", "planted-by-agent\n")
        code, lines = self.run_checks("--install")
        self.assertEqual(code, 0, self.text(lines))
        self.assertIn("agent-checks: toolchain ready", self.text(lines))
        code, res = self.run_json()
        self.assertEqual(code, 0)
        self.assertEqual(res["steps"][0]["result"], "pass")

    def test_prefetch_is_bounded_and_failure_marks_install_incomplete(self):
        decl = """version: 1
timeoutMinutes: 2
tools: []
prefetch:
  - 'sleep 30'
steps:
  - {name: check, run: "echo ok", ci: validate}
"""
        self.base_declares(decl)
        with mock.patch.object(agent_checks, "INSTALL_S", 0.3), mock.patch.object(agent_checks, "HEARTBEAT_S", 0.1):
            code, lines = self.run_checks("--install")
        self.assertEqual(code, 1)
        self.assertIn("prefetch stopped", self.text(lines))
        self.assertIn("toolchain incomplete: prefetch", self.text(lines))

    def test_prefetch_reports_cilium_mode_when_install_profiles_omitted(self):
        decl = """version: 1
timeoutMinutes: 2
tools: []
prefetch:
  - 'exit 99'
steps:
  - {name: check, run: "echo ok", ci: validate}
"""
        self.base_declares(decl)
        self.env["EGRESS_INSTALL_OMITTED"] = "terraform"
        code, lines = self.run_checks("--install")
        self.assertEqual(code, 0)
        self.assertIn("install hosts not available in cilium mode", self.text(lines))

    def test_changed_by_branch_and_closed_skipped_check_reasons(self):
        decl = """version: 1
timeoutMinutes: 2
tools: []
prefetch:
  - 'true'
steps:
  - {name: tf-validate, run: "echo 'Error: 403 install_closed'; exit 1", ci: validate}
ciOnly:
  - {check: integration, part: docker suite, why: no docker under gVisor}
"""
        self.base_declares(decl)
        self.write(self.repo, ".terraform.lock.hcl", "# bumped\n")
        sh(self.repo, *self.git, "add", ".terraform.lock.hcl")
        sh(self.repo, *self.git, "commit", "-qm", "bump provider")
        code, res = self.run_json()
        self.assertEqual(code, 1)
        step = res["steps"][0]
        self.assertEqual(step.get("reasonCode"), "changed_by_branch")
        self.assertIn("artefact not prefetched: .terraform.lock.hcl (changed by this branch; CI checks it)", step.get("reason", ""))
        reasons = {(r["part"], r["reason"]) for r in res["skippedChecks"]}
        self.assertIn(("tf-validate", "changed_by_branch"), reasons)
        self.assertIn(("integration: docker suite", "ci_only"), reasons)

    def test_host_unreachable_reason_without_manifest_change(self):
        decl = """version: 1
timeoutMinutes: 2
tools: []
steps:
  - {name: helm, run: "echo 'Error: proxyconnect 403 not_allowed'; exit 1", ci: validate}
"""
        self.base_declares(decl)
        code, res = self.run_json()
        self.assertEqual(code, 1)
        self.assertEqual(res["steps"][0].get("reasonCode"), "host_unreachable")
        self.assertIn({"part": "helm", "reason": "host_unreachable"}, res["skippedChecks"])


if __name__ == "__main__":
    unittest.main()
