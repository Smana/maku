"""Codex thread items as Maku's normalized harness events, and the log the bridge pages (Codex harness design H3)."""
import os
import shlex
import threading

MAX_TEXT = 64 << 10
SHELLS = ("bash", "sh", "zsh")
TOOL_ITEMS = ("commandExecution", "fileChange", "mcpToolCall")


def clip(text) -> str:
    text = str(text or "")
    return text if len(text) <= MAX_TEXT else text[:MAX_TEXT] + "\n[cut: %d more characters]" % (len(text) - MAX_TEXT)


def unwrap(command: str) -> str:
    """The script the model wrote: Codex runs it as `/bin/bash -lc '<script>'`, and the room classifies the script."""
    try:
        argv = shlex.split(command)
    except ValueError:
        return command
    if len(argv) == 3 and os.path.basename(argv[0]) in SHELLS and argv[1] in ("-lc", "-c"):
        return argv[2]
    return command


def tool_call(item: dict) -> tuple[str, dict]:
    """The tool name and arguments the room classifies: OpenCode's names for the shell and the patch tool."""
    kind = item.get("type")
    if kind == "commandExecution":
        return "shell", {"command": unwrap(str(item.get("command") or ""))}
    if kind == "fileChange":
        changes = []
        for c in item.get("changes") or []:
            how = c.get("kind") or {}
            changes.append({"path": str(c.get("path") or ""), "kind": how.get("type", ""), "diff": clip(c.get("diff")),
                            **({"to": str(how["move_path"])} if how.get("move_path") else {})})
        return "patch", {"path": changes[0]["path"] if changes else "", "changes": changes}
    arguments = item.get("arguments")
    return "%s_%s" % (item.get("server"), item.get("tool")), arguments if isinstance(arguments, dict) else {}


def _text(text) -> list[dict]:
    return [{"type": "text", "text": clip(text)}]


def _result_text(item: dict) -> str:
    parts = (item.get("result") or {}).get("content") or []
    return "\n".join(str(p.get("text") or "") for p in parts if isinstance(p, dict) and p.get("type") == "text")


def started(item: dict) -> dict | None:
    if item.get("type") not in TOOL_ITEMS:
        return None
    name, action = tool_call(item)
    return {"kind": "ActionEvent", "source": "agent", "tool_name": name, "tool_call_id": str(item.get("id") or ""), "action": action}


def completed(item: dict, rejected: str | None) -> dict | None:
    """The event of a finished item; rejected is why the driver declined it, None when it did not."""
    kind = item.get("type")
    if kind == "userMessage":
        text = "\n".join(str(p.get("text") or "") for p in item.get("content") or [] if p.get("type") == "text")
        return {"kind": "MessageEvent", "source": "user", "llm_message": {"content": _text(text)}}
    if kind == "agentMessage":
        return {"kind": "MessageEvent", "source": "agent", "llm_message": {"content": _text(item.get("text"))}} if item.get("text") else None
    if kind not in TOOL_ITEMS:
        return None
    base = {"source": "environment", "tool_name": tool_call(item)[0], "tool_call_id": str(item.get("id") or "")}
    status = item.get("status")
    if rejected is not None or status == "declined":
        return {**base, "kind": "UserRejectObservation", "rejection_reason": rejected or "declined"}
    if kind == "commandExecution":
        return {**base, "kind": "ObservationEvent",
                "observation": {"content": _text(item.get("aggregatedOutput")), "is_error": status != "completed"}}
    if status == "failed":
        detail = (item.get("error") or {}).get("message") if kind == "mcpToolCall" else "the patch did not apply"
        return {**base, "kind": "AgentErrorEvent", "error": clip(detail or "tool error")}
    return {**base, "kind": "ObservationEvent",
            "observation": {"content": _text(_result_text(item) if kind == "mcpToolCall" else "applied"), "is_error": False}}


def usage(last: dict) -> dict:
    """One response's tokens in the shape agent-run's budget reads: input without cache reads, output without reasoning."""
    cached, reasoning = int(last.get("cachedInputTokens") or 0), int(last.get("reasoningOutputTokens") or 0)
    return {"kind": "UsageEvent", "source": "agent", "usage": {
        "input": max(0, int(last.get("inputTokens") or 0) - cached),
        "output": max(0, int(last.get("outputTokens") or 0) - reasoning),
        "reasoning": reasoning, "cache": {"read": cached}}}


class EventLog:
    """Append-only, in memory: it lives as long as the conversation, and a restarted bridge reads it again."""

    def __init__(self):
        self._lock = threading.Lock()
        self._events: list[dict] = []

    def append(self, event: dict) -> None:
        with self._lock:
            self._events.append({"id": "codex-%08d" % len(self._events), **event})

    def page(self, page_id: str, limit: int, *, hide: tuple[str, ...] = ()) -> tuple[list[dict], str]:
        """Up to limit events from page_id, inclusive, and the first id of the next page ("" on the last)."""
        with self._lock:
            events = [e for e in self._events if e["kind"] not in hide]
        start = 0
        if page_id:
            start = next((i for i, e in enumerate(events) if e["id"] == page_id), len(events))
        end = start + max(1, limit)
        return events[start:end], events[end]["id"] if end < len(events) else ""
