"""A scripted Responses provider and MCP server on loopback, for the tests that run the pinned Codex binary."""
import http.server
import json
import threading


def message(text: str) -> dict:
    return {"type": "message", "role": "assistant", "id": "msg", "content": [{"type": "output_text", "text": text}]}


def command(call_id: str, cmd: str, **more) -> dict:
    return {"type": "function_call", "id": "fc_" + call_id, "call_id": call_id, "name": "exec_command",
            "arguments": json.dumps({"cmd": cmd, **more})}


def function(call_id: str, name: str, arguments: dict, namespace: str | None = None) -> dict:
    return {"type": "function_call", "id": "fc_" + call_id, "call_id": call_id, "name": name,
            **({"namespace": namespace} if namespace else {}), "arguments": json.dumps(arguments)}


def patch(call_id: str, text: str) -> dict:
    return {"type": "custom_tool_call", "id": "ct_" + call_id, "call_id": call_id, "name": "apply_patch", "input": text}


def add_file(path: str) -> str:
    return "*** Begin Patch\n*** Add File: %s\n+hello\n*** End Patch" % path


class _Server:
    def __init__(self, handler):
        self._server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
        self._server.daemon_threads = True
        self.port = self._server.server_address[1]
        threading.Thread(target=self._server.serve_forever, daemon=True).start()

    def close(self) -> None:
        self._server.shutdown()
        self._server.server_close()


class _Quiet(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args) -> None:
        pass

    def reply(self, code: int, data: bytes, content_type: str = "application/json", **headers) -> None:
        self.send_response(code)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(data)))
        for key, value in headers.items():
            self.send_header(key, value)
        self.end_headers()
        self.wfile.write(data)


class Provider(_Server):
    """Answers the n-th POST /responses with script[n], a list of output items, a callable(body), or an HTTP status."""

    USAGE = {"input_tokens": 1000, "input_tokens_details": {"cached_tokens": 200}, "output_tokens": 100,
             "output_tokens_details": {"reasoning_tokens": 40}, "total_tokens": 1100}

    def __init__(self, script: list):
        self.script, self.requests, self.other = script, [], []
        self.gates: dict[int, threading.Event] = {}
        self.arrived: dict[int, threading.Event] = {}
        lock, stub = threading.Lock(), self

        class Handler(_Quiet):
            def do_GET(self) -> None:  # noqa: N802
                stub.other.append("GET " + self.path)
                self.reply(404, b"{}")

            def do_POST(self) -> None:  # noqa: N802
                body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
                if not self.path.endswith("/responses"):
                    stub.other.append("POST " + self.path)
                    self.reply(404, b"{}")
                    return
                with lock:
                    n = len(stub.requests)
                    stub.requests.append({"path": self.path, "authorization": self.headers.get("Authorization"), "body": body})
                if n in stub.arrived:
                    stub.arrived[n].set()
                if n in stub.gates:
                    stub.gates[n].wait(20)
                step = stub.script[n] if n < len(stub.script) else [message("done")]
                if callable(step):
                    step = step(body)
                if isinstance(step, int):
                    self.reply(step, json.dumps({"error": {"message": "stub says %d" % step}}).encode())
                    return
                events = [{"type": "response.created", "response": {"id": "r%d" % n}}]
                events += [{"type": "response.output_item.done", "output_index": i, "item": item} for i, item in enumerate(step)]
                events += [{"type": "response.completed", "response": {"id": "r%d" % n, "usage": stub.USAGE}}]
                data = "".join("event: %s\ndata: %s\n\n" % (e["type"], json.dumps(e)) for e in events)
                try:
                    self.reply(200, data.encode(), "text/event-stream")
                except (BrokenPipeError, ConnectionResetError):
                    pass

        super().__init__(Handler)

    def hold(self, n: int) -> tuple[threading.Event, threading.Event]:
        """Make the n-th request wait: (set when it arrives, set to let it be answered)."""
        self.arrived[n], self.gates[n] = threading.Event(), threading.Event()
        return self.arrived[n], self.gates[n]

    def tools(self, n: int = 0) -> list[str]:
        return sorted(t.get("name") or t.get("type") for t in self.requests[n]["body"].get("tools") or [])

    def text(self, n: int) -> str:
        return json.dumps(self.requests[n]["body"]["input"], ensure_ascii=False)


class MCP(_Server):
    """A streamable-HTTP MCP server with one tool, echo, that records its calls."""

    def __init__(self):
        self.calls: list[dict] = []
        stub = self

        class Handler(_Quiet):
            def do_GET(self) -> None:  # noqa: N802
                self.reply(405, b"")

            def do_DELETE(self) -> None:  # noqa: N802
                self.reply(200, b"")

            def do_POST(self) -> None:  # noqa: N802
                msg = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)))
                method = msg.get("method")
                if "id" not in msg:
                    self.reply(202, b"")
                    return
                if method == "initialize":
                    result = {"protocolVersion": msg["params"]["protocolVersion"], "capabilities": {"tools": {}},
                              "serverInfo": {"name": "stub", "version": "1"}}
                elif method == "tools/list":
                    result = {"tools": [{"name": "echo", "description": "echo", "inputSchema": {
                        "type": "object", "properties": {"text": {"type": "string"}}}}]}
                elif method == "tools/call":
                    stub.calls.append(msg["params"])
                    result = {"content": [{"type": "text", "text": "echo: " + msg["params"]["arguments"].get("text", "")}]}
                else:
                    self.reply(200, json.dumps({"jsonrpc": "2.0", "id": msg["id"], "error": {"code": -32601, "message": "no"}}).encode())
                    return
                self.reply(200, json.dumps({"jsonrpc": "2.0", "id": msg["id"], "result": result}).encode())

        super().__init__(Handler)
