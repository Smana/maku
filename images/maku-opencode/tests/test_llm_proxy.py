"""The model traceparent proxy isolates runs and leaves credentials untouched."""
import http.server
import json
import os
import sys
import threading
import unittest
import urllib.request

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)

import llm_proxy  # noqa: E402

TP = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
OTHER_TP = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
UNRELATED = "00-11111111111111111111111111111111-2222222222222222-01"


class Upstream(http.server.BaseHTTPRequestHandler):
    seen = []

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        Upstream.seen.append({"path": self.path, "body": body.decode(), "traceparent": self.headers.get("traceparent"),
                              "authorization": self.headers.get("Authorization")})
        raw = b'data: {"ok":true}\n\n'
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *args):
        pass


class LLMTraceparentProxyTest(unittest.TestCase):
    def test_each_proxy_uses_its_own_run_context_and_forwards_auth(self):
        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
        server.daemon_threads = True
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        upstream = "http://127.0.0.1:%d/v1" % server.server_port
        first = llm_proxy.LLMTraceparentProxy(upstream, TP)
        second = llm_proxy.LLMTraceparentProxy(upstream, OTHER_TP)
        first.start()
        second.start()
        self.addCleanup(second.stop)
        self.addCleanup(first.stop)
        Upstream.seen = []

        for proxy, token, incoming in ((first, "key-one", UNRELATED), (first, "key-two", TP), (second, "key-three", TP)):
            body = json.dumps({"token": token}).encode()
            request = urllib.request.Request(proxy.url + "/chat/completions?stream=true", data=body, method="POST",
                                             headers={"Content-Type": "application/json", "Authorization": "Bearer " + token,
                                                      "traceparent": incoming})
            with urllib.request.urlopen(request, timeout=5) as response:
                self.assertEqual(response.read(), b'data: {"ok":true}\n\n')
                self.assertEqual(response.headers.get("Content-Type"), "text/event-stream")

        self.assertEqual([s["traceparent"] for s in Upstream.seen], [TP, TP, OTHER_TP])
        self.assertEqual([s["authorization"] for s in Upstream.seen],
                         ["Bearer key-one", "Bearer key-two", "Bearer key-three"])
        self.assertEqual([s["path"] for s in Upstream.seen], ["/v1/chat/completions?stream=true"] * 3)
        self.assertEqual([s["body"] for s in Upstream.seen],
                         ['{"token": "key-one"}', '{"token": "key-two"}', '{"token": "key-three"}'])


if __name__ == "__main__":
    unittest.main()
