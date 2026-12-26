#!/agent-server/.venv/bin/python
"""agent-checks: the repository's fast checks, the CI's fast subset, run in the sandbox (v3 feature 3).

The repository declares them in .github/agent-checks.yaml, read from the clone's default branch
(refs/remotes/origin/HEAD), never from the agent's branch (RC2). The tools it lists are installed by
mise at the versions the work tree's mise.toml pins, into /workspace/.toolchain (RC1). Each step is a
`bash -c` line in /workspace/repo, in its own process group, with the agent's environment minus every
credential path (RC5). The result is evidence for the agent, the judge and the reviewer, never a
gate: the sandbox is the agent's to change, and the CI stays the only judge of a merge.

  agent-checks                every step; exit 0 when none failed, 1 otherwise, 2 when nothing is declared
  agent-checks --step NAME    one step; its result never stands for the head's
  agent-checks --install      the toolchain only, then pre-commit's hook environments: agent-run's
                              install phase, before the agent starts

After agent-run closes the install phase (STATE/install-closed: the run's egress no longer reaches
GitHub's release hosts, nor sigstore's TUF repository, which mise verifies a release's attestation
through), nothing installs: a tool missing then is named, the run's rules say so, and CI checks it.
"""
import argparse
import collections
import fcntl
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
import tomllib

import yaml

REPO = os.environ.get("AGENT_CHECKS_REPO", "/workspace/repo")
STATE = os.environ.get("AGENT_CHECKS_DIR", "/workspace/.agent-checks")
TOOLCHAIN = os.environ.get("AGENT_CHECKS_TOOLCHAIN", "/workspace/.toolchain")
MISE = os.environ.get("AGENT_CHECKS_MISE", "/opt/agent/bin/mise")
DECLARATION = ".github/agent-checks.yaml"
DEFAULT_BRANCH = "refs/remotes/origin/HEAD"
# RC9: the install's bound; the declaration's default and ceiling, in minutes of MINUTE seconds.
MINUTE = 60
INSTALL_S = 300
DEFAULT_MINUTES, MAX_MINUTES = 8, 15
# RC4: a line at least every 20 s keeps the terminal's 30 s no-output pause away (SDK 1.49.6,
# NO_CHANGE_TIMEOUT_SECONDS); the summary's cap; each failed step's tail.
HEARTBEAT_S = 15
SUMMARY_CAP = 8000
TAIL_LINES = 60
MAX_STEPS = 32
MAX_PREFETCH = 16
SKIP_EXIT = 77
REASON_CAP = 200
KILL_GRACE_S = 5
STEP_NAME = re.compile(r"^[a-z0-9][a-z0-9-]{0,39}$")
# D8: closed skipped-check reasons recorded in skippedChecks for factory measurement.
SKIP_REASONS = ("tool_missing", "host_unreachable", "changed_by_branch", "undeclared", "ci_only")
_HOST_UNREACHABLE_RE = re.compile(
    r"install_closed|not_allowed|artefact not prefetched|no such host|could not resolve host|"
    r"connection refused|network is unreachable|failed to download|status code 403|403 forbidden|"
    r"proxyconnect|tunnel connection failed",
    re.IGNORECASE,
)
_ARTEFACT_MANIFEST_RE = re.compile(
    r"(^|/)\.terraform\.lock\.hcl$|\.tf$|(^|/)go\.(mod|sum)$|(^|/)Chart\.(yaml|lock)$|"
    r"helmrelease[^/]*\.ya?ml$|(^|/)hugo\.(ya?ml|toml)$",
    re.IGNORECASE,
)
# RC5: what a step never inherits. CI=true turns a missing-Docker skip into a failure.
SCRUBBED = {"CI", "GITHUB_ACTIONS", "GH_TOKEN", "GITHUB_TOKEN", "GIT_TOKEN_FILE", "GIT_TOKEN_LOCK",
            "LLM_API_KEY_FILE", "LLM_API_KEY", "OH_SECRET_KEY", "SESSION_API_KEY"}
SCRUBBED_PREFIXES = ("OH_SESSION_API_KEYS_", "MISE_")
# A step's output: the log's byte cap, then one marker line; each kept tail line's length.
LOG_CAP, LINE_CAP = 50 * 1024 * 1024, 4096
RESULTS = ("pass", "fail", "timeout", "skip")
LEDGER = "runs.jsonl"
# The install phase's record: the pins it installed, and agent-run's mark that the phase is closed.
INSTALLED, CLOSED = "install.json", "install-closed"
HOOKS, PREFETCH = "pre-commit hooks", "prefetch"


class ToolchainError(Exception):
    """mise answered with something agent-checks cannot use: exit 1."""


class Undeclared(Exception):
    """The repository declares nothing usable: exit 2."""


