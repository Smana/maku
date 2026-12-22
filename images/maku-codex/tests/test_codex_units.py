"""codex_events and codex_roles, without the Codex binary."""
import tempfile
import unittest

import codex_events
import codex_roles


class EventsTest(unittest.TestCase):
    def test_unwrap_gives_the_script_the_model_wrote(self):
        cases = {
            "/bin/bash -lc 'git push origin HEAD'": "git push origin HEAD",
            "/bin/bash -lc \"echo \\\"it's \"'$HOME'\"\\\"\"": 'echo "it\'s $HOME"',
            "/bin/bash -lc bash": "bash",
            "/bin/bash -c 'task check'": "task check",
            "git status": "git status",
            "python3 -c 'print(1)'": "python3 -c 'print(1)'",
            "/bin/bash -lc 'unterminated": "/bin/bash -lc 'unterminated",
        }
        for command, want in cases.items():
            with self.subTest(command=command):
                self.assertEqual(codex_events.unwrap(command), want)

    def test_results(self):
        shell = {"type": "commandExecution", "id": "c1", "command": "/bin/bash -lc true"}
        cases = [
            ({**shell, "status": "completed", "aggregatedOutput": "ok"}, None, "ObservationEvent", False),
            ({**shell, "status": "failed", "aggregatedOutput": "no", "exitCode": 1}, None, "ObservationEvent", True),
            ({**shell, "status": "declined"}, "why", "UserRejectObservation", None),
            ({"type": "fileChange", "id": "c1", "changes": [], "status": "failed"}, None, "AgentErrorEvent", None),
            ({"type": "mcpToolCall", "id": "c1", "server": "s", "tool": "t", "status": "failed", "error": {"message": "x"}}, "why",
             "UserRejectObservation", None),
        ]
        for item, rejected, kind, is_error in cases:
            with self.subTest(item=item):
                got = codex_events.completed(item, rejected)
                self.assertEqual((got["kind"], got["tool_call_id"]), (kind, "c1"))
                self.assertEqual(got.get("observation", {}).get("is_error"), is_error)

    def test_items_the_room_does_not_show(self):
        for kind in ("reasoning", "plan", "contextCompaction", "somethingNew"):
            self.assertIsNone(codex_events.started({"type": kind, "id": "x"}))
            self.assertIsNone(codex_events.completed({"type": kind, "id": "x"}, None))

    def test_pages_are_inclusive_and_hide_without_moving_a_cursor(self):
        log = codex_events.EventLog()
        for kind in ("A", "UsageEvent", "B", "C"):
            log.append({"kind": kind})
        hide = ("UsageEvent",)
        first, following = log.page("", 2, hide=hide)
        self.assertEqual(([e["kind"] for e in first], following), (["A", "B"], "codex-00000003"))
        last, following = log.page(first[-1]["id"], 100, hide=hide)
        self.assertEqual(([e["kind"] for e in last], following), (["B", "C"], ""))
        self.assertEqual(log.page("unknown", 100), ([], ""))


class RolesTest(unittest.TestCase):
    def test_denials(self):
        inside, outside = {"changes": [{"path": "a.txt"}]}, {"changes": [{"path": "/etc/passwd"}]}
        moved = {"changes": [{"path": "a.txt", "to": "../a.txt"}]}
        cases = [
            ("implementer", "patch", inside, False), ("implementer", "patch", outside, True), ("implementer", "patch", moved, True),
            ("implementer", "shell", {"command": "git push"}, False), ("tester", "shell", {"command": "cd x && git  push"}, True),
            ("reviewer", "patch", inside, True), ("triager", "patch", inside, True), ("tester", "patch", inside, True),
            ("reviewer", "shell", {"command": "git diff"}, False), ("reviewer", "platform_room_read", {}, False),
            ("", "shell", {"command": "true"}, True), ("stranger", "platform_room_read", {}, True),
        ]
        repo = tempfile.mkdtemp()
        for role, tool, action, denied in cases:
            with self.subTest(role=role, tool=tool, action=action):
                self.assertEqual(codex_roles.denial(role, tool, action, repo) is not None, denied)


if __name__ == "__main__":
    unittest.main()
