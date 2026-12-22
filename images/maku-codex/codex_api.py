"""The loopback HTTP the bridge reads: agent-server's conversation routes, over a CodexDriver (design H3)."""
import http.server
import json
import threading
import urllib.parse

from codex_rpc import RpcError

MAX_BODY = 1 << 20
MAX_LIMIT = 100
# agent-run counts these for the budget; the room has no use for them.
HIDDEN = ("UsageEvent",)


class LoopbackAPI:
    def __init__(self, driver, host: str, port: int):
        api = self
        self.driver = driver

        class Handler(http.server.BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def do_GET(self) -> None:  # noqa: N802
                self._send(*api.get(self.path))

            def do_POST(self) -> None:  # noqa: N802
                length = int(self.headers.get("Content-Length") or 0)
                if length > MAX_BODY:
                    self.close_connection = True
                    self._send(413, {})
                    return
                raw = self.rfile.read(length)
                try:
                    body = json.loads(raw) if raw.strip() else {}
                except ValueError:
                    self._send(400, {})
                    return
                self._send(*api.post(self.path, body))

            def _send(self, code: int, body: dict) -> None:
                data = json.dumps(body, ensure_ascii=False).encode("utf-8")
                self.send_response(code)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

            def log_message(self, *args) -> None:
                pass

        self._server = http.server.ThreadingHTTPServer((host, port), Handler)
        self._server.daemon_threads = True
        self.port = self._server.server_address[1]

    def start(self) -> None:
        threading.Thread(target=self._server.serve_forever, daemon=True).start()

    def stop(self) -> None:
        self._server.shutdown()
        self._server.server_close()

    def _route(self, path: str) -> str | None:
        """What follows this run's conversation, or None for another path or before it exists."""
        cid = self.driver.conversation_id()
        base = "/api/conversations/" + urllib.parse.quote(cid, safe="")
        if not cid or not (path == base or path.startswith(base + "/")):
            return None
        return path[len(base):]

    def get(self, target: str) -> tuple[int, dict]:
        url = urllib.parse.urlsplit(target)
        if url.path in ("/health", "/ready"):
            return (200, {}) if self.driver.ready() else (503, {})
        route, cid = self._route(url.path), self.driver.conversation_id()
        if route == "":
            return 200, {"id": cid, "execution_status": self.driver.status(cid), "tags": {"effort": self.driver.effort}}
        if route == "/events/search":
            query = urllib.parse.parse_qs(url.query)
            try:
                limit = min(MAX_LIMIT, max(1, int(query.get("limit", [MAX_LIMIT])[0])))
            except ValueError:
                return 400, {}
            items, following = self.driver.log.page(query.get("page_id", [""])[0], limit, hide=HIDDEN)
            return 200, {"items": items, "next_page_id": following or None}
        return 404, {}

    def post(self, path: str, body) -> tuple[int, dict]:
        route, cid = self._route(path), self.driver.conversation_id()
        if route is None or not isinstance(body, dict):
            return 404 if route is None else 400, {}
        try:
            if route == "/events":
                text = "\n".join(str(p.get("text") or "") for p in body.get("content") or [] if isinstance(p, dict))
                self.driver.send(cid, text, run=body.get("run") is True)
            elif route == "/events/respond_to_confirmation":
                self.driver.respond(body.get("accept") is True, str(body.get("reason") or ""))
            elif route == "/run":
                return (200, {}) if self.driver.run() else (409, {})
            elif route == "/interrupt":
                self.driver.interrupt(cid)
            elif route == "/confirmation_policy":
                if (body.get("policy") or {}).get("kind") != "AlwaysConfirm":
                    return 400, {}
                self.driver.always_confirm()
            else:
                return 404, {}
        except RpcError:
            return 502, {}
        return 200, {}
