"""D12: OpenCode assistant turns emit a dedicated UsageEvent so tool-only turns (no text parts)
are counted toward the run budget and text turns are never double-counted."""
import os
import sys
import unittest

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
HARNESS_DIR = os.path.join(HERE, "..", "maku-harness")
for d in (HERE, HARNESS_DIR):
    if os.path.isdir(d) and d not in sys.path:
        sys.path.insert(0, d)

import agent_run  # noqa: E402
import opencode_driver  # noqa: E402

PRICED = {
    "AGENT_RUN_MAX_MICRO_USD": "1000000",
    "LLM_INPUT_USD_PER_MTOK": "1.00",
    "LLM_OUTPUT_USD_PER_MTOK": "4.00",
    "LLM_CACHE_READ_USD_PER_MTOK": "0.10",
}


class OpenCodeUsageEventTest(unittest.TestCase):
    def test_tool_only_turn_emits_usage_event_and_counts_toward_budget(self):
        driver = opencode_driver.OpenCodeDriver({})
        tokens = {"input": 100_000, "output": 50_000, "reasoning": 0, "cache": {"read": 500_000, "write": 0}}
        tool_only_msg = {
            "id": "m1",
            "type": "assistant",
            "content": [
                {
                    "type": "tool",
                    "id": "c1",
                    "name": "bash",
                    "state": {"status": "completed", "input": {"command": "ls"}, "content": []},
                }
            ],
            "tokens": tokens,
            "finish": "tool-calls",
        }
        events = driver._normalize_message(tool_only_msg)
        usage_events = [e for e in events if e.get("kind") == "UsageEvent"]
        self.assertEqual(len(usage_events), 1)
        self.assertEqual(usage_events[0]["id"], "m1:usage")
        self.assertEqual(usage_events[0]["source"], "agent")
        self.assertEqual(usage_events[0]["usage"], tokens)
        self.assertFalse(any(e.get("kind") == "MessageEvent" for e in events))

        steps = agent_run.StepLog("cid", budget=agent_run.run_budget(PRICED))
        for ev in events:
            steps.describe(ev)
        # 100k uncached at $1 + 500k cached at $0.10 + 50k out at $4
        self.assertAlmostEqual(steps.budget.spent, 0.1 + 0.05 + 0.2)

    def test_text_turn_omits_usage_from_message_event_so_never_double_counted(self):
        driver = opencode_driver.OpenCodeDriver({})
        tokens = {"input": 100_000, "output": 50_000, "reasoning": 0, "cache": {"read": 500_000, "write": 0}}
        text_msg = {
            "id": "m2",
            "type": "assistant",
            "content": [{"type": "text", "text": "done"}],
            "tokens": tokens,
            "finish": "stop",
        }
        events = driver._normalize_message(text_msg)
        msg_events = [e for e in events if e.get("kind") == "MessageEvent"]
        usage_events = [e for e in events if e.get("kind") == "UsageEvent"]
        self.assertEqual(len(msg_events), 1)
        self.assertEqual(len(usage_events), 1)
        self.assertNotIn("usage", msg_events[0])

        steps = agent_run.StepLog("cid", budget=agent_run.run_budget(PRICED))
        for ev in events:
            steps.describe(ev)
        self.assertAlmostEqual(steps.budget.spent, 0.1 + 0.05 + 0.2)


if __name__ == "__main__":
    unittest.main()
