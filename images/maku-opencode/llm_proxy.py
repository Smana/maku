"""Loopback model proxy that parents OpenCode's requests on the run's trace."""
import http.server
import threading
import urllib.error
import urllib.request

MAX_REQUEST_BYTES = 16 << 20
STREAM_CHUNK_BYTES = 64 << 10
UPSTREAM_TIMEOUT_S = 300


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


_OPENER = urllib.request.build_opener(_NoRedirect)


class LLMTraceparentProxy:
    """Replaces per-request trace context without changing credentials or streaming responses."""

    def __init__(self, upstream_url: str, traceparent: str, timeout: float = UPSTREAM_TIMEOUT_S):
        self.upstream_url = upstream_url.rstrip("/")
        self.traceparent = traceparent
        self.timeout = timeout
        self._server: http.server.ThreadingHTTPServer | None = None
        self._thread: threading.Thread | None = None

    @property
    def url(self) -> str:
        if self._server is None:
            raise RuntimeError("LLMTraceparentProxy has not started")
        host, port = self._server.server_address
        return f"http://{host}:{port}"

    def start(self) -> str:
        proxy = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self) -> None:  # noqa: N802
                try:
                    length = int(self.headers.get("Content-Length") or 0)
                except ValueError:
                    self.send_error(400, "invalid content length")
                    return
                if length < 0 or length > MAX_REQUEST_BYTES:
                    self.send_error(413, "request body too large")
                    return
                body = self.rfile.read(length) if length else None
                headers = {}
                for key in ("Content-Type", "Accept", "Authorization"):
                    if value := self.headers.get(key):
                        headers[key] = value
                headers["traceparent"] = proxy.traceparent
                request = urllib.request.Request(
                    proxy.upstream_url + self.path, data=body, method="POST", headers=headers,
                )
                try:
                    response = _OPENER.open(request, timeout=proxy.timeout)
                except urllib.error.HTTPError as exc:
                    response = exc
                except OSError:
                    self.send_error(502, "upstream unavailable")
                    return
                with response:
                    self.send_response(response.status)
                    for key in ("Content-Type", "Content-Length", "Retry-After"):
                        if value := response.headers.get(key):
                            self.send_header(key, value)
                    self.end_headers()
                    try:
                        while chunk := response.read(STREAM_CHUNK_BYTES):
                            self.wfile.write(chunk)
                            self.wfile.flush()
                    except (BrokenPipeError, ConnectionResetError):
                        pass

            def log_message(self, *args) -> None:
                pass

        self._server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self._server.daemon_threads = True
        self._thread = threading.Thread(target=self._server.serve_forever, daemon=True)
        self._thread.start()
        return self.url

    def stop(self) -> None:
        if self._server is not None:
            self._server.shutdown()
            self._server.server_close()
            self._server = None
        if self._thread is not None:
            self._thread.join(timeout=2)
            self._thread = None
