#!/agent-server/.venv/bin/python
"""gh pr create / gh pr edit, then this run's provenance footer on the pull request (SP2 design §5).

Appended after the create or body-modifying edit, so every way of writing the
body (--body, --body-file, --fill, a template, or a later `gh pr edit` with a
body flag) gets it. A provenance hint, never authorisation (SP3 ruling TB): a
pull request opened or rewritten through `gh api` still has none. What binds
commits to the factory is GitHub's record of who pushed the branch
(agent-platform#76).

The footer is still the harness's, never the model's. It is always the last
paragraph, and every line of the body a line-anchored reader would take for an
`Agent-*` key, in any case, is prefixed with MARK first: the model's text
stays readable, but no longer reads as provenance, and cannot pre-empt the
real footer by containing it.
"""
import os
import re
import subprocess
import sys
from typing import NamedTuple
from urllib.parse import urlsplit

GH = "/usr/local/lib/gh-real"
PR_URL = re.compile(r"https://github\.com/[^/\s]+/[^/\s]+/pull/[0-9]+")
# SP3 ruling SW: Agent-Task is the task id everywhere; the issue or PR URL has its own key.
FIELDS = (("Agent-Room", "ROOM_ID"), ("Agent-Run", "RUN_ID"), ("Agent-Role", "ROLE"),
          ("Agent-Task", "TASK_ID"), ("Agent-Task-URL", "TASK_URL"), ("Agent-Model", "MODEL"),
          ("Agent-Routine", "AGENT_ROUTINE"), ("Agent-Routine-Prompt-SHA", "AGENT_ROUTINE_PROMPT_SHA"),
          ("Agent-Lessons", "AGENT_LESSONS"), ("Agent-Skills", "AGENT_SKILLS"))
# The run's offered skills, as the bootstrap wrote them (skills for task runs): name@short, comma
# separated. Agent-Skills keeps only those skill_list marks loaded.
SKILLS_FILE = "/workspace/.agent-skills"
SKILL_PIN = re.compile(r"[a-z0-9][-a-z0-9]{0,63}@[0-9a-f]{7}")
# D9's 20 skills a role, each name@short at most 72 characters: the list is whole or absent, never cut,
# since a shorter one would misstate what the run loaded.
MAX_SKILLS, MAX_SKILLS_LEN = 20, 1600
# gh pr create flags that take a separate value argument so with_draft never mistakes a value for a flag.
VALUE_FLAGS = frozenset({
    "-a", "--assignee", "--attach", "-B", "--base", "-b", "--body", "-F", "--body-file",
    "-H", "--head", "-l", "--label", "-m", "--milestone", "-p", "--project",
    "--recover", "-R", "--repo", "-r", "--reviewer", "-T", "--template", "-t", "--title",
})
# gh pr edit flags that take a separate value argument so argument parsing never mistakes a value for a flag or PR ref.
EDIT_VALUE_FLAGS = frozenset({
    "--add-assignee", "--add-label", "--add-project", "--add-reviewer",
    "--attach", "-B", "--base", "-b", "--body", "-F", "--body-file",
    "-m", "--milestone", "-R", "--repo",
    "--remove-assignee", "--remove-label", "--remove-project", "--remove-reviewer",
    "-t", "--title",
})
# The whole namespace, so a prefix reader never takes `Agent-Run-Id:` for Agent-Run.
OWNED = re.compile(r"^[ \t]*agent-[a-z0-9-]*[ \t]*:", re.IGNORECASE | re.MULTILINE)
MARK = "(agent-written) "
# No C0/C1 control or Unicode line separator: each would start a line of its own.
PRINTABLE = re.compile(r"[^\x00-\x1f\x7f-\x9f\u2028\u2029]{1,256}\Z")


class ParsedArgs(NamedTuple):
    subcommand: str
    repo: str | None
    pr_ref: str | None
    has_body: bool
    is_help: bool


