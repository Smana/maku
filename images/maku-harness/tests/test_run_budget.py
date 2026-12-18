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


def room_notes():
    """ProgressNotes whose broker call records the text it would post."""
    notes = agent_run.ProgressNotes("http://127.0.0.1:1/mcp", role="implementer", clock=lambda: 1000.0)
    posted = []
    notes.send = lambda text: posted.append(text) or True
    return notes, posted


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

    def test_the_warning_is_posted_to_the_room(self):
        notes, posted = room_notes()
        steps = agent_run.StepLog("cid", budget=agent_run.run_budget(PRICED), driver=FakeDriver(), notes=notes)
        with mock.patch("sys.stdout", new=io.StringIO()):
            steps.describe(stats(840_000, 0))  # $0.84
            steps.budget_count()
            steps.describe(stats(10_000, 0))
            steps.budget_count()
        self.assertEqual(posted, ["Harness (implementer): the agent was told to wrap up at 84% of the run's budget."],
                         "one room note, with the share the warning went at")

    def test_the_warning_goes_at_the_first_response_past_80_percent(self):
        # Several responses read in one poll: the warning goes at the response that crossed 80 %,
        # not at the poll's sum, which may already be past the cap.
        steps, d = self.steps()
        with mock.patch("sys.stdout", new=io.StringIO()):
            steps.describe(stats(500_000, 0))  # $0.50
            steps.describe(stats(350_000, 0))  # $0.85
            steps.describe(stats(200_000, 0))  # $1.05
            with self.assertRaises(agent_run.BudgetSpent):
                steps.budget_count()
        self.assertEqual(len(d.sent), 1)
        self.assertIn("used 85% of this run's budget", d.sent[0][1])

    def test_no_wrap_up_once_the_cap_is_spent(self):
        # A first reading past 80 % that is already at the cap: the harness stops now, so a message
        # asking the agent to wrap up could not be acted on. None is sent, to the agent or the room.
        notes, posted = room_notes()
        d = FakeDriver()
        steps = agent_run.StepLog("cid", budget=agent_run.run_budget(PRICED), driver=d, notes=notes)
        out = io.StringIO()
        with mock.patch("sys.stdout", new=out):
            steps.describe(stats(1_100_000, 0))  # $1.10
            with self.assertRaises(agent_run.BudgetSpent):
                steps.budget_count()
        self.assertEqual(d.sent, [])
        self.assertEqual(posted, [])
        self.assertIn("no wrap-up: the first reading past 80% was 110%", out.getvalue())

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
