"""The opt-in cluster MCP server has its own credential proxy and token file."""
import http.server
import json
import os
import sys
import tempfile
import threading
import unittest
import urllib.request

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "maku-harness"))
import mcp_proxy  # noqa: E402
import opencode_driver  # noqa: E402

TP = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"


class Upstream(http.server.BaseHTTPRequestHandler):
    seen = {}

    def do_POST(self):  # noqa: N802
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        type(self).seen[self.server.server_port] = (self.headers.get("Authorization"), self.headers.get("traceparent"))
        out = json.dumps({"jsonrpc": "2.0", "id": 1, "result": {}}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def log_message(self, *args):
        pass


def token_file(value):
    path = os.path.join(tempfile.mkdtemp(), "token")
    with open(path, "w", encoding="utf-8") as f:
        f.write(value + "\n")
    return path


class ClusterToolsTest(unittest.TestCase):
    def upstream(self):
        srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
        threading.Thread(target=srv.serve_forever, daemon=True).start()
        self.addCleanup(srv.server_close)
        self.addCleanup(srv.shutdown)
        return srv

    def test_configured_only_when_both_variables_are_set(self):
        self.assertIsNone(opencode_driver.cluster_tools({}))
        self.assertIsNone(opencode_driver.cluster_tools({"CLUSTER_MCP_URL": "http://gw.ns.svc.cluster.local:8081/mcp"}))
        self.assertIsNone(opencode_driver.cluster_tools({"CLUSTER_MCP_TOKEN_FILE": "/t"}))
        self.assertEqual(
            opencode_driver.cluster_tools({"CLUSTER_MCP_URL": "http://gw.ns.svc.cluster.local:8081/mcp", "CLUSTER_MCP_TOKEN_FILE": "/t"}),
            ("http://gw.ns.svc.cluster.local:8081/mcp", "/t"))

    def test_each_proxy_sends_its_own_token_and_the_runs_traceparent(self):
        platform, cluster = self.upstream(), self.upstream()
        proxies = {}
        for name, srv, tok in (("platform", platform, "room-tools-token"), ("cluster", cluster, "cluster-token")):
            p = mcp_proxy.MCPCredentialProxy(upstream_url=f"http://127.0.0.1:{srv.server_port}/mcp",
                                             token_file=token_file(tok), traceparent=TP)
            p.start()
            self.addCleanup(p.stop)
            proxies[name] = p
        for p in proxies.values():
            req = urllib.request.Request(p.url, data=b'{"jsonrpc":"2.0","id":1,"method":"tools/list"}', method="POST",
                                         headers={"Content-Type": "application/json"})
            with urllib.request.urlopen(req, timeout=5) as resp:
                resp.read()
        self.assertEqual(Upstream.seen[platform.server_port], ("Bearer room-tools-token", TP))
        self.assertEqual(Upstream.seen[cluster.server_port], ("Bearer cluster-token", TP))

    def test_the_driver_writes_the_cluster_entry_from_its_proxy(self):
        class Proxy:
            url = "http://127.0.0.1:41001/mcp"

        root = tempfile.mkdtemp(prefix="oc-cluster-")
        d = opencode_driver.OpenCodeDriver({"ROLE": "triager", "MODEL": "agent-default"}, root=root, cluster_proxy=Proxy())
        d.paths = opencode_driver.oc_config.workspace_paths(root)
        d._write_initial_config()
        with open(os.path.join(d.paths["config"], "opencode.jsonc"), encoding="utf-8") as f:
            cfg = json.load(f)
        self.assertEqual(cfg["mcp"]["servers"]["cluster"]["url"], "http://127.0.0.1:41001/mcp")
        self.assertNotIn("platform", cfg["mcp"]["servers"])


if __name__ == "__main__":
    unittest.main()
