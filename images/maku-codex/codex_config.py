"""The Codex home of one run: config.toml, the model catalog and where they live (Codex harness design H2, H3)."""
import json
import os
import tempfile

CODEX_HOME = "/workspace/.codex"
PROVIDER = "gateway"
EFFORTS = ("low", "medium", "high")
CONTEXT_WINDOW = 200_000
TOKEN_REFRESH_MS = 60_000

# Codex features a run never uses. Each adds a tool the room cannot classify, or a request outside the
# run's allow-list. unified_exec_tty is the one that must never come back: with it, write_stdin feeds a
# shell the room approved once, and nothing asks again (tests/test_codex_contract.py pins both halves).
DISABLED_FEATURES = (
    "apps", "browser_use", "browser_use_external", "computer_use", "goals", "hooks", "image_generation",
    "in_app_browser", "model_catalog_lookup", "plugin_sharing", "plugins", "remote_plugin",
    "shell_snapshot", "skill_mcp_dependency_install", "sleep_tool", "tool_suggest", "unified_exec_tty",
    "view_image", "workspace_dependencies",
)


def _s(value: str) -> str:
    """A TOML basic string: JSON's escapes are a subset of TOML's."""
    return json.dumps(value, ensure_ascii=False)


def effort_of(env: dict) -> str:
    effort = (env.get("LLM_REASONING_EFFORT") or "high").strip().lower()
    return effort if effort in EFFORTS else "high"


def model_catalog(model: str) -> dict:
    """The one model Codex may name: the run's gateway alias."""
    return {"models": [{
        "slug": model,
        "display_name": model,
        "base_instructions": "You are a coding agent working in a repository clone.",
        "supported_reasoning_levels": [{"effort": e, "description": e} for e in EFFORTS],
        "default_reasoning_level": "high",
        "shell_type": "unified_exec",
        "apply_patch_tool_type": "freeform",
        "visibility": "list",
        "supported_in_api": True,
        "priority": 0,
        "support_verbosity": False,
        "truncation_policy": {"mode": "tokens", "limit": 10_000},
        "supports_parallel_tool_calls": False,
        "context_window": CONTEXT_WINDOW,
        "experimental_supported_tools": [],
    }]}


def config_toml(model: str, base_url: str, token_file: str, catalog_path: str, mcp_servers: dict[str, str]) -> str:
    """config.toml: one provider, the gateway, whose bearer a command re-reads from token_file."""
    lines = [
        f"model = {_s(model)}",
        f"model_provider = {_s(PROVIDER)}",
        f"model_catalog_json = {_s(catalog_path)}",
        'web_search = "disabled"',
        "check_for_update_on_startup = false",
        # A login shell reads /etc/profile, and Alpine's resets PATH: the run's own tools would be gone.
        "allow_login_shell = false",
        # The merged AGENTS.md comes in the rules (guidance.py), never the checkout's copy.
        "project_doc_max_bytes = 0",
        "",
        "[analytics]",
        "enabled = false",
        "",
        "[feedback]",
        "enabled = false",
        "",
        "[otel]",
        'exporter = "none"',
        'trace_exporter = "none"',
        'metrics_exporter = "none"',
        "",
        "[features]",
        *(f"{name} = false" for name in DISABLED_FEATURES),
        "",
        "[agents]",
        "enabled = false",
        "",
        "[skills]",
        "include_instructions = false",
        "bundled = {enabled = false}",
        "",
        f"[model_providers.{PROVIDER}]",
        f"name = {_s(PROVIDER)}",
        f"base_url = {_s(base_url)}",
        'wire_api = "responses"',
        "supports_websockets = false",
        "",
        f"[model_providers.{PROVIDER}.auth]",
        'command = "/bin/cat"',
        f"args = [{_s(token_file)}]",
        f"refresh_interval_ms = {TOKEN_REFRESH_MS}",
    ]
    for name, url in sorted(mcp_servers.items()):
        lines += ["", f"[mcp_servers.{name}]", f"url = {_s(url)}", 'default_tools_approval_mode = "prompt"']
    return "\n".join(lines) + "\n"


def _write(path: str, text: str) -> None:
    fd, tmp = tempfile.mkstemp(prefix=".tmp-", dir=os.path.dirname(path))
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        f.write(text)
    os.chmod(tmp, 0o600)
    os.replace(tmp, path)


def write_home(home: str, *, model: str, base_url: str, token_file: str, mcp_servers: dict[str, str]) -> None:
    """Write CODEX_HOME. No secret is in it: the token stays in its mounted file."""
    os.makedirs(home, mode=0o700, exist_ok=True)
    catalog = os.path.join(home, "models.json")
    _write(catalog, json.dumps(model_catalog(model), indent=2) + "\n")
    _write(os.path.join(home, "config.toml"), config_toml(model, base_url, token_file, catalog, mcp_servers))
