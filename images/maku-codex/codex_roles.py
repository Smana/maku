"""What each Maku role may never do in Codex, whatever the room answers (Codex harness design H3)."""
import os

READ_ONLY_EDITS = "Denied: a %s does not edit files. Say what should change instead."
OUTSIDE = "Denied: %s is outside the repository clone."
UNKNOWN = "Denied: this run's role has no tools."
NO_PUSH = "Denied: a tester does not push."
ROLES = ("implementer", "reviewer", "tester", "triager")


def denial(role: str, tool: str, action: dict, repo_dir: str) -> str | None:
    """Why role may not make this call, or None: the room decides the rest."""
    if role not in ROLES:
        return UNKNOWN
    if tool == "patch":
        if role != "implementer":
            return READ_ONLY_EDITS % role
        root = os.path.realpath(repo_dir)
        for change in action.get("changes") or []:
            for target in (change["path"], change.get("to") or change["path"]):
                if os.path.commonpath([root, os.path.realpath(os.path.join(root, target))]) != root:
                    return OUTSIDE % target
    if tool == "shell" and role == "tester" and "git push" in " ".join(action.get("command", "").split()):
        return NO_PUSH
    return None
