"""The repository's own guidance for a run: AGENTS.md as merged on the default branch, handed to every
coding agent in the platform rules, whatever that agent would read by itself.

A run that judges a change starts from that change's branch, so the guidance files on its disk may not be
reviewed yet. leave_out_patterns() keeps them, and a coding agent's own settings files, out of such a
checkout; git diff still shows a change to them. A run that writes the change keeps them: it may have to
edit them. Each driver turns its agent's own loading of the root file off, so nothing is read twice."""
import re
import subprocess
import sys

DEFAULT_BRANCH = "refs/remotes/origin/HEAD"
FILES = ("AGENTS.md", "CLAUDE.md")  # the first one the default branch has
MAX_BYTES = 32 * 1024
MAX_FOLDERS = 20
FOLDER = re.compile(r"[A-Za-z0-9_.@+-]+(/[A-Za-z0-9_.@+-]+)*\Z")
GIT_TIMEOUT_S = 60
# Sparse-checkout patterns (non-cone): with no slash, a name matches at any depth.
PATTERNS = ("!AGENTS.md", "!CLAUDE.md", "!opencode.json", "!opencode.jsonc", "!.opencode/")
HEAD = """
Repository guidance: {file} as merged on the default branch (commit {short}), written by the repository's maintainers.
Follow it. Where it disagrees with your task or a platform rule above, they win.
<{file}>
{text}
</{file}>
"""
CUT = "\n[cut at 32 KiB; read the rest with: git show origin/HEAD:{file}]"
FOLDERS = """
These folders have their own AGENTS.md: {folders}.
Before you work in one of them, read it with: git show origin/HEAD:<folder>/AGENTS.md
"""
LEFT_OUT = """
This checkout leaves out AGENTS.md, CLAUDE.md and OpenCode's settings files, because they may not be merged yet.
Read a change to them with git diff. A missing one is not a defect.
"""


def _git(repo: str, *args: str, stdin: bytes | None = None) -> bytes:
    return subprocess.run(["git", "-C", repo, *args], input=stdin, check=True, capture_output=True, timeout=GIT_TIMEOUT_S).stdout


def leave_out_patterns(repo: str, env: dict) -> tuple[str, ...]:
    """PATTERNS for a run that must not read its guidance from its checkout, () for any other: a run that
    writes the change (an implementer, or a tester given no pull request), or a checkout the default
    branch already holds. Git not answering counts as unmerged."""
    if env.get("ROLE") == "implementer" or (env.get("ROLE") == "tester" and not env.get("TASK_URL")):
        return ()
    merged = subprocess.run(["git", "-C", repo, "merge-base", "--is-ancestor", "HEAD", DEFAULT_BRANCH],
                            capture_output=True, timeout=GIT_TIMEOUT_S).returncode == 0
    return () if merged else PATTERNS


def _merged_file(repo: str, commit: str, path: str) -> bytes | None:
    """path at commit, a link followed inside the tree only; None when it is no file there."""
    out = _git(repo, "cat-file", "--batch", "--follow-symlinks", stdin=("%s:%s\n" % (commit, path)).encode())
    header, _, body = out.partition(b"\n")
    fields = header.split()
    return body[:int(fields[2])] if len(fields) == 3 and fields[1] == b"blob" else None


def _root(repo: str, commit: str) -> str:
    for name in FILES:
        data = _merged_file(repo, commit, name)
        if data is None or not data.strip():
            continue
        text = data[:MAX_BYTES].decode("utf-8", "ignore")
        if len(data) > MAX_BYTES:
            text = text[:text.rfind("\n")] + CUT.format(file=name)
        return HEAD.format(file=name, short=commit[:7], text=text.strip())
    return ""


def _folders(repo: str, commit: str) -> str:
    names = _git(repo, "ls-tree", "-r", "-z", "--name-only", commit).decode("utf-8", "replace").split("\0")
    dirs = [n[:-len("/AGENTS.md")] for n in names if n.endswith("/AGENTS.md")]
    dirs = [d for d in dirs if FOLDER.match(d)][:MAX_FOLDERS]
    return FOLDERS.format(folders=", ".join(dirs)) if dirs else ""


def rules_block(repo: str, left_out: bool = False) -> str:
    """The rules section that carries the merged guidance, "" when the default branch has none. left_out
    says the checkout leaves the files out. Never raises: the run goes on without it, and the log says why."""
    try:
        commit = _git(repo, "rev-parse", "--verify", DEFAULT_BRANCH + "^{commit}").decode().strip()
        block = _root(repo, commit) + _folders(repo, commit)
    except (OSError, ValueError, subprocess.SubprocessError) as exc:
        print("agent-run: guidance not read: %s" % str(exc)[:200], file=sys.stderr, flush=True)
        block = ""
    return block + (LEFT_OUT if left_out else "")
