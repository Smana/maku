#!/usr/bin/env python3
"""Stands in for the harness in the H1 proof (intake.sh HARNESS=codex): one Codex thread, one turn, every call accepted.

It reads the run pod's own environment and writes the same Codex home as the driver, so what the proof
sees on the gateway and at the egress is what a real run does. Test only: the image's `probe` target.
"""
import http.server
import os
import shutil
import sys
import threading

import codex_config
from codex_rpc import AppServer

ANSWERS = {
    "item/commandExecution/requestApproval": {"decision": "accept"},
    "item/fileChange/requestApproval": {"decision": "accept"},
}


class Health(http.server.BaseHTTPRequestHandler):
    def do_GET(self) -> None:  # noqa: N802
        self.send_response(200 if self.path in ("/ready", "/health") else 404)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *args) -> None:
        pass


def main(env=os.environ, home: str = codex_config.CODEX_HOME, repo: str = "/workspace/repo", port: int = 8000) -> int:
    codex_config.write_home(home, model=env["MODEL"], base_url=env["LLM_BASE_URL"], token_file=env["LLM_API_KEY_FILE"], mcp_servers={})
    os.makedirs(repo, exist_ok=True)
    with open(env["TASK_FILE"], encoding="utf-8") as f:
        task = f.read()
    health = http.server.ThreadingHTTPServer(("127.0.0.1", port), Health)
    threading.Thread(target=health.serve_forever, daemon=True).start()
    done, outcome = threading.Event(), {"status": "exited"}

    def on_message(message: dict) -> None:
        if "id" in message:
            answer = ANSWERS.get(message["method"])
            server.answer(message["id"], answer) if answer else server.refuse(message["id"], "not answered")
        elif message["method"] == "turn/completed":
            outcome.update(message["params"]["turn"])
            done.set()

    server = AppServer([shutil.which("codex-app-server") or "/usr/local/bin/codex-app-server"], on_message, done.set)
    server.start(cwd=repo, env={**env, "CODEX_HOME": home})
    server.call("initialize", {"clientInfo": {"name": "maku-probe", "version": "1"}}, timeout=60)
    server.notify("initialized")
    thread = server.call("thread/start", {"model": env["MODEL"], "modelProvider": codex_config.PROVIDER, "cwd": repo,
                                          "approvalPolicy": "untrusted", "sandbox": "danger-full-access"}, timeout=60)["thread"]["id"]
    server.call("turn/start", {"threadId": thread, "input": [{"type": "text", "text": task}]}, timeout=60)
    done.wait()
    server.stop(5)
    print("codex-probe: turn %s" % outcome["status"], flush=True)
    if outcome.get("error"):
        print("codex-probe: %s" % outcome["error"], flush=True)
    return 0 if outcome["status"] == "completed" else 1


if __name__ == "__main__":
    sys.exit(main())
