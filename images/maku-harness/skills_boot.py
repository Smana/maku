"""Run skills (skills for task runs, D7): the pinned files written read-only beside the clone, and
the rules block that lists the skills. agent-run calls leave_out() then prepare() once, after the
clone and before the agent starts. SKILL.md is never written here: the agent loads it through
skill_load, so every load is the broker's to count and refuse. Read-only guards against accidents,
not against the model."""
import hashlib
import os
import re
import shutil
import stat
import subprocess
import sys

SKILLS_DIR = "/workspace/skills"
FOOTER_FILE = "/workspace/.agent-skills"
SKILL_ROOT = ".agents/skills"
COMMIT = re.compile(r"[0-9a-f]{40}\Z")
NAME = re.compile(r"(?=.{1,64}\Z)[a-z0-9]+(-[a-z0-9]+)*\Z")
SHA256 = re.compile(r"[0-9a-f]{64}\Z")
MAX_DESCRIPTION = 512  # bytes of UTF-8 (D9)
FETCH_TIMEOUT_S = 60
SHOW_TIMEOUT_S = 30
RULES = """
Repository skills (reviewed by maintainers on the default branch, commit {short}):
{items}
Before starting work that matches one, call the tool skill_load with its name. Its files are under
/workspace/skills/<name>/. Follow a loaded skill unless the task, the steering note, the acceptance
checks or a safety rule says otherwise; where a lesson and a skill disagree, follow the skill.
{checkout}
"""
CHECKOUT_OUT = "The checkout leaves the repository's .agents/skills/ out: skill_load serves the reviewed version."
CHECKOUT_KEPT = "This run writes a skill: the checkout keeps .agents/skills/; load existing skills with skill_load."
# Sparse-checkout patterns (non-cone) that keep everything but the skills: the files stay tracked and
# marked skip-worktree, so a commit of everything never deletes them (trial 1, finding 1).
SPARSE_PATTERNS = ("/*", "!/" + SKILL_ROOT + "/")
# Set to 1, the checkout keeps .agents/skills/: a skill-request run, which writes a skill (D35). The
# run-controller sets it from the claim's agents.ogenki.io/skills-checkout annotation.
CHECKOUT_ENV = "AGENT_SKILLS_CHECKOUT"
SPARSE_TIMEOUT_S = 60


def _clean(path: str) -> bool:
    if not path or path == "SKILL.md" or len(path) > 512 or path.startswith("/") or "\\" in path:
        return False
    return all(seg not in ("", ".", "..") for seg in path.split("/"))


def _git(repo: str, *args: str, timeout: float = SHOW_TIMEOUT_S) -> bytes:
    return subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True, timeout=timeout).stdout


def keeps_checkout(env: dict) -> bool:
    """Whether the run's checkout keeps .agents/skills/ (D35): CHECKOUT_ENV set to exactly 1."""
    return env.get(CHECKOUT_ENV) == "1"


def leave_out(repo: str, env: dict, extra: tuple[str, ...] = ()) -> None:
    """Leaves .agents/skills/ out of the clone's working tree, so a run reads skills only as skill_load
    serves them: trial 1's scoper read SKILL.md from its clone and copied it into its plan. extra are
    guidance's patterns, set in the same call because git keeps one list. Idempotent, for a resumed
    pod's clone. Best effort for the skills: a failure is logged and the run goes on. With extra it
    raises: that run would take its instructions from the change it judges."""
    skills = () if keeps_checkout(env) else SPARSE_PATTERNS[1:]
    if not skills and not extra:
        return
    try:
        _git(repo, "sparse-checkout", "set", "--no-cone", SPARSE_PATTERNS[0], *skills, *extra, timeout=SPARSE_TIMEOUT_S)
    except Exception as exc:  # noqa: BLE001 -- best effort: the run never fails for its skills' checkout
        if extra:
            raise
        detail = getattr(exc, "stderr", None) or str(exc)
        if isinstance(detail, bytes):
            detail = detail.decode("utf-8", "replace")
        print("agent-run: skills not left out of the checkout: %s" % detail.strip()[:200], file=sys.stderr, flush=True)


def _ensure_commit(repo: str, commit: str) -> None:
    probe = subprocess.run(["git", "-C", repo, "cat-file", "-e", commit + "^{commit}"], capture_output=True,
                           timeout=SHOW_TIMEOUT_S)
    if probe.returncode != 0:
        _git(repo, "fetch", "--no-tags", "--quiet", "origin", commit, timeout=FETCH_TIMEOUT_S)


def _remove(path: str) -> None:
    """Removes path without following a link: a resumed pod's leftover is the agent's to have planted.
    A link or a file is unlinked; a directory is made writable, never through a link, then removed."""
    try:
        st = os.lstat(path)
    except FileNotFoundError:
        return
    if not stat.S_ISDIR(st.st_mode):
        os.unlink(path)
        return
    for dirpath, _dirs, _files in os.walk(path):  # followlinks=False: a linked directory is never entered
        os.chmod(dirpath, 0o755)
    shutil.rmtree(path)