def parse_pr_argv(argv: list) -> ParsedArgs:
    """Parse `gh pr ...` arguments for subcommand, -R/--repo, positional PR ref, body flags, and --help."""
    subcommand = ""
    repo = None
    pr_ref = None
    has_body = False
    is_help = False
    i = 1 if argv and argv[0] == "pr" else 0
    while i < len(argv):
        arg = argv[i]
        if arg == "--":
            if subcommand == "edit" and pr_ref is None and i + 1 < len(argv):
                pr_ref = argv[i + 1]
            break
        if arg in ("-h", "--help") or arg.lower() in ("--help=true", "--help=1"):
            is_help = True
            i += 1
            continue
        if arg in ("-R", "--repo"):
            if i + 1 < len(argv):
                repo = argv[i + 1]
            i += 2
            continue
        if arg.startswith("--repo="):
            repo = arg[len("--repo="):]
            i += 1
            continue
        if arg.startswith("-R") and len(arg) > 2:
            repo = arg[3:] if arg.startswith("-R=") else arg[2:]
            i += 1
            continue
        if not subcommand:
            if not arg.startswith("-"):
                subcommand = arg
            i += 1
            continue
        value_flags = EDIT_VALUE_FLAGS if subcommand == "edit" else VALUE_FLAGS
        if arg in ("-b", "--body", "-F", "--body-file"):
            has_body = True
            i += 2
            continue
        if (arg.startswith("--body=") or arg.startswith("--body-file=")
                or (arg.startswith("-b") and len(arg) > 2)
                or (arg.startswith("-F") and len(arg) > 2)):
            has_body = True
            i += 1
            continue
        if arg in value_flags:
            i += 2
            continue
        if arg.startswith("-"):
            i += 1
            continue
        if subcommand == "edit" and pr_ref is None:
            pr_ref = arg
        i += 1
    return ParsedArgs(subcommand, repo, pr_ref, has_body, is_help)


def value(env: dict, var: str) -> str:
    v = env.get(var) or ""
    if var == "AGENT_SKILLS":
        return skills_value(v)
    if not PRINTABLE.match(v):
        return ""
    if var == "TASK_URL":
        url = urlsplit(v)
        if url.scheme != "https" or url.netloc != "github.com":
            return ""
    if var == "AGENT_LESSONS":
        return ", ".join(part.strip() for part in v.split(",") if part.strip())
    return v


def skills_value(v: str) -> str:
    """The Agent-Skills value, its own bound rather than PRINTABLE's: every part name@short, at most
    MAX_SKILLS of them in MAX_SKILLS_LEN characters; "" otherwise."""
    if len(v) > MAX_SKILLS_LEN:
        return ""
    parts = [p.strip() for p in v.split(",") if p.strip()]
    if len(parts) > MAX_SKILLS or not all(SKILL_PIN.fullmatch(p) for p in parts):
        return ""
    return ", ".join(parts)


def with_skills(env: dict, call=None) -> dict:
    """env with AGENT_SKILLS the skills the run loaded (skills for task runs): the bootstrap file's
    name@short entries, in its order, that skill_list marks loaded, a served skill_load; none, an
    unreadable file or a failed answer leaves it out. An inherited AGENT_SKILLS is dropped: the
    model's shell can set any variable on `gh`, and only the broker's record of loads counts.
    call() is skill_list's answer; skill_list(env) by default. Never raises: a provenance hint."""
    env = {k: v for k, v in env.items() if k != "AGENT_SKILLS"}
    try:
        with open(SKILLS_FILE) as f:
            offered = f.read(4096)
    except (OSError, ValueError):
        return env
    loaded = loaded_skills(offered, call or (lambda: skill_list(env)))
    return {**env, "AGENT_SKILLS": loaded} if loaded else env


def loaded_skills(offered: str, call) -> str:
    """The offered entries whose skill call()'s answer marks loaded at the same commit; "" on any failure."""
    try:
        answer = call()
        commit, listed = answer["commit"], answer["skills"]
        loaded = {s["name"] for s in listed if isinstance(s, dict) and s.get("loaded") is True}
        short = commit[:7]
        return ", ".join(p for p in (p.strip() for p in offered.split(","))
                         if p.partition("@")[0] in loaded and p.partition("@")[2] == short)
    except Exception:  # noqa: BLE001 -- no answer, no trailer: the gh command never fails for it
        return ""


def skill_list(env: dict) -> dict:
    """skill_list's answer through agent-run's MCP client, the harness marker and MCP_TOKEN_FILE's bearer."""
    if not env.get("MCP_URL"):
        raise RuntimeError("the run has no MCP_URL")
    sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
    import agent_run

    client = agent_run.ProgressNotes(env["MCP_URL"], env.get("ROLE") or "agent", token_file=env.get("MCP_TOKEN_FILE"))
    try:
        return agent_run._answer(client.harness_call("skill_list", {}))
    finally:
        client.close()


