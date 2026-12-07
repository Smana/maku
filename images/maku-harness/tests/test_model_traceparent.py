"""Model calls carry their current span, or the run span when agent-server tracing is off."""
import asyncio
import http.server
import importlib.util
import json
import os
import sys
import tempfile
import threading
import unittest
from unittest import mock

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)

import agent_run  # noqa: E402

SITE = os.path.join(HERE, "site", "sitecustomize.py")
STATIC = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
USAGE = {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
OK = json.dumps({"id": "x", "object": "chat.completion", "created": 0, "model": "m", "usage": USAGE,
                 "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": "ok"}}]}).encode()


def load_site():
    spec = importlib.util.spec_from_file_location("harness_sitecustomize", SITE)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class Gateway(http.server.BaseHTTPRequestHandler):
    seen = []

    def do_POST(self):
        self.rfile.read(int(self.headers["content-length"]))
        Gateway.seen.append((self.headers.get("traceparent"), self.headers.get("authorization"), self.headers.get("x-existing")))
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(OK)))
        self.end_headers()
        self.wfile.write(OK)

    def log_message(self, *args):
        pass


class ModelTraceparentTest(unittest.TestCase):
    def setUp(self):
        from opentelemetry import trace
        from opentelemetry.sdk.trace import TracerProvider
        from openhands.sdk import LLM

        self.site = load_site()
        self.trace = trace
        for name in ("_transport_call", "_atransport_call"):
            self.addCleanup(setattr, LLM, name, getattr(LLM, name))
        self.assertTrue(self.site.patch_model_traceparent(LLM, trace))
        self.tracer = TracerProvider().get_tracer("model-traceparent-test")

        Gateway.seen = []
        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Gateway)
        server.daemon_threads = True
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        with tempfile.NamedTemporaryFile("w", delete=False) as f:
            f.write("model-key\n")
        self.addCleanup(os.unlink, f.name)
        env = {"MODEL": "agent-default", "LLM_BASE_URL": "http://127.0.0.1:%d/v1" % server.server_port,
               "LLM_API_KEY_FILE": f.name}
        spec = agent_run.build_request(env, "t", "r")["agent"]["llm"]
        self.llm = LLM.model_validate({**spec, "extra_headers": {"X-Existing": "kept"}})
        patcher = mock.patch.dict(os.environ)
        patcher.start()
        self.addCleanup(patcher.stop)
        os.environ.pop("AGENT_RUN_TRACEPARENT", None)

    def complete(self, asynchronous=False):
        from openhands.sdk import Message, TextContent

        messages = [Message(role="user", content=[TextContent(text="hi")])]
        if asynchronous:
            return asyncio.run(self.llm.agenerate(messages=messages))
        return self.llm.completion(messages=messages)

    @staticmethod
    def header(span):
        sc = span.get_span_context()
        return "00-%032x-%016x-01" % (sc.trace_id, sc.span_id)

    def test_without_an_agent_server_span_the_run_span_is_the_parent(self):
        with mock.patch.dict(os.environ, {"AGENT_RUN_TRACEPARENT": STATIC}):
            self.complete()
        self.assertEqual(Gateway.seen, [(STATIC, "Bearer model-key", "kept")])

    def test_sync_and_async_calls_carry_the_span_that_made_them(self):
        with mock.patch.dict(os.environ, {"AGENT_RUN_TRACEPARENT": STATIC}):
            with self.tracer.start_as_current_span("sync") as span:
                sync_want = self.header(span)
                self.complete()
            with self.tracer.start_as_current_span("async") as span:
                async_want = self.header(span)
                self.complete(asynchronous=True)
        self.assertNotEqual(sync_want, async_want)
        self.assertEqual(Gateway.seen, [(sync_want, "Bearer model-key", "kept"),
                                        (async_want, "Bearer model-key", "kept")])

    def test_a_call_without_context_does_not_reuse_the_previous_calls(self):
        with self.tracer.start_as_current_span("related") as span:
            want = self.header(span)
            self.complete()
        self.complete()
        self.assertEqual([tp for tp, _, _ in Gateway.seen], [want, None])


if __name__ == "__main__":
    unittest.main()
