"""D12, D14: the run's binding cap in the pod, one wrap-up warning at 80 %, and the harness's own
stop at the cap, which saves the branch while the pod is alive."""
import io
import os
import sys
import unittest
from unittest import mock

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
import agent_run  # noqa: E402

PRICED = {"AGENT_RUN_MAX_MICRO_USD": "1000000", "AGENT_RUN_MAX_TOKENS": "1500000",
          "LLM_INPUT_USD_PER_MTOK": "1.00", "LLM_OUTPUT_USD_PER_MTOK": "4.00", "LLM_CACHE_READ_USD_PER_MTOK": "0.10"}


def stats(prompt, completion, cache_read=0):
    return {"kind": "ConversationStateUpdateEvent", "key": "stats", "value": {"usage_to_metrics": {"agent": {
        "token_usages": [{"prompt_tokens": prompt, "completion_tokens": completion, "cache_read_tokens": cache_read}]}}}}


class FakeDriver:
    def __init__(self):
        self.sent = []

    def send(self, cid, text, run=True):
        self.sent.append((cid, text, run))


class RunBudgetTest(unittest.TestCase):
    def test_dollars_bind_when_priced(self):
        b = agent_run.run_budget(PRICED)
        self.assertEqual(b.kind, "usd")
        b.add(prompt=600_000, completion=50_000, cache_read=500_000)
        # 100k uncached at $1 + 500k cached at $0.10 + 50k out at $4
        self.assertAlmostEqual(b.spent, 0.1 + 0.05 + 0.2)
        self.assertAlmostEqual(b.share(), 0.35)

    def test_tokens_bind_unpriced(self):
        b = agent_run.run_budget({"AGENT_RUN_MAX_TOKENS": "1000"})
        self.assertEqual(b.kind, "tokens")
        b.add(prompt=700, completion=100, cache_read=600)
        self.assertAlmostEqual(b.share(), 0.8)

    def test_no_cap_no_budget(self):
        self.assertIsNone(agent_run.run_budget({}))
        self.assertIsNone(agent_run.run_budget({"AGENT_RUN_MAX_MICRO_USD": "x"}))

    def test_usd_cap_without_prices_never_falls_back_to_tokens(self):
        self.assertIsNone(agent_run.run_budget({"AGENT_RUN_MAX_MICRO_USD": "2550000", "AGENT_RUN_MAX_TOKENS": "1500000"}))

    def test_a_missing_cache_rate_is_the_input_rate(self):
        env = dict(PRICED)
        del env["LLM_CACHE_READ_USD_PER_MTOK"]
        b = agent_run.run_budget(env)
        b.add(prompt=500_000, completion=0, cache_read=500_000)
        self.assertAlmostEqual(b.spent, 0.5)


class WrapUpTest(unittest.TestCase):
    def steps(self):
        d = FakeDriver()
        return agent_run.StepLog("cid", budget=agent_run.run_budget(PRICED), driver=d), d

    def test_one_warning_at_80_percent_then_a_stop_at_the_cap(self):
        steps, d = self.steps()
        with mock.patch("sys.stdout", new=io.StringIO()):
            steps.describe(stats(700_000, 0))  # $0.70
            steps.budget_count()
            self.assertEqual(d.sent, [])
            steps.describe(stats(100_000, 0))  # $0.80
            steps.budget_count()
            steps.describe(stats(10_000, 0))
            steps.budget_count()
        self.assertEqual(len(d.sent), 1, "one warning only")
        cid, text, run = d.sent[0]
        self.assertEqual((cid, run), ("cid", False))
        self.assertIn("commit, push and open the pull request", text)
        steps.describe(stats(200_000, 0))
        with self.assertRaises(agent_run.BudgetSpent):
            steps.budget_count()

    def test_opencode_usage_counts(self):
        steps, _ = self.steps()
        usage = {"input": 100_000, "output": 50_000, "reasoning": 0, "cache": {"read": 500_000, "write": 0}}
        steps.describe({"kind": "MessageEvent", "usage": usage})
        self.assertAlmostEqual(steps.budget.spent, 0.1 + 0.05 + 0.2)
        steps.describe({"kind": "UsageEvent", "usage": usage})
        self.assertAlmostEqual(steps.budget.spent, 2 * (0.1 + 0.05 + 0.2))


class StopAndSaveTest(unittest.TestCase):
    def test_an_implementer_saves_its_branch_before_it_stops(self):
        with mock.patch("agent_run.interrupt") as intr, mock.patch("agent_run.settle") as settle, \
                mock.patch("agent_run.checkpoint", return_value="pushed a checkpoint commit") as cp:
            code, end, note = agent_run.stop_and_save({"ROLE": "implementer"}, "cid", "budget-run", "the run reached its budget")
        self.assertEqual((code, end), (1, "budget-run"))
        intr.assert_called_once()
        settle.assert_called_once()
        cp.assert_called_once()

    def test_a_reviewer_never_checkpoints(self):
        with mock.patch("agent_run.interrupt"), mock.patch("agent_run.settle"), mock.patch("agent_run.checkpoint") as cp:
            agent_run.stop_and_save({"ROLE": "reviewer"}, "cid", "budget-run", "x")
        cp.assert_not_called()

    def test_scoper_poll_stops_at_the_budget(self):
        steps = agent_run.StepLog("cid")
        with mock.patch("agent_run.poll", side_effect=agent_run.BudgetSpent(1.0)), \
                mock.patch("agent_run.stop_and_save", return_value=(1, "budget-run", "n")) as stop:
            self.assertEqual(agent_run.scoper_poll("cid", steps, {"ROLE": "implementer"}), (1, "budget-run", "n"))
        stop.assert_called_once()


if __name__ == "__main__":
    unittest.main()
