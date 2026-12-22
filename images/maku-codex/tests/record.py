"""Record one session's events as the bridge reads them: record.py OUT. The Go bridge's contract test maps the file."""
import json
import sys

import stubs
import test_codex_contract


class Record(test_codex_contract.Session):
    def runTest(self):  # noqa: N802
        self.begin([
            [stubs.command("c1", "echo hi > made")], [stubs.command("c2", "git push --force")],
            [stubs.patch("c3", stubs.add_file("a.txt"))], [stubs.function("c4", "echo", {"text": "hi"}, namespace="mcp__platform")],
        ], mcp=True)
        for accept in (True, False, True, True):
            self.until("waiting_for_confirmation")
            self.answer(accept, "not on this branch")
        self.until("finished")
        text = json.dumps(self.http("GET", "/events/search?limit=100&sort_order=TIMESTAMP"), indent=1, ensure_ascii=False)
        with open(sys.argv[1], "w", encoding="utf-8") as f:
            f.write(text.replace(self.dir, "/workspace") + "\n")


if __name__ == "__main__":
    test_codex_contract.unittest.TextTestRunner().run(Record())