def _seal(path: str) -> None:
    for dirpath, _dirs, files in os.walk(path, topdown=False):
        for f in files:
            p = os.path.join(dirpath, f)
            os.chmod(p, 0o555 if os.lstat(p).st_mode & stat.S_IXUSR else 0o444)
        os.chmod(dirpath, 0o555)


def extract(repo: str, commit: str, skill: dict, root: str = SKILLS_DIR) -> bool:
    """Writes every file of one offered skill at commit under root/<name>/, read-only, each checked
    against the pin's SHA-256. Any leftover copy is removed first and never trusted. False, with
    nothing left behind, when any check or step fails."""
    if not isinstance(skill, dict):
        return False
    name, files = skill.get("name", ""), skill.get("files") or []
    if not isinstance(name, str) or not NAME.match(name) or not isinstance(files, list):
        return False
    if not all(isinstance(f, dict) and isinstance(f.get("path"), str) and isinstance(f.get("sha256"), str)
               and _clean(f["path"]) and SHA256.match(f["sha256"]) for f in files):
        return False
    dest = os.path.join(root, name)
    try:
        _remove(dest)
        os.mkdir(dest, 0o755)
        for f in files:
            data = _git(repo, "cat-file", "blob", "%s:%s/%s/%s" % (commit, SKILL_ROOT, name, f["path"]))
            if hashlib.sha256(data).hexdigest() != f["sha256"]:
                raise ValueError("%s does not match the pin" % f["path"])
            path = os.path.join(dest, f["path"])
            os.makedirs(os.path.dirname(path), exist_ok=True)
            fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, "wb") as fh:
                fh.write(data)
            os.chmod(path, 0o755 if f.get("executable") else 0o644)
        _seal(dest)
        return True
    except (OSError, ValueError, subprocess.SubprocessError) as exc:
        print("agent-run: skill %s not extracted: %s" % (name, str(exc)[:200]), file=sys.stderr, flush=True)
        try:
            _remove(dest)
        except OSError:
            pass  # a leftover the next pod removes; the skill is not listed
        return False


def _description(text) -> str:
    """One line, at most MAX_DESCRIPTION bytes of UTF-8, cut on a character boundary."""
    line = " ".join(str(text or "").split())
    return line.encode("utf-8", "replace")[:MAX_DESCRIPTION].decode("utf-8", "ignore")


def rules_block(commit: str, skills: list, keep_checkout: bool = False) -> str:
    """The rules section listing each skill by name and one-line description; "" for none. Its last
    line says whether the checkout keeps .agents/skills/ (keep_checkout, D35) or leaves it out (D29)."""
    if not skills:
        return ""
    items = "\n".join("- %s: %s" % (s["name"], _description(s.get("description"))) for s in skills)
    return RULES.format(short=commit[:7], items=items, checkout=CHECKOUT_KEPT if keep_checkout else CHECKOUT_OUT)


def _write_footer(path: str, text: str) -> None:
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o444)
    with os.fdopen(fd, "w") as fh:
        fh.write(text)


def prepare(call, repo: str, root: str = SKILLS_DIR, footer_file: str = FOOTER_FILE, keep_checkout: bool = False) -> str:
    """call() is skill_list's answer; keep_checkout is keeps_checkout(env), for the rules' last line. The rules block for the skills whose files were extracted,
    and the file listing them, read-only, which pr_footer narrows to those the run loaded; "" and no file when the run has none. Never raises."""
    try:
        _remove(footer_file)  # a previous pod's list never speaks for this one
    except OSError:
        pass
    try:
        answer = call()
    except Exception as exc:  # noqa: BLE001 -- no tool or no answer: the run starts without skills
        if "not exposed" not in str(exc):
            print("agent-run: skills not listed: %s" % str(exc)[:200], file=sys.stderr, flush=True)
        return ""
    if not isinstance(answer, dict):
        return ""
    commit, offered = answer.get("commit", ""), answer.get("skills") or []
    if not isinstance(commit, str) or not COMMIT.match(commit) or not isinstance(offered, list) or not offered:
        return ""
    try:
        _ensure_commit(repo, commit)
        if os.path.islink(root):
            os.unlink(root)
        os.makedirs(root, exist_ok=True)
    except (OSError, subprocess.SubprocessError) as exc:
        print("agent-run: skills not prepared: %s" % str(exc)[:200], file=sys.stderr, flush=True)
        return ""
    kept = [s for s in offered if extract(repo, commit, s, root)]
    if not kept:
        return ""
    try:
        _write_footer(footer_file, ", ".join("%s@%s" % (s["name"], commit[:7]) for s in kept) + "\n")
    except OSError:
        pass  # the footer is a provenance hint
    try:
        return rules_block(commit, kept, keep_checkout)
    except Exception as exc:  # noqa: BLE001 -- a block that cannot be written: the run starts without skills
        print("agent-run: skills not listed: %s" % type(exc).__name__, file=sys.stderr, flush=True)
        return ""