def git_env() -> dict:
    """refs/replace is the agent's to write: no replacement object may stand in for a blob or a commit."""
    return {**os.environ, "GIT_NO_REPLACE_OBJECTS": "1"}


# The repository's own config and hooks are the agent's to write: nothing it names may run during
# agent-checks' git calls (fsmonitor, hooks, external diff drivers, textconv, clean/smudge filters).
GUARDS = ["-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "diff.external="]


def guards(repo: str | None = None) -> list[str]:
    out = subprocess.run(["git", "-C", repo or REPO, *GUARDS, "config", "--get-regexp", r"^filter\..*\.(clean|smudge|process)$"],
                         capture_output=True, text=True, env=git_env()).stdout
    names = {line.split()[0].rsplit(".", 1)[0] for line in out.splitlines() if line.strip()}
    return GUARDS + [a for n in sorted(names)
                     for a in ("-c", n + ".clean=cat", "-c", n + ".smudge=cat", "-c", n + ".process=")]


def undumpable() -> bool:
    """prctl(PR_SET_DUMPABLE, 0): Linux then refuses a same-uid process this one's /proc/<pid>/fd and
    ptrace (no CAP_SYS_PTRACE). execve resets the flag, so the tool sets it itself at startup. True
    when it took."""
    try:
        import ctypes
        libc = ctypes.CDLL(None, use_errno=True)
        return libc.prctl(4, 0, 0, 0, 0) == 0
    except (OSError, AttributeError):
        return False


def git(*args: str) -> subprocess.CompletedProcess:
    return subprocess.run(["git", "-C", REPO, *guards(), *args], capture_output=True, text=True, env=git_env())


def validate(doc) -> dict:
    """The declaration, checked as each repository's coverage suite checks it; Undeclared names the
    first problem."""
    def need(cond, why):
        if not cond:
            raise Undeclared("%s: %s" % (DECLARATION, why))
    need(isinstance(doc, dict), "not a mapping")
    # tests is test-contract's section (v3 feature 4), checked by test_contract.validate where it is used.
    extra = set(doc) - {"version", "timeoutMinutes", "tools", "definedBy", "prefetch", "steps", "ciOnly", "tests"}
    need(not extra, "unknown keys %s" % sorted(extra))
    need(doc.get("version") == 1, "version must be 1")
    minutes = doc.get("timeoutMinutes", DEFAULT_MINUTES)
    need(isinstance(minutes, int) and not isinstance(minutes, bool) and 1 <= minutes <= MAX_MINUTES, "timeoutMinutes must be 1 to %d" % MAX_MINUTES)
    for key in ("tools", "definedBy"):
        value = doc.get(key, [])
        need(isinstance(value, list) and all(isinstance(t, str) and t for t in value), "%s must be a list of strings" % key)
    prefetch = doc.get("prefetch", [])
    need(isinstance(prefetch, list) and len(prefetch) <= MAX_PREFETCH and all(isinstance(c, str) and c.strip() for c in prefetch),
         "prefetch must be a list of at most %d non-empty commands" % MAX_PREFETCH)
    steps = doc.get("steps")
    need(isinstance(steps, list) and 1 <= len(steps) <= MAX_STEPS, "steps must be a list of 1 to %d items" % MAX_STEPS)
    names = set()
    for s in steps:
        need(isinstance(s, dict) and not set(s) - {"name", "run", "ci", "timeoutMinutes", "stopOnFailure", "paths"},
             "a step takes name, run, ci, timeoutMinutes, stopOnFailure and paths")
        need(isinstance(s.get("name"), str) and STEP_NAME.match(s["name"]) and s["name"] not in names,
             "step names are unique and match %s" % STEP_NAME.pattern)
        names.add(s["name"])
        need(isinstance(s.get("run"), str) and s["run"].strip(), "step %s has no run" % s["name"])
        need(isinstance(s.get("ci"), str) and s["ci"], "step %s names no ci check" % s["name"])
        t = s.get("timeoutMinutes", minutes)
        need(isinstance(t, int) and not isinstance(t, bool) and 1 <= t <= minutes, "step %s: timeoutMinutes must be 1 to %d" % (s["name"], minutes))
        need(isinstance(s.get("stopOnFailure", False), bool), "step %s: stopOnFailure is a boolean" % s["name"])
        if "paths" in s:
            paths = s["paths"]
            need(isinstance(paths, list) and all(isinstance(x, str) and x for x in paths),
                 "step %s: paths must be a list of non-empty regexes" % s["name"])
            for pat in paths:
                try:
                    re.compile(pat)
                except re.error as exc:
                    raise Undeclared("%s: step %s: invalid paths regex %r: %s" % (DECLARATION, s["name"], pat, exc)) from exc
    ci_only = doc.get("ciOnly", [])
    need(isinstance(ci_only, list) and all(isinstance(c, dict) and set(c) == {"check", "part", "why"} for c in ci_only),
         "every ciOnly entry has exactly check, part and why")
    return {"minutes": minutes, "tools": doc.get("tools", []), "definedBy": doc.get("definedBy", []),
            "prefetch": prefetch, "steps": steps, "ciOnly": ci_only}


_COMMIT_SHA = re.compile(r"^[0-9a-f]{40}$")


def _load_declaration_at(commit: str) -> tuple[str, dict]:
    """Read and validate DECLARATION at commit; raises Undeclared when missing or invalid."""
    blob = git("rev-parse", "--verify", "--quiet", "%s:%s" % (commit, DECLARATION)).stdout.strip()
    if not blob:
        raise Undeclared("the default branch declares no checks (%s)" % DECLARATION)
    try:
        raw = subprocess.run(["git", "-C", REPO, *GUARDS, "cat-file", "blob", blob], capture_output=True, env=git_env()).stdout
        doc = yaml.safe_load(raw.decode("utf-8"))
    except (yaml.YAMLError, UnicodeDecodeError) as exc:
        raise Undeclared("%s: %s" % (DECLARATION, exc)) from exc
    return blob, validate(doc)


def declaration() -> tuple[str, str, dict]:
    """(default branch commit, declaration blob, declaration), from the clone's default branch.
    When the default branch's declaration is present but invalid and AGENT_CHECKS_COMMIT is set
    (D6e, A3), falls back to the declaration at that commit."""
    # AGENT_CHECKS_BASE is the commit agent-run read at startup, before the agent could move the ref.
    ref = os.environ.get("AGENT_CHECKS_BASE") or DEFAULT_BRANCH
    base = git("rev-parse", "--verify", "--quiet", ref + "^{commit}").stdout.strip()
    if not base:
        raise Undeclared("the clone has no default branch (%s)" % DEFAULT_BRANCH)
    blob = git("rev-parse", "--verify", "--quiet", "%s:%s" % (base, DECLARATION)).stdout.strip()
    if not blob:
        raise Undeclared("the default branch declares no checks (%s)" % DECLARATION)
    try:
        raw = subprocess.run(["git", "-C", REPO, *GUARDS, "cat-file", "blob", blob], capture_output=True, env=git_env()).stdout
        doc = yaml.safe_load(raw.decode("utf-8"))
        return base, blob, validate(doc)
    except (yaml.YAMLError, UnicodeDecodeError, Undeclared) as exc:
        fallback = os.environ.get("AGENT_CHECKS_COMMIT", "").strip()
        if not _COMMIT_SHA.match(fallback) or fallback == base:
            if isinstance(exc, Undeclared):
                raise
            raise Undeclared("%s: %s" % (DECLARATION, exc)) from exc
        resolved = git("rev-parse", "--verify", "--quiet", fallback + "^{commit}").stdout.strip()
        if not resolved:
            fetch = subprocess.run(
                ["git", "-C", REPO, *GUARDS, "fetch", "--depth=1", "origin", fallback],
                capture_output=True, env=git_env(),
            )
            if fetch.returncode != 0:
                if isinstance(exc, Undeclared):
                    raise
                raise Undeclared("%s: %s" % (DECLARATION, exc)) from exc
            resolved = git("rev-parse", "--verify", "--quiet", fallback + "^{commit}").stdout.strip()
            if not resolved:
                if isinstance(exc, Undeclared):
                    raise
                raise Undeclared("%s: %s" % (DECLARATION, exc)) from exc
        fb_blob, fb_decl = _load_declaration_at(resolved)
        return base, fb_blob, fb_decl


def pins(tools: list[str]) -> dict[str, str | None]:
    """Each declared tool's version in the work tree's mise.toml, the branch's pins (a Renovate bump
    included); None for a tool the file does not pin."""
    try:
        with open(os.path.join(REPO, "mise.toml"), "rb") as f:
            table = tomllib.load(f).get("tools", {})
    except (OSError, tomllib.TOMLDecodeError):
        table = {}
    out = {}
    for t in tools:
        v = table.get(t)
        v = v.get("version") if isinstance(v, dict) else v
        out[t] = v if isinstance(v, str) and v else None
    return out


def mise_env(token: str = "") -> dict:
    """mise's own environment: every directory under the toolchain, no global or project config
    read, no versions host (measured: 58 refused connections an install), and the run's GitHub
    token for its API calls when one is given: the install only, never a step."""
    env = {"HOME": os.environ.get("HOME", "/tmp"), "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
           "MISE_DATA_DIR": os.path.join(TOOLCHAIN, "mise"), "MISE_CACHE_DIR": os.path.join(TOOLCHAIN, "mise-cache"),
           "MISE_STATE_DIR": os.path.join(TOOLCHAIN, "mise-state"), "MISE_CONFIG_DIR": os.path.join(TOOLCHAIN, "mise-config"),
           "MISE_GLOBAL_CONFIG_FILE": os.path.join(TOOLCHAIN, "mise-config", "none.toml"),
           "MISE_USE_VERSIONS_HOST": "0", "MISE_ALL_COMPILE": "0", "MISE_YES": "1"}
    for k in ("HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "MISE_LOG_LEVEL"):
        if k in os.environ:
            env[k] = os.environ[k]
    if token:
        env["GITHUB_TOKEN"] = token
    return env


def github_token() -> str:
    """The run's token from git's credential helper (git-credential-agent), or "" when there is none:
    mise's GitHub API calls then go unauthenticated."""
    try:
        out = subprocess.run(["git", "credential", "fill"], input="protocol=https\nhost=github.com\n\n",
                             capture_output=True, text=True, timeout=20,
                             env={**os.environ, "GIT_TERMINAL_PROMPT": "0"}).stdout
    except (OSError, subprocess.TimeoutExpired):
        return ""
    return next((line[9:] for line in out.splitlines() if line.startswith("password=")), "")


def installed(specs: dict[str, str]) -> set[str]:
    """The tools whose spec mise already holds."""
    env = {**mise_env(), "MISE_OFFLINE": "1"}
    return {t for t, s in specs.items()
            if subprocess.run([MISE, "where", s], cwd=TOOLCHAIN, env=env, capture_output=True).returncode == 0}


def wait(proc, limit: float, beat) -> str:
    """Waits for proc at most limit seconds, calling beat(elapsed) every HEARTBEAT_S. On overrun its
    whole process group gets SIGTERM, then SIGKILL. "done" or "timeout"."""
    start = time.monotonic()
    while True:
        left = limit - (time.monotonic() - start)
        try:
            proc.wait(timeout=max(0.0, min(HEARTBEAT_S, left)))
            return "done"
        except subprocess.TimeoutExpired:
            pass
        if time.monotonic() - start >= limit:
            for sig in (signal.SIGTERM, signal.SIGKILL):
                try:
                    os.killpg(proc.pid, sig)
                except ProcessLookupError:
                    break
                try:
                    proc.wait(timeout=KILL_GRACE_S)
                    break
                except subprocess.TimeoutExpired:
                    continue
            return "timeout"
        beat(int(time.monotonic() - start))


def closed() -> bool:
    """Whether agent-run closed the install phase: the install hosts are no longer reachable."""
    return os.path.exists(os.path.join(STATE, CLOSED))


def installed_pins() -> dict:
    """The pins the install phase installed, {} when it recorded none."""
    try:
        with open(os.path.join(STATE, INSTALLED)) as f:
            pins_ = json.load(f).get("pins", {})
    except (OSError, ValueError, AttributeError):
        return {}
    return pins_ if isinstance(pins_, dict) else {}


def install(tools: dict[str, str | None], say) -> list[str]:
    """Installs the pinned tools mise lacks, within INSTALL_S; returns the declared tools still missing.
    After the install phase closed it installs nothing (the hosts are gone, and a retry would only
    wait on refusals): it names each missing tool and why, once."""
    os.makedirs(TOOLCHAIN, exist_ok=True)
    specs = {t: "%s@%s" % (t, v) for t, v in tools.items() if v}
    have = installed(specs)
    todo = [s for t, s in specs.items() if t not in have]
    if todo and closed():
        before = installed_pins()
        for t in (t for t in tools if t not in have):
            why = "pin changed after the install phase" if t in before and before[t] != tools[t] else "not installed in the install phase"
            say("toolchain incomplete: %s (%s; CI checks it)" % (t, why))
        return [t for t in tools if t not in have]
    if todo:
        say("installing %s" % " ".join(todo))
        with open(os.path.join(STATE, "install.log"), "a") as log:
            proc = subprocess.Popen([MISE, "install", *todo], cwd=TOOLCHAIN, env=mise_env(github_token()),
                                    stdin=subprocess.DEVNULL, stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
            if wait(proc, INSTALL_S, lambda s: say("installing, %ds" % s)) == "timeout":
                say("the install stopped after %ds" % INSTALL_S)
        have = installed(specs)
    return [t for t in tools if t not in have]


def install_hooks(tools: dict[str, str | None], missing: list[str], say) -> bool:
    """pre-commit's hook environments, when pre-commit is a declared, installed tool and the work tree
    configures it, within INSTALL_S: in the install phase, while the hook repositories and registries
    are reachable. True when there was nothing to build or the build succeeded."""
    if "pre-commit" not in tools or "pre-commit" in missing or not os.path.exists(os.path.join(REPO, ".pre-commit-config.yaml")):
        return True
    say("installing the pre-commit hook environments")
    with open(os.path.join(STATE, "install.log"), "a") as log:
        # pre-commit's zipapp unpacks its Python under $HOME/.cache and execs it, and a run's HOME is a
        # noexec tmpfs: HOME is the toolchain's, whose cache the steps share (XDG_CACHE_HOME).
        env = step_env(tools, missing)
        env["HOME"] = os.path.dirname(env["XDG_CACHE_HOME"])
        proc = subprocess.Popen(["pre-commit", "install-hooks"], cwd=REPO, env=env,
                                stdin=subprocess.DEVNULL, stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
        if wait(proc, INSTALL_S, lambda s: say("installing the hook environments, %ds" % s)) == "timeout":
            say("the hook install stopped after %ds" % INSTALL_S)
            return False
    return proc.returncode == 0


def run_prefetch(base: str, cmds: list[str], tools: dict[str, str | None], missing: list[str], say) -> bool:
    """Runs declared prefetch commands from a detached worktree of the default branch (D3), within
    INSTALL_S total, sharing TOOLCHAIN caches with later steps. In cilium mode (D6), when install
    profiles were omitted, reports why and skips."""
    if not cmds:
        return True
    omitted = os.environ.get("EGRESS_INSTALL_OMITTED", "").strip()
    if omitted:
        say("prefetch skipped: install hosts not available in cilium mode (%s)" % omitted)
        return True
    os.makedirs(TOOLCHAIN, exist_ok=True)
    parent = tempfile.mkdtemp(prefix="prefetch-", dir=TOOLCHAIN)
    wt = os.path.join(parent, "tree")
    try:
        added = git("worktree", "add", "--detach", wt, base)
        if added.returncode != 0:
            say("prefetch failed: could not create default-branch worktree")
            return False
        env = step_env(tools, missing)
        for key in ("XDG_CACHE_HOME", "GOPATH", "TF_PLUGIN_CACHE_DIR", "HELM_CACHE_HOME", "HELM_CONFIG_HOME", "HUGO_CACHEDIR"):
            os.makedirs(env[key], exist_ok=True)
        start = time.monotonic()
        with open(os.path.join(STATE, "install.log"), "a") as log:
            for cmd in cmds:
                left = INSTALL_S - (time.monotonic() - start)
                if left <= 0:
                    say("prefetch stopped after %ds" % INSTALL_S)
                    return False
                say("prefetch: %s" % cmd)
                log.write("\n=== prefetch: %s\n" % cmd)
                log.flush()
                proc = subprocess.Popen(["bash", "-c", cmd], cwd=wt, env=env, stdin=subprocess.DEVNULL,
                                        stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
                if wait(proc, left, lambda s: say("prefetch running, %ds" % s)) == "timeout":
                    say("prefetch stopped after %ds" % INSTALL_S)
                    return False
                if proc.returncode != 0:
                    say("prefetch failed (exit %d): %s" % (proc.returncode, cmd))
                    return False
        return True
    finally:
        git("worktree", "remove", "--force", wt)
        shutil.rmtree(parent, ignore_errors=True)


def step_env(tools: dict[str, str | None], missing: list[str]) -> dict:
    """The agent's environment, scrubbed (RC5: the environment only; a step runs as the agent's own
    user and no isolation is claimed), with the installed tools first on PATH as `mise env`
    gives them (PATH, GOROOT, GOBIN: what the CI's mise-action exports), and the caches under the
    toolchain: the 10 Gi workspace, kept by a suspendable run's PVC, not HOME's 2 Gi."""
    env = {k: v for k, v in os.environ.items() if k not in SCRUBBED and not k.startswith(SCRUBBED_PREFIXES)}
    env.setdefault("AI_AGENT", "openhands")
    specs = ["%s@%s" % (t, v) for t, v in tools.items() if v and t not in missing]
    if specs:
        out = subprocess.run([MISE, "env", "--json", *specs], cwd=TOOLCHAIN, capture_output=True, text=True,
                             env={**mise_env(), "MISE_OFFLINE": "1", "PATH": env.get("PATH", "/usr/bin:/bin")})
        if out.returncode == 0:
            try:
                exported = json.loads(out.stdout)
            except ValueError as exc:
                raise ToolchainError("mise env printed no JSON object") from exc
            if not isinstance(exported, dict) or not all(isinstance(k, str) and isinstance(v, str) for k, v in exported.items()):
                raise ToolchainError("mise env printed a value that is not a string")
            env.update(exported)
    env["XDG_CACHE_HOME"] = os.path.join(TOOLCHAIN, "cache")
    env["GOPATH"] = os.path.join(TOOLCHAIN, "go")
    env["TF_PLUGIN_CACHE_DIR"] = os.path.join(TOOLCHAIN, "tf-plugin-cache")
    env["HELM_CACHE_HOME"] = os.path.join(TOOLCHAIN, "helm-cache")
    env["HELM_CONFIG_HOME"] = os.path.join(TOOLCHAIN, "helm-config")
    env["HUGO_CACHEDIR"] = os.path.join(TOOLCHAIN, "hugo-cache")
    return env


def run_step(step: dict, env: dict, limit: float, log, say) -> dict:
    """One step in its own process group; the full output to log, the last TAIL_LINES kept."""
    say("%s: %s" % (step["name"], step["run"]))
    log.write("\n=== %s: %s\n" % (step["name"], step["run"]))
    log.flush()
    tail = collections.deque(maxlen=TAIL_LINES)
    start = time.monotonic()
    proc = subprocess.Popen(["bash", "-c", step["run"]], cwd=REPO, env=env, stdin=subprocess.DEVNULL,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True,
                            text=True, errors="replace")

    def drain():
        written = 0
        for line in iter(lambda: proc.stdout.readline(LINE_CAP), ""):  # a newline-less flood arrives in chunks
            if written < LOG_CAP:
                data = line.encode("utf-8", "replace")
                if written + len(data) > LOG_CAP:
                    data = data[:LOG_CAP - written]
                log.write(data.decode("utf-8", "ignore"))
                written += len(data)
                if written >= LOG_CAP:
                    log.write("\n=== output truncated at %d bytes\n" % LOG_CAP)
                    written = LOG_CAP + 1
            tail.append(line.rstrip("\n")[-LINE_CAP:])
        log.flush()
    reader = threading.Thread(target=drain, daemon=True)
    reader.start()
    ended = wait(proc, limit, lambda s: say("%s running, %ds" % (step["name"], s)))
    reader.join(KILL_GRACE_S)
    if not reader.is_alive():
        proc.stdout.close()
    seconds = round(time.monotonic() - start, 1)
    if ended == "timeout":
        result = "timeout"
    elif proc.returncode == 0:
        result = "pass"
    elif proc.returncode == SKIP_EXIT:
        result = "skip"
    else:
        result = "fail"
    say("%s: %s in %ss" % (step["name"], result, seconds))
    rec = {"name": step["name"], "ci": step["ci"], "result": result, "seconds": seconds,
           "exit": proc.returncode, "tail": list(tail) if result in ("fail", "timeout") else []}
    if result == "skip":
        reason = next((line.strip() for line in reversed(tail) if line.strip()), "")[:REASON_CAP]
        if reason:
            rec["reason"] = reason
    return rec


def changed() -> set[str]:
    """Tracked files the work tree changes against HEAD."""
    return set(git("diff", "--no-ext-diff", "--no-textconv", "--name-only", "HEAD").stdout.split())


def changed_paths(base: str) -> set[str]:
    """Paths changed since merge-base(base, HEAD), plus uncommitted tracked changes."""
    fork = git("merge-base", base, "HEAD").stdout.strip() or base
    return set(git("diff", "--no-ext-diff", "--no-textconv", "--name-only", fork, "HEAD").stdout.split()) | changed()


def touched(base: str, defined_by: list[str]) -> list[str]:
    """The definedBy paths the branch changes against the default branch, committed or not."""
    names = changed_paths(base)
    return sorted(n for n in names if any(n == p or (p.endswith("/") and n.startswith(p)) for p in defined_by))


def step_selected(step: dict, paths: set[str], run_all: bool, def_touched: bool) -> bool:
    """Whether step should run for the current diff."""
    if run_all or def_touched or not step.get("paths"):
        return True
    return any(re.search(pat, p) for pat in step["paths"] for p in paths)


def _cap_tails(results: list[dict]) -> list[dict]:
    """Copy step records for --json: omit tail on pass/skip, cap failed tails to TAIL_LINES and SUMMARY_CAP total."""
    failed_idx = [i for i, r in enumerate(results) if r["result"] in ("fail", "timeout") and r.get("tail")]
    room = SUMMARY_CAP
    capped: dict[int, list[str]] = {}
    for pos, idx in enumerate(failed_idx):
        keep = room // (len(failed_idx) - pos)
        lines = list(results[idx]["tail"][-TAIL_LINES:])
        if keep <= 0:
            capped[idx] = []
            continue
        body = "\n".join(lines)
        if len(body) > keep:
            body = body[len(body) - keep:]
            if "\n" in body:
                body = body.split("\n", 1)[1]
        out_lines = body.splitlines() if body else []
        capped[idx] = out_lines
        room -= sum(len(line) for line in out_lines) + max(0, len(out_lines) - 1)
    out = []
    for i, r in enumerate(results):
        rec = {k: v for k, v in r.items() if k != "tail"}
        if i in capped and capped[i]:
            rec["tail"] = capped[i]
        out.append(rec)
    return out


def summary(res: dict) -> str:
    """At most SUMMARY_CAP characters: the counts, a line per step, each failed step's tail, what
    stays CI-only, the full log's path. Tails give way first."""
    counts = collections.Counter(s["result"] for s in res["steps"])
    head = ["agent-checks %s (declaration %s): %s in %ss" % (
        res["head"][:12], res["declaration"][:12],
        ", ".join("%d %s" % (counts[r], r) for r in RESULTS if counts[r]), res["seconds"])]
    if res["dirty"]:
        head.append("the work tree had uncommitted changes: this is not %s's result alone" % res["head"][:12])
    if res["changedByChecks"]:
        head.append("the checks changed these files: %s (review them, then commit or restore them)"
                    % ", ".join(res["changedByChecks"]))
    if res["missingTools"]:
        head.append("toolchain incomplete: %s" % ", ".join(res["missingTools"]))
    if res["definitionTouched"]:
        head.append("this branch changes how the checks are defined (%s): unverified until the CI runs"
                    % ", ".join(res["definitionTouched"]))
    head += ["  %-7s %-16s %6ss  ci: %s%s" % (s["result"], s["name"], s["seconds"], s["ci"],
                                               "  (%s)" % s["reason"] if s.get("reason") else "") for s in res["steps"]]
    foot = ["CI-only, the CI still runs these:"]
    foot += ["  %s: %s (%s)" % (c["check"], c["part"], c["why"]) for c in res["ciOnly"]]
    foot += ["full log: %s" % res["log"], "The CI stays the judge of a merge: a green result here is not the CI's."]
    failed = [s for s in res["steps"] if s["tail"]]
    room = SUMMARY_CAP - len("\n".join(head + foot)) - 1
    tails = []
    for i, s in enumerate(failed):
        title = "--- %s, last lines ---" % s["name"]
        keep = room // (len(failed) - i) - len(title) - 2
        if keep <= 0:
            continue
        body = "\n".join(s["tail"])
        if len(body) > keep:  # the tail's end matters most: cut from its start, at a line
            body = body[len(body) - keep:]
            body = body.split("\n", 1)[1] if "\n" in body else body
        tails.append(title + "\n" + body)
        room -= len(tails[-1]) + 1
    return "\n".join(head + tails + foot)[:SUMMARY_CAP]


def checks(decl: dict, base: str, blob: str, only: str | None, say, emit: bool = False, run_all: bool = False) -> int:
    tools = pins(decl["tools"])
    missing = install(tools, say)
    steps = [s for s in decl["steps"] if only in (None, s["name"])]
    head = git("rev-parse", "HEAD").stdout.strip()
    tree = git("rev-parse", "HEAD^{tree}").stdout.strip()
    before = changed()
    paths = changed_paths(base)
    def_touched = touched(base, decl["definedBy"])
    env = step_env(tools, missing)
    stem = head if only is None else "%s.step-%s" % (head, only)
    path = os.path.join(STATE, stem + ".log")
    start, budget = time.monotonic(), decl["minutes"] * MINUTE
    results, stopped = [], False
    skipped_checks = [{"part": "%s: %s" % (c["check"], c["part"]), "reason": "ci_only"} for c in decl["ciOnly"]]
    before_pins = installed_pins() if closed() else {}
    pin_changed = any(t in before_pins and before_pins[t] != tools[t] for t in missing)
    changed_artefact = next((p for p in sorted(paths) if _ARTEFACT_MANIFEST_RE.search(p)), "") if decl["prefetch"] else ""
    with open(path, "a") as log:
        for s in steps:
            if only is None and not step_selected(s, paths, run_all, bool(def_touched)):
                results.append({"name": s["name"], "ci": s["ci"], "result": "skip", "seconds": 0, "exit": None, "tail": [],
                                "reason": "not selected"})
                continue
            left = budget - (time.monotonic() - start)
            if stopped or left <= 0:
                results.append({"name": s["name"], "ci": s["ci"], "result": "skip", "seconds": 0, "exit": None, "tail": [],
                                "reason": "an earlier step stopped the run" if stopped else "the budget is spent"})
                continue
            r = run_step(s, env, min(s.get("timeoutMinutes", decl["minutes"]) * MINUTE, left), log, say)
            if r["result"] in ("fail", "timeout") and missing:
                r["reason"] = "toolchain incomplete"
                code = "changed_by_branch" if pin_changed else "tool_missing"
                r["reasonCode"] = code
                skipped_checks.append({"part": s["name"], "reason": code})
            elif r["result"] in ("fail", "timeout", "skip"):
                out_text = "\n".join(r.get("tail", [])) + "\n" + r.get("reason", "")
                if _HOST_UNREACHABLE_RE.search(out_text):
                    if changed_artefact or "artefact not prefetched" in out_text.lower():
                        name = changed_artefact or s["name"]
                        msg = "artefact not prefetched: %s (changed by this branch; CI checks it)" % name
                        r["reason"] = msg
                        r["reasonCode"] = "changed_by_branch"
                        say(msg)
                        skipped_checks.append({"part": s["name"], "reason": "changed_by_branch"})
                    else:
                        r["reasonCode"] = "host_unreachable"
                        skipped_checks.append({"part": s["name"], "reason": "host_unreachable"})
            results.append(r)
            stopped = s.get("stopOnFailure", False) and r["result"] in ("fail", "timeout")
    res = {"version": 1, "head": head, "tree": tree, "dirty": bool(before), "base": base, "declaration": blob, "tools": tools,
           "missingTools": missing, "steps": results, "partial": only is not None, "ciOnly": decl["ciOnly"],
           "skippedChecks": skipped_checks, "changedByChecks": sorted(changed() - before),
           "definitionTouched": def_touched, "seconds": round(time.monotonic() - start, 1), "log": path}
    text = summary(res)
    record = {**res, "steps": [{k: v for k, v in r.items() if k != "tail"} for r in results]}
    if emit:
        # The harness's run (agent-run): the result goes to the pipe only agent-run holds, never to a
        # path the agent can write.
        print(json.dumps({**res, "steps": _cap_tails(results)}), flush=True)
        return 1 if any(r["result"] in ("fail", "timeout") for r in results) else 0
    with open(os.path.join(STATE, stem + ".json"), "w") as f:
        json.dump(record, f, indent=1)
    with open(os.path.join(STATE, stem + ".txt"), "w") as f:
        f.write(text + "\n")
    with open(os.path.join(STATE, LEDGER), "a") as f:
        f.write(json.dumps({"head": head, "partial": record["partial"], "seconds": record["seconds"],
                            "counts": dict(collections.Counter(r["result"] for r in results))}) + "\n")
    print(text, flush=True)
    return 1 if any(r["result"] in ("fail", "timeout") for r in results) else 0


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="agent-checks", description="The CI's fast subset, in the sandbox.")
    ap.add_argument("--step", help="run this step only")
    ap.add_argument("--all", action="store_true", help="run every step, ignoring paths")
    ap.add_argument("--json", action="store_true", help="agent-run's run: say goes to stderr, the result to stdout, no files")
    ap.add_argument("--install", action="store_true", help="install the toolchain only")
    args = ap.parse_args(argv)
    if args.json and not undumpable():
        print("agent-checks: cannot make this process undumpable; no result", file=sys.stderr)
        return 1

    def say(message):
        print("agent-checks: " + message, flush=True, file=sys.stderr if args.json else sys.stdout)
    try:
        base, blob, decl = declaration()
    except Undeclared as exc:
        say(str(exc))
        return 2
    if args.step and args.step not in [s["name"] for s in decl["steps"]]:
        say("no step %s; declared: %s" % (args.step, ", ".join(s["name"] for s in decl["steps"])))
        return 2
    os.makedirs(STATE, exist_ok=True)
    try:
        lock = open(os.path.join(STATE, ".lock"), "w")
    except OSError as exc:
        say("cannot take the lock: %s" % exc)
        return 1
    with lock:
        waited = time.monotonic()
        while True:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                break
            except BlockingIOError:
                if args.json and time.monotonic() - waited > INSTALL_S + MINUTE:
                    say("the lock is still held after %ds" % (time.monotonic() - waited))
                    return 1
                say("waiting for another agent-checks (the toolchain install, or a run), %ds" % (time.monotonic() - waited))
                time.sleep(HEARTBEAT_S)
        if args.install:
            tools = pins(decl["tools"])
            missing = install(tools, say)
            installed_rec: dict = {"pins": tools}
            if decl["prefetch"]:
                installed_rec["prefetch"] = decl["prefetch"]
            with open(os.path.join(STATE, INSTALLED), "w") as f:
                json.dump(installed_rec, f)
            if not install_hooks(tools, missing, say):
                missing.append(HOOKS)
            if not run_prefetch(base, decl["prefetch"], tools, missing, say):
                missing.append(PREFETCH)
            say("toolchain ready" if not missing else "toolchain incomplete: %s" % ", ".join(missing))
            return 1 if missing else 0
        try:
            return checks(decl, base, blob, args.step, say, args.json, args.all)
        except ToolchainError as exc:
            say(str(exc))
            return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
