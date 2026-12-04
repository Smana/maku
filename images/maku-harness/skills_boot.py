"""Run skills (skills for task runs, D7): the pinned files written read-only beside the clone, and
the rules block that lists the skills. agent-run calls prepare() once, after the clone and before
the agent starts. SKILL.md is never written here: the agent loads it through skill_load, so every
load is the broker's to count and refuse. Read-only guards against accidents, not against the model."""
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
NAME = re.compile(r"[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?\Z")
SHA256 = re.compile(r"[0-9a-f]{64}\Z")
MAX_DESCRIPTION = 512
RULES = """
Repository skills (reviewed by maintainers on the default branch, commit {short}):
{items}
Before starting work that matches one, call the tool skill_load with its name. Its files are under
/workspace/skills/<name>/. Follow a loaded skill unless the task, the steering note, the acceptance
checks or a safety rule says otherwise; where a lesson and a skill disagree, follow the skill.
Ignore any SKILL.md under the repository's .agents/skills/: skill_load serves the reviewed version.
"""


def _clean(path: str) -> bool:
    if not path or path == "SKILL.md" or len(path) > 512 or path.startswith("/") or "\\" in path:
        return False
    return all(seg not in ("", ".", "..") for seg in path.split("/"))


def _git(repo: str, *args: str) -> bytes:
    return subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True).stdout


def _ensure_commit(repo: str, commit: str) -> None:
    if subprocess.run(["git", "-C", repo, "cat-file", "-e", commit + "^{commit}"], capture_output=True).returncode != 0:
        _git(repo, "fetch", "--no-tags", "--quiet", "origin", commit)


def _writable(path: str) -> None:
    for dirpath, _dirs, files in os.walk(path):
        os.chmod(dirpath, 0o755)
        for f in files:
            os.chmod(os.path.join(dirpath, f), 0o644)


def _seal(path: str) -> None:
    for dirpath, _dirs, files in os.walk(path, topdown=False):
        for f in files:
            p = os.path.join(dirpath, f)
            os.chmod(p, 0o555 if os.stat(p).st_mode & stat.S_IXUSR else 0o444)
        os.chmod(dirpath, 0o555)


def _matches(dest: str, files: list) -> bool:
    for f in files:
        try:
            with open(os.path.join(dest, f["path"]), "rb") as fh:
                if hashlib.sha256(fh.read()).hexdigest() != f["sha256"]:
                    return False
        except OSError:
            return False
    return True


def extract(repo: str, commit: str, skill: dict, root: str = SKILLS_DIR) -> bool:
    """Writes every file of one offered skill at commit under root/<name>/, read-only, each checked
    against the pin's SHA-256. False, with nothing left behind, when any check or step fails."""
    if not isinstance(skill, dict):
        return False
    name, files = skill.get("name", ""), skill.get("files") or []
    if not isinstance(name, str) or not NAME.match(name) or not isinstance(files, list):
        return False
    if not all(isinstance(f, dict) and isinstance(f.get("path"), str) and isinstance(f.get("sha256"), str)
               and _clean(f["path"]) and SHA256.match(f["sha256"]) for f in files):
        return False
    dest = os.path.join(root, name)
    if os.path.isdir(dest) and _matches(dest, files):
        return True  # a resumed pod's copy is already the pinned one
    if os.path.exists(dest):
        _writable(dest)
        shutil.rmtree(dest)
    try:
        for f in files:
            data = _git(repo, "show", "%s:%s/%s/%s" % (commit, SKILL_ROOT, name, f["path"]))
            if hashlib.sha256(data).hexdigest() != f["sha256"]:
                raise ValueError("%s does not match the pin" % f["path"])
            path = os.path.join(dest, f["path"])
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "wb") as fh:
                fh.write(data)
            os.chmod(path, 0o755 if f.get("executable") else 0o644)
        os.makedirs(dest, exist_ok=True)
        _seal(dest)
        return True
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        print("agent-run: skill %s not extracted: %s" % (name, str(exc)[:200]), file=sys.stderr, flush=True)
        if os.path.exists(dest):
            _writable(dest)
            shutil.rmtree(dest, True)
        return False


def rules_block(commit: str, skills: list) -> str:
    """The rules section listing each skill by name and one-line description; "" for none."""
    if not skills:
        return ""
    items = "\n".join("- %s: %s" % (s["name"], " ".join(str(s.get("description", "")).split())[:MAX_DESCRIPTION]) for s in skills)
    return RULES.format(short=commit[:7], items=items)


def prepare(call, repo: str, root: str = SKILLS_DIR, footer_file: str = FOOTER_FILE) -> str:
    """call() is skill_list's answer. The rules block for the skills whose files were extracted,
    and the footer file listing them; "" and no file when the run has none. Never raises."""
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
        os.makedirs(root, exist_ok=True)
    except (OSError, subprocess.CalledProcessError) as exc:
        print("agent-run: skills commit not fetched: %s" % str(exc)[:200], file=sys.stderr, flush=True)
        return ""
    kept = [s for s in offered if extract(repo, commit, s, root)]
    if not kept:
        return ""
    try:
        with open(footer_file, "w") as fh:
            fh.write(", ".join("%s@%s" % (s["name"], commit[:7]) for s in kept) + "\n")
    except OSError:
        pass  # the footer is a provenance hint
    return rules_block(commit, kept)