def lines(text: str) -> str:
    """Every line break a renderer or a reader might honour (lone CR, VT, FF, NEL, U+2028...) as \\n."""
    return "\n".join(text.splitlines())


def neutralise(text: str) -> str:
    return OWNED.sub(lambda m: MARK + m.group(0), lines(text))


def footer(env: dict) -> str:
    return "\n".join("%s: %s" % (key, value(env, var)) for key, var in FIELDS if value(env, var))


def with_footer(body: str, env: dict) -> str | None:
    """The body ending with the footer, or None when it already does and nothing above forges it."""
    tail = "---\n" + footer(env)
    text = lines(body).rstrip()
    ends = text == tail or text.endswith("\n\n" + tail)
    head = text[:-len(tail)].rstrip() if ends else text
    clean = neutralise(head)
    if ends and clean == head:
        return None
    return (clean + "\n\n" if clean else "") + tail + "\n"


def with_draft(argv: list, env: dict) -> list:
    """Inject --draft on gh pr create/new when AGENT_PR_DRAFT=1 without duplicating existing flags or altering help/positional args."""
    if env.get("AGENT_PR_DRAFT") != "1":
        return list(argv)
    parsed = parse_pr_argv(argv)
    if parsed.subcommand not in ("create", "new") or parsed.is_help:
        return list(argv)
    out = list(argv)
    has_draft = False
    dashdash_idx = None
    i = 0
    while i < len(out):
        arg = out[i]
        if arg == "--":
            dashdash_idx = i
            break
        if arg in ("-h", "--help"):
            return list(argv)
        if arg in VALUE_FLAGS:
            i += 2
            continue
        low = arg.lower()
        if arg in ("--draft", "-d") or low in ("--draft=true", "--draft=1"):
            has_draft = True
        elif low in ("--draft=false", "--draft=0"):
            out[i] = "--draft"
            has_draft = True
        i += 1
    if not has_draft:
        if dashdash_idx is not None:
            out.insert(dashdash_idx, "--draft")
        else:
            out.append("--draft")
    return out


def main(argv: list, env: dict) -> int:
    parsed = parse_pr_argv(argv)
    is_edit = parsed.subcommand == "edit"
    run_argv = list(argv) if is_edit else with_draft(argv, env)
    done = subprocess.run([GH] + run_argv, stdout=subprocess.PIPE, text=True)
    sys.stdout.write(done.stdout or "")
    sys.stdout.flush()
    if done.returncode != 0 or not value(env, "RUN_ID") or parsed.is_help:
        return done.returncode
    match = PR_URL.search(done.stdout or "")
    if is_edit:
        if not parsed.has_body:
            return done.returncode
        ref = match.group(0) if match else parsed.pr_ref
    else:
        if not match:
            return done.returncode
        ref = match.group(0)
    repo_flags = ["-R", parsed.repo] if parsed.repo else []
    try:
        if not ref:
            resolved = subprocess.run(
                [GH, "pr", "view", *repo_flags, "--json", "url", "--jq", ".url"],
                check=True, capture_output=True, text=True,
            ).stdout.strip()
            if not resolved:
                raise RuntimeError("could not determine pull request reference")
            ref = resolved
        body = subprocess.run(
            [GH, "pr", "view", *repo_flags, ref, "--json", "body", "--jq", ".body"],
            check=True, capture_output=True, text=True,
        ).stdout
        # Asked only now, after the PR exists: a load the run made before this call counts.
        new = with_footer(body, with_skills(env))
        if new is not None:
            subprocess.run(
                [GH, "pr", "edit", *repo_flags, ref, "--body-file", "-"],
                input=new, check=True, capture_output=True, text=True,
            )
    except (subprocess.CalledProcessError, RuntimeError) as exc:
        # Fail closed: an unedited body may end with a footer the model wrote.
        action = "edited" if is_edit else "created"
        detail = (exc.stderr or str(exc)).strip() if isinstance(exc, subprocess.CalledProcessError) else str(exc)
        target = ref or "pull request"
        print("gh: %s was %s, but its provenance footer could not be written, so its body "
              "is not trustworthy; fix or close it before going on: %s" % (target, action, detail),
              file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:], dict(os.environ)))
