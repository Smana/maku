"""Model calls carry their current span, or the run span when agent-server tracing is off."""
import asyncio
import importlib.util
import os
import sys
import unittest
from unittest import mock

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
SITE = os.path.join(HERE, "site", "sitecustomize.py")
STATIC = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"


def load_site():
    spec = importlib.util.spec_from_file_location("harness_sitecustomize", SITE)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class SpanContext:
    def __init__(self, trace_id=0, span_id=0):
        self.trace_id, self.span_id = trace_id, span_id
        self.is_valid = bool(trace_id and span_id)


class Span:
    def __init__(self, trace_id=0, span_id=0):
        self.context = SpanContext(trace_id, span_id)

    def get_span_context(self):
        return self.context


class Trace:
    current = Span()

    def get_current_span(self):
        return self.current


class LLM:
    def __init__(self):
        self.calls = []

    def _transport_call(self, **kwargs):
        self.calls.append(("sync", kwargs))
        return kwargs

    async def _atransport_call(self, **kwargs):
        self.calls.append(("async", kwargs))
        return kwargs


class ModelTraceparentTest(unittest.TestCase):
    def setUp(self):
        self.site = load_site()
        self.trace = Trace()
        for name in ("_transport_call", "_atransport_call"):
            self.addCleanup(setattr, LLM, name, getattr(LLM, name))
        self.assertTrue(self.site.patch_model_traceparent(LLM, self.trace))
        self.llm = LLM()
        patcher = mock.patch.dict(os.environ)
        patcher.start()
        self.addCleanup(patcher.stop)
        os.environ.pop("AGENT_RUN_TRACEPARENT", None)

    @staticmethod
    def header(span):
        sc = span.get_span_context()
        return "00-%032x-%016x-01" % (sc.trace_id, sc.span_id)

    def call(self, asynchronous=False):
        headers = {"Authorization": "Bearer model-key", "X-Existing": "kept"}
        kwargs = {"extra_headers": headers}
        if asynchronous:
            asyncio.run(self.llm._atransport_call(**kwargs))
        else:
            self.llm._transport_call(**kwargs)
        self.assertEqual(headers, {"Authorization": "Bearer model-key", "X-Existing": "kept"},
                         "the caller's headers are never mutated")
        return self.llm.calls[-1][1]["extra_headers"]

    def test_without_an_agent_server_span_the_run_span_is_the_parent(self):
        with mock.patch.dict(os.environ, {"AGENT_RUN_TRACEPARENT": STATIC}):
            headers = self.call()
        self.assertEqual(headers, {"Authorization": "Bearer model-key", "X-Existing": "kept", "traceparent": STATIC})

    def test_sync_and_async_calls_carry_the_span_that_made_them(self):
        sync_span, async_span = Span(1, 2), Span(3, 4)
        with mock.patch.dict(os.environ, {"AGENT_RUN_TRACEPARENT": STATIC}):
            self.trace.current = sync_span
            sync_headers = self.call()
            self.trace.current = async_span
            async_headers = self.call(asynchronous=True)
        self.assertEqual(sync_headers["traceparent"], self.header(sync_span))
        self.assertEqual(async_headers["traceparent"], self.header(async_span))
        self.assertNotEqual(sync_headers["traceparent"], STATIC)
        self.assertNotEqual(async_headers["traceparent"], STATIC)

    def test_a_call_without_context_does_not_reuse_the_previous_calls(self):
        self.trace.current = Span(1, 2)
        related = self.call()
        self.trace.current = Span()
        unrelated = self.call()
        self.assertEqual(related["traceparent"], self.header(Span(1, 2)))
        self.assertNotIn("traceparent", unrelated)


if __name__ == "__main__":
    unittest.main()
