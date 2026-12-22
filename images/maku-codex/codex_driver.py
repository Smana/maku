"""Codex app-server driver for agent-run (Codex harness design H3).

Codex speaks JSON-RPC on stdio, which only its parent process can reach. This driver is that parent: it
keeps the thread, the turn and the approvals, and serves the bridge the loopback HTTP it already reads.
"""
import os
import shutil
import sys
import threading
import time

import browser_tools
import codex_api
import codex_config
import codex_events
import codex_roles
from codex_rpc import AppServer, RpcError
from harness_driver import HarnessDriver
from harness_types import ConversationRequest, EventPage

REPO_DIR = "/workspace/repo"
DEFAULT_PORT = 8000
CONTINUE = "Continue."
DENIAL_ID = "maku-denial"
STEER_ID = "maku-steer"
MCP_APPROVAL = "mcp_tool_call"
PAGE = 100


class CodexDriver(HarnessDriver):
    """Drives one Codex thread for one run."""

    def __init__(self, env: dict, *, trace_env: dict | None = None, runner=None, home: str = codex_config.CODEX_HOME,
                 repo_dir: str = REPO_DIR, port: int = DEFAULT_PORT, command: list[str] | None = None):
        self.env = dict(env)
        self.trace_env = dict(trace_env or {})
        self.runner = runner
        self.home, self.repo_dir, self.port = home, repo_dir, port
        self.command = command or [shutil.which("codex-app-server") or "/usr/local/bin/codex-app-server"]
        self.role = (env.get("ROLE") or "").strip()
        self.model = (env.get("MODEL") or "agent-default").strip()
        self.effort = codex_config.effort_of(env)
        self.log = codex_events.EventLog()
        self.api: codex_api.LoopbackAPI | None = None
        self.server: AppServer | None = None
        self.proxies: list = []
        self._lock = threading.RLock()
        # A run with a room holds every call for the bridge from the first one; without a room nobody can answer.
        self._confirm = bool(env.get("BRIDGE_URL"))
        self._ready = self._starting = self._stopping = False
        self._cid = self._thread = self._turn = ""
        self._ended = ""  # how the last turn ended: completed, interrupted or failed
        self._stuck = ""
        self._calls: dict[str, tuple[str, dict]] = {}  # item id -> the tool and arguments shown to the room
        self._held: dict = {}  # JSON-RPC request id -> (item id, how to accept, how to decline)
        self._rejected: dict[str, str] = {}  # item id -> why
        self._queue: list[str] = []
        self._notes = 0
        self._steered: dict[str, str] = {}  # client id -> a message Codex took but has not yet put in the thread
        self._loop_events: list[dict] = []
        self._seen: set[str] = set()
        self._tracer = None

    # --- lifecycle -------------------------------------------------------------------------------------------

    def _traceparent(self) -> str | None:
        return self.trace_env.get("AGENT_RUN_TRACEPARENT") or self.env.get("TRACEPARENT") or self.trace_env.get("TRACEPARENT")

    def _mcp_servers(self) -> dict[str, str]:
        """The run's MCP servers behind the credential proxy, which re-reads each token for each request."""
        import mcp_proxy
        placeholder = self.env.get("MCP_TOKEN") or "maku-egress-injected" if self.env.get("SUBSTRATE_MODE") == "1" else None
        servers = {}
        for name, url, token in (("platform", self.env.get("MCP_URL"), self.env.get("MCP_TOKEN_FILE")),
                                 ("cluster", self.env.get("CLUSTER_MCP_URL"), self.env.get("CLUSTER_MCP_TOKEN_FILE"))):
            if not url or not (token or placeholder):
                continue
            proxy = mcp_proxy.MCPCredentialProxy(upstream_url=url, token_file=token or None, traceparent=self._traceparent(),
                                                 vision=self.env.get("SCREENSHOTS_VISION") == "1", placeholder_token=placeholder)
            servers[name] = proxy.start()
            self.proxies.append(proxy)
        if browser := browser_tools.browser_url(self.env):
            servers["browser"] = browser
        return servers

    def _model_url(self) -> str:
        url, traceparent = self.env["LLM_BASE_URL"], self._traceparent()
        if not traceparent:
            return url
        import llm_proxy
        proxy = llm_proxy.LLMTraceparentProxy(url, traceparent)
        self.proxies.append(proxy)
        return proxy.start()

    def _token_file(self) -> str:
        if path := self.env.get("LLM_API_KEY_FILE"):
            return path
        # Substrate injects the credential at the egress: Codex only needs something to send.
        os.makedirs(self.home, mode=0o700, exist_ok=True)
        path = os.path.join(self.home, "placeholder")
        with open(path, "w", encoding="utf-8") as f:
            f.write(self.env.get("LLM_API_KEY") or "maku-egress-injected")
        return path

    def _server_env(self) -> dict[str, str]:
        out = {k: v for k, v in self.env.items() if not k.startswith("OTEL_")}
        out.setdefault("PATH", os.environ.get("PATH", "/usr/local/bin:/usr/bin:/bin"))
        out["CODEX_HOME"] = self.home
        return out

    def start(self) -> None:
        codex_config.write_home(self.home, model=self.model, base_url=self._model_url(), token_file=self._token_file(),
                                mcp_servers=self._mcp_servers())
        os.makedirs(self.repo_dir, exist_ok=True)  # agent-run clones into it after the start
        self.server = AppServer(self.command, self._on_message, self._on_exit)
        self.server.start(cwd=self.repo_dir, env=self._server_env())
        host = "0.0.0.0" if self.env.get("SUBSTRATE_MODE") == "1" else "127.0.0.1"
        self.api = codex_api.LoopbackAPI(self, host, self.port)
        self.api.start()

    def wait_ready(self, deadline_s: int = 120) -> None:
        self.server.call("initialize", {"clientInfo": {"name": "maku", "version": "1"}}, timeout=deadline_s)
        self.server.notify("initialized")
        self._ready = True

    def ready(self) -> bool:
        return self._ready

    def create_conversation(self, request: ConversationRequest) -> str:
        cid = request.env.get("CONVERSATION_ID") or self.env.get("CONVERSATION_ID") or "codex"
        # "untrusted" is the only policy that asks for every command and patch when Codex's own sandbox is off.
        started = self.server.call("thread/start", {
            "model": self.model, "modelProvider": codex_config.PROVIDER, "cwd": self.repo_dir,
            "approvalPolicy": "untrusted", "sandbox": "danger-full-access", "developerInstructions": request.rules,
        }, timeout=60)
        if started.get("approvalPolicy") != "untrusted" or started.get("modelProvider") != codex_config.PROVIDER:
            raise RuntimeError("codex did not take the run's approval policy or provider: refusing to run")
        with self._lock:
            self._thread, self._cid = started["thread"]["id"], cid
        self._attach_tracer(request.span)
        self.send(cid, request.task, run=True)
        return cid

    def close(self, conversation_id: str) -> None:
        if self._tracer is not None:
            self._tracer.flush()

    def stop(self, timeout: float = 10) -> str:
        self._stopping = True
        outcome = self.server.stop(timeout) if self.server is not None else "not started"
        for part in [self.api, *self.proxies]:
            if part is not None:
                part.stop()
        return outcome

    # --- what Codex says -------------------------------------------------------------------------------------

    def _on_exit(self) -> None:
        with self._lock:
            self._turn, self._starting, self._ended = "", False, "failed"
            self._held.clear()
        if not self._stopping:
            self.log.append({"kind": "ConversationErrorEvent", "source": "environment", "code": "harness_exited",
                             "detail": "the codex app-server ended"})

    def _on_message(self, message: dict) -> None:
        method, params = message["method"], message.get("params") or {}
        if "id" in message:
            self._on_request(message["id"], method, params)
            return
        if params.get("threadId") != self._thread:
            return
        if method == "turn/started":
            with self._lock:
                self._turn, self._starting, self._ended = params["turn"]["id"], False, ""
        elif method == "turn/completed":
            self._turn_completed(params["turn"])
        elif method == "item/started":
            if event := codex_events.started(params["item"]):
                with self._lock:
                    self._calls[event["tool_call_id"]] = (event["tool_name"], event["action"])
                self.log.append(event)
        elif method == "item/completed":
            self._item_completed(params["item"])
        elif method == "thread/tokenUsage/updated":
            self.log.append(codex_events.usage(params["tokenUsage"]["last"]))
        elif method == "serverRequest/resolved":
            with self._lock:
                self._held.pop(params.get("requestId"), None)

    def _item_completed(self, item: dict) -> None:
        client_id = str(item.get("clientId") or "") if item.get("type") == "userMessage" else ""
        if client_id.startswith(DENIAL_ID):
            return  # the driver's own note: the rejection event carries it
        with self._lock:
            self._steered.pop(client_id, None)
            self._calls.pop(item.get("id"), None)
            rejected = self._rejected.pop(item.get("id"), None)
        if event := codex_events.completed(item, rejected):
            self.log.append(event)

    def _turn_completed(self, turn: dict) -> None:
        status = turn.get("status") or "failed"
        if status == "failed":
            error = turn.get("error") or {}
            info = error.get("codexErrorInfo")
            code = info if isinstance(info, str) else next(iter(info), "error") if isinstance(info, dict) else "error"
            self.log.append({"kind": "ConversationErrorEvent", "source": "environment", "code": code,
                             "detail": codex_events.clip(error.get("message"))})
        elif status == "interrupted":
            self.log.append({"kind": "InterruptEvent", "source": "environment"})
        with self._lock:
            self._turn, self._starting, self._ended = "", False, status
            self._held.clear()
            # Codex drops a steered message its turn ended before reading: it opens the next turn instead.
            self._queue, self._steered = list(self._steered.values()) + self._queue, {}

    def _on_request(self, request_id, method: str, params: dict) -> None:
        """An approval. What the driver does not know, it refuses: a new kind of request never runs unread."""
        if method in ("item/commandExecution/requestApproval", "item/fileChange/requestApproval"):
            item_id, yes, no = params.get("itemId"), {"decision": "accept"}, {"decision": "decline"}
            known = params.get("kind", "command") == "command"
        elif method == "mcpServer/elicitation/request":
            item_id = self._mcp_item(params)
            yes, no = {"action": "accept", "content": None}, {"action": "decline", "content": None}
            known = bool(item_id)
        else:
            self.server.refuse(request_id, "maku does not answer %s" % method)
            return
        with self._lock:
            call = self._calls.get(item_id)
        if not known or call is None:
            self.server.answer(request_id, no)
            return
        why = codex_roles.denial(self.role, call[0], call[1], self.repo_dir)
        if why:
            self._reject(request_id, item_id, no, why)
        elif self._confirm:
            with self._lock:
                self._held[request_id] = (item_id, yes, no)
        else:
            self.server.answer(request_id, yes)

    def _mcp_item(self, params: dict) -> str:
        """The started MCP call this approval is for; "" for a server's own question."""
        meta = params.get("_meta") or {}
        if meta.get("codex_approval_kind") != MCP_APPROVAL:
            return ""
        name = "%s_%s" % (params.get("serverName"), meta.get("tool_name"))
        with self._lock:
            held = {item for item, _, _ in self._held.values()}
            return next((i for i, (tool, _) in self._calls.items() if tool == name and i not in held), "")

    def _reject(self, request_id, item_id: str, no: dict, why: str) -> None:
        """Decline, with the reason: Codex's answer has no field for one, so it goes in first as a message."""
        with self._lock:
            self._rejected[item_id] = why
            self._notes += 1
            note = {"threadId": self._thread, "expectedTurnId": self._turn, "input": [{"type": "text", "text": why}],
                    "clientUserMessageId": "%s-%d" % (DENIAL_ID, self._notes)}
        self.server.post("turn/steer", note)
        self.server.answer(request_id, no)

    # --- what the bridge and agent-run ask -------------------------------------------------------------------

    def conversation_id(self) -> str:
        return self._cid

    def always_confirm(self) -> None:
        self._confirm = True

    def respond(self, accept: bool, reason: str) -> None:
        """Answer every held call at once, as the bridge's confirmer expects."""
        with self._lock:
            held, self._held = self._held, {}
        for request_id, (item_id, yes, no) in held.items():
            if accept:
                self.server.answer(request_id, yes)
            else:
                self._reject(request_id, item_id, no, reason or "Declined.")

    def status(self, conversation_id: str) -> str:
        with self._lock:
            if self._stuck:
                return "stuck"
            if self._held:
                return "waiting_for_confirmation"
            if self._turn or self._starting:
                return "running"
            return {"completed": "finished", "interrupted": "paused", "failed": "error"}.get(self._ended, "idle")

    def events(self, conversation_id: str, cursor: str = "") -> EventPage:
        items, following = self.log.page(cursor, PAGE)
        return EventPage(items=items, next_cursor=following)

    def send(self, conversation_id: str, text: str, run: bool = True) -> None:
        with self._lock:
            turn = self._turn
            self._notes += 1
            client_id = "%s-%d" % (STEER_ID, self._notes)
            if turn:
                self._steered[client_id] = text
            else:
                self._queue.append(text)
        if turn:
            try:
                self.server.call("turn/steer", {"threadId": self._thread, "expectedTurnId": turn, "clientUserMessageId": client_id,
                                                "input": [{"type": "text", "text": text}]})
                return
            except RpcError:  # the turn ended under it: the message opens the next one
                with self._lock:
                    if self._steered.pop(client_id, None) is not None:
                        self._queue.append(text)
        if run:
            self.run()

    def run(self) -> bool:
        """Start a turn with the queued messages. False while one runs: it never answers a held call."""
        with self._lock:
            if self._turn or self._starting:
                return False
            texts, self._queue = self._queue or [CONTINUE], []
            self._starting = True
        try:
            self.server.call("turn/start", {"threadId": self._thread, "effort": self.effort,
                                            "input": [{"type": "text", "text": t} for t in texts]})
        except RpcError:
            with self._lock:
                self._starting, self._queue = False, texts + self._queue
            raise
        return True

    def interrupt(self, conversation_id: str, timeout: float = 10) -> None:
        with self._lock:
            turn = self._turn
        if not turn:
            return
        self.server.call("turn/interrupt", {"threadId": self._thread, "turnId": turn}, timeout=timeout)
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            with self._lock:
                if self._turn != turn:
                    return
            time.sleep(0.05)

    # --- agent-run's own observers ---------------------------------------------------------------------------

    def _attach_tracer(self, span) -> None:
        if span is not None:
            import event_tracing
            self._tracer = event_tracing.EventTracer(root_span=span)

    def on_event(self, event: dict) -> None:
        """Feed each event once to the tracer and the stuck detector."""
        if event["id"] in self._seen:
            return
        self._seen.add(event["id"])
        if self._tracer is not None:
            self._tracer.consume(event)
        self._loop_events.append(event)
        if self._stuck:
            return
        import loop_guard
        if pattern := loop_guard.detect(self._loop_events):
            with self._lock:
                self._stuck = pattern
            try:
                self.interrupt(self._cid, timeout=5)
            except RpcError as exc:
                print("agent-run: codex stuck interrupt failed: %s" % exc, file=sys.stderr, flush=True)
