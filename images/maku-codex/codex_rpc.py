"""JSON-RPC over the stdio of `codex app-server` (Codex harness design H3): one message per line, no "jsonrpc" field."""
import itertools
import json
import subprocess
import sys
import threading


class RpcError(Exception):
    """The app-server refused a request, or ended before it answered."""


class AppServer:
    """Owns the process and its pipes. on_message gets every notification and server request, on the reader thread."""

    def __init__(self, cmd: list[str], on_message, on_exit):
        self.cmd = cmd
        self.on_message = on_message
        self.on_exit = on_exit
        self.process: subprocess.Popen | None = None
        self._ids = itertools.count(1)
        self._lock = threading.Lock()
        self._waiting: dict[int, dict] = {}
        self._closed = False

    def start(self, *, cwd: str, env: dict) -> None:
        # stderr is inherited for the pod's log; the protocol owns stdout.
        self.process = subprocess.Popen(self.cmd, cwd=cwd, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                        text=True, encoding="utf-8", bufsize=1, start_new_session=True)
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self) -> None:
        for line in self.process.stdout:
            try:
                message = json.loads(line)
            except ValueError:
                print("agent-run: codex app-server wrote a line that is not JSON", file=sys.stderr, flush=True)
                continue
            if "method" in message:
                try:
                    self.on_message(message)
                except Exception as exc:  # noqa: BLE001 -- one message must not end the session's reader
                    print("agent-run: codex message %s failed: %s" % (message["method"], exc), file=sys.stderr, flush=True)
                    if "id" in message:
                        self.refuse(message["id"], "the driver failed on this request")
                continue
            with self._lock:
                slot = self._waiting.pop(message.get("id"), None)
            if slot is not None:
                slot["reply"] = message
                slot["done"].set()
        with self._lock:
            self._closed = True
            slots, self._waiting = list(self._waiting.values()), {}
        for slot in slots:
            slot["done"].set()
        self.on_exit()

    def _write(self, message: dict) -> None:
        data = json.dumps(message, ensure_ascii=False) + "\n"
        with self._lock:
            if self._closed or self.process is None:
                raise RpcError("the codex app-server is not running")
            try:
                self.process.stdin.write(data)
                self.process.stdin.flush()
            except OSError as exc:
                raise RpcError("the codex app-server closed its input") from exc

    def call(self, method: str, params: dict, timeout: float = 30) -> dict:
        """Send a request and wait for its result. Never from on_message: the reader would wait for itself."""
        rid, slot = next(self._ids), {"done": threading.Event(), "reply": None}
        with self._lock:
            self._waiting[rid] = slot
        try:
            self._write({"method": method, "id": rid, "params": params})
            if not slot["done"].wait(timeout):
                raise RpcError("%s was not answered in %ss" % (method, timeout))
        finally:
            with self._lock:
                self._waiting.pop(rid, None)
        reply = slot["reply"]
        if reply is None:
            raise RpcError("the codex app-server ended during %s" % method)
        if "error" in reply:
            raise RpcError("%s: %s" % (method, (reply["error"] or {}).get("message", "refused")))
        return reply.get("result") or {}

    def post(self, method: str, params: dict) -> None:
        """Send a request whose answer nobody waits for: safe from on_message."""
        self._write({"method": method, "id": next(self._ids), "params": params})

    def notify(self, method: str) -> None:
        self._write({"method": method})

    def answer(self, request_id, result: dict) -> None:
        self._write({"id": request_id, "result": result})

    def refuse(self, request_id, message: str) -> None:
        self._write({"id": request_id, "error": {"code": -32601, "message": message}})

    def stop(self, timeout: float) -> str:
        if self.process is None:
            return "not started"
        self.process.terminate()
        try:
            self.process.wait(max(0.5, timeout - 1))
            return "stopped"
        except subprocess.TimeoutExpired:
            self.process.kill()
        try:
            self.process.wait(1)
            return "killed"
        except subprocess.TimeoutExpired:
            return "killed, not yet reaped"
