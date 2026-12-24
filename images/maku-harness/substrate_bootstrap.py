# SPDX-License-Identifier: Apache-2.0
"""Substrate loopback :8084 control server for idle golden snapshots.

When a harness container boots with SUBSTRATE_MODE=1, PID 1 starts this server on
127.0.0.1:8084 and waits idle. Substrate captures the golden MEMORY snapshot once
GET /maku/readyz returns 200. On run assignment, maku-run-controller posts the
per-run BootstrapRequest to POST /maku/start (one-shot, idempotent on the same
runID, 409 on a different runID), which writes task/rules files, merges Substrate's
MITM CA trust bundle, injects placeholder credentials (real credentials are injected
outside the sandbox by atenet-egress), and starts agent_run.py.
"""
import fcntl
import http.server
import json
import os
import signal
import subprocess
import sys
import threading
import time

# Bind 0.0.0.0 inside Substrate Actors: Substrate's wakeupProbe and atenet-router
# dial the Actor's veth interface (169.254.17.2), not 127.0.0.1. The Actor's
# network namespace is isolated to atenet-router mTLS and atenet-egress only.
CONTROL_HOST = "0.0.0.0"
CONTROL_PORT = 8084
SENTINEL_HOST = "install-check.maku.invalid"
TRUST_BUNDLE_PATH = "/run/ate/egress-trust-bundle/trust-bundle.pem"
SYSTEM_CA_BUNDLE_PATHS = (
    "/etc/ssl/certs/ca-certificates.crt",
    "/etc/ssl/cert.pem",
)
MAX_START_BODY_BYTES = 512 * 1024
PLACEHOLDER_CRED = "maku-egress-injected"
DEFAULT_BOOTSTRAP_DIR = "/tmp/maku-bootstrap"
STOP_WAIT_S = 15.0
REQUEST_TIMEOUT_S = 10.0

PHASE_IDLE = "idle"
PHASE_BOOTING = "booting"
PHASE_INSTALLING = "installing"
PHASE_INSTALL_DONE = "install_done"
PHASE_RUNNING = "running"
PHASE_FINISHED = "finished"
PHASE_FAILED = "failed"

_FORBIDDEN_ENV_KEYS = (
    "BRIDGE_URL",
    "GITHUB_TOKEN_FILE",
    "GIT_TOKEN_FILE",
    "GIT_TOKEN_REVOCABLE",
    "LLM_API_KEY_FILE",
    "LIGHT_API_KEY_FILE",
    "JUDGE_API_KEY_FILE",
    "MCP_TOKEN_FILE",
    "CLUSTER_MCP_TOKEN_FILE",
)

_CA_ENV_KEYS = (
    "SSL_CERT_FILE",
    "REQUESTS_CA_BUNDLE",
    "GIT_SSL_CAINFO",
    "CURL_CA_BUNDLE",
    "NODE_EXTRA_CA_CERTS",
)


def _atomic_write(path: str, content: str, mode: int = 0o600) -> None:
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)
    tmp = f"{path}.tmp.{os.getpid()}.{threading.get_ident()}"
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, mode)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            f.write(content)
        os.replace(tmp, path)
    except Exception:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise


def read_status_file(path: str | None) -> dict:
    """Read the shared JSON status file, returning {} if missing or unreadable."""
    if not path:
        return {}
    try:
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
        return data if isinstance(data, dict) else {}
    except (OSError, ValueError):
        return {}


def update_status_file(path: str | None, **fields) -> dict:
    """Atomically merge fields into the shared JSON status file under an exclusive flock."""
    if not path:
        return dict(fields)
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)
    lock_path = path + ".lock"
    lock_fd = os.open(lock_path, os.O_CREAT | os.O_RDWR, 0o600)
    try:
        fcntl.flock(lock_fd, fcntl.LOCK_EX)
        current = read_status_file(path)
        current.update(fields)
        _atomic_write(path, json.dumps(current, sort_keys=True) + "\n", mode=0o600)
        return current
    finally:
        try:
            fcntl.flock(lock_fd, fcntl.LOCK_UN)
        finally:
            os.close(lock_fd)


def merge_trust_bundle(
    bundle_path: str = TRUST_BUNDLE_PATH,
    extra_ca_path: str | None = None,
    out_path: str = os.path.join(DEFAULT_BOOTSTRAP_DIR, "ca-bundle.pem"),
) -> str | None:
    """Concatenate Substrate's trust-bundle.pem and any extra/system CA bundle into out_path."""
    parts: list[str] = []
    seen: set[str] = set()
    candidates: list[str] = []
    if bundle_path:
        candidates.append(bundle_path)
    if extra_ca_path:
        candidates.append(extra_ca_path)
    else:
        for sys_ca in SYSTEM_CA_BUNDLE_PATHS:
            if os.path.isfile(sys_ca):
                candidates.append(sys_ca)
                break
    for p in candidates:
        real = os.path.realpath(p)
        if real in seen or not os.path.isfile(p):
            continue
        seen.add(real)
        try:
            with open(p, encoding="utf-8") as f:
                text = f.read().strip()
        except OSError:
            continue
        if text:
            parts.append(text)
    if not parts:
        return None
    _atomic_write(out_path, "\n".join(parts) + "\n", mode=0o644)
    return out_path


def _set_if(env: dict[str, str], key: str, value) -> None:
    if value is None:
        return
    if isinstance(value, str):
        if value != "":
            env[key] = value
    else:
        env[key] = str(value)


def build_runner_env(
    req: dict,
    bootstrap_dir: str,
    ca_bundle: str | None,
    base_env: dict[str, str] | None = None,
) -> dict[str, str]:
    """Build agent_run.py's environment from a validated BootstrapRequest."""
    os.makedirs(bootstrap_dir, exist_ok=True)
    task_file = os.path.join(bootstrap_dir, "task.md")
    rules_file = os.path.join(bootstrap_dir, "rules.md")
    status_file = os.path.join(bootstrap_dir, "state.json")
    begin_file = os.path.join(bootstrap_dir, "begin")

    _atomic_write(task_file, str(req.get("task") or ""), mode=0o600)
    _atomic_write(rules_file, str(req.get("rules") or ""), mode=0o600)

    env = dict(os.environ if base_env is None else base_env)
    for forbidden in _FORBIDDEN_ENV_KEYS:
        env.pop(forbidden, None)

    env["SUBSTRATE_MODE"] = "1"
    env["MAKU_STATUS_FILE"] = status_file
    env["MAKU_BEGIN_FILE"] = begin_file
    env["TASK_FILE"] = task_file
    env["RULES_FILE"] = rules_file

    # Placeholders only: real credentials are injected outside the sandbox by atenet-egress.
    env["GH_TOKEN"] = PLACEHOLDER_CRED
    env["LLM_API_KEY"] = PLACEHOLDER_CRED
    env["MCP_TOKEN"] = PLACEHOLDER_CRED

    if ca_bundle:
        for key in _CA_ENV_KEYS:
            env[key] = ca_bundle

    _set_if(env, "RUN_ID", req.get("runID"))
    _set_if(env, "ROLE", req.get("role"))
    _set_if(env, "PERSONA", req.get("persona"))
    _set_if(env, "REPOSITORY", req.get("repository"))
    _set_if(env, "BASE_REF", req.get("baseRef"))
    _set_if(env, "BRANCH", req.get("branch"))
    _set_if(env, "MODEL", req.get("model"))
    _set_if(env, "LIGHT_MODEL", req.get("lightModel"))
    _set_if(env, "JUDGE_MODEL", req.get("judgeModel"))
    _set_if(env, "LLM_REASONING_EFFORT", req.get("effort"))
    _set_if(env, "DATA_CLASS", req.get("dataClass"))
    _set_if(env, "CONVERSATION_ID", req.get("conversationID"))
    _set_if(env, "ROOM_ID", req.get("roomID"))
    _set_if(env, "TASK_ID", req.get("taskID"))
    _set_if(env, "TASK_URL", req.get("taskURL"))
    _set_if(env, "AGENT_HARNESS", req.get("harness"))
    _set_if(env, "LLM_BASE_URL", req.get("gatewayURL"))
    _set_if(env, "LIGHT_BASE_URL", req.get("lightGatewayURL"))
    _set_if(env, "JUDGE_BASE_URL", req.get("judgeGatewayURL"))
    _set_if(env, "MCP_URL", req.get("roomToolsURL"))
    _set_if(env, "CLUSTER_MCP_URL", req.get("clusterToolsURL"))
    _set_if(env, "OTEL_EXPORTER_OTLP_ENDPOINT", req.get("otlpEndpoint"))
    _set_if(env, "TRACEPARENT", req.get("traceparent"))
    _set_if(env, "BROWSER_MCP_URL", req.get("browserGateURL"))
    _set_if(env, "ROUTINE", req.get("routine"))
    _set_if(env, "ROUTINE_PROMPT_SHA", req.get("routinePromptSHA"))

    services = req.get("services")
    if isinstance(services, list) and services:
        env["AGENT_SERVICES"] = ",".join(str(s) for s in services)

    loop = req.get("loop")
    if isinstance(loop, dict):
        if loop.get("checks"):
            env["AGENT_CHECKS"] = "1"
        if loop.get("search"):
            env["AGENT_SEARCH"] = "1"
        loop_cfg = {}
        for k in ("stallSteps", "continuations", "judgeModel"):
            if k in loop and loop[k] is not None and loop[k] != "":
                loop_cfg[k] = loop[k]
        if loop_cfg:
            env["AGENT_LOOP"] = json.dumps(loop_cfg, separators=(",", ":"))

    safe_outputs = req.get("safeOutputs")
    if isinstance(safe_outputs, list) and safe_outputs:
        env["SAFE_OUTPUTS"] = ",".join(str(s) for s in safe_outputs)

    label_allowlist = req.get("labelAllowlist")
    if isinstance(label_allowlist, list) and label_allowlist:
        env["LABEL_ALLOWLIST"] = ",".join(str(s) for s in label_allowlist)

    if req.get("forgeRead"):
        env["FORGE_READ"] = "1"

    lessons = req.get("lessons")
    if isinstance(lessons, list) and lessons:
        env["LESSONS"] = ",".join(str(s) for s in lessons)

    if req.get("skillsCheckout"):
        env["SKILLS_CHECKOUT"] = "1"
    if req.get("prDraft"):
        env["AGENT_PR_DRAFT"] = "1"

    max_tokens = req.get("maxTokens")
    if isinstance(max_tokens, int) and max_tokens > 0:
        env["AGENT_RUN_MAX_TOKENS"] = str(max_tokens)
    max_micro_usd = req.get("maxMicroUSD")
    if isinstance(max_micro_usd, int) and max_micro_usd > 0:
        env["AGENT_RUN_MAX_MICRO_USD"] = str(max_micro_usd)
    max_minutes = req.get("maxMinutes")
    if isinstance(max_minutes, int) and max_minutes > 0:
        env["AGENT_RUN_SECONDS"] = str(max_minutes * 60)

    if req.get("resumed"):
        env["AGENT_RESUMED"] = "1"
    if req.get("waitInstallClose"):
        env["WAIT_INSTALL_CLOSE"] = "1"

    return env


def _validate_start_request(data) -> str | None:
    if not isinstance(data, dict):
        return "request body must be a JSON object"
    for field in ("runID", "role", "repository"):
        val = data.get(field)
        if not isinstance(val, str) or not val.strip():
            return f"missing required field: {field}"
    return None


def _default_launcher(env: dict[str, str]) -> subprocess.Popen:
    script = os.path.join(os.path.dirname(os.path.realpath(__file__)), "agent_run.py")
    return subprocess.Popen(
        [sys.executable, script],
        env=env,
        start_new_session=True,
    )


class _ControlHTTPServer(http.server.ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True


class ControlServer:
    """Loopback HTTP control server for Substrate-managed harness Actors."""

    def __init__(
        self,
        *,
        host: str = CONTROL_HOST,
        port: int = CONTROL_PORT,
        bootstrap_dir: str = DEFAULT_BOOTSTRAP_DIR,
        trust_bundle_path: str = TRUST_BUNDLE_PATH,
        extra_ca_path: str | None = None,
        launcher=None,
        base_env: dict[str, str] | None = None,
    ):
        self.host = host
        self.port = port
        self.bootstrap_dir = bootstrap_dir
        self.trust_bundle_path = trust_bundle_path
        self.extra_ca_path = extra_ca_path
        self.launcher = launcher or _default_launcher
        self.base_env = base_env

        self._lock = threading.Lock()
        self.started_run_id: str = ""
        self.phase: str = PHASE_IDLE
        self.exit_code: int = 0
        self.end_reason: str = ""
        self.begin_event = threading.Event()
        self.proc: subprocess.Popen | None = None

        self._httpd: _ControlHTTPServer | None = None
        self._thread: threading.Thread | None = None
        self._watcher: threading.Thread | None = None

    @property
    def status_file(self) -> str:
        return os.path.join(self.bootstrap_dir, "state.json")

    @property
    def begin_file(self) -> str:
        return os.path.join(self.bootstrap_dir, "begin")

    @property
    def base_url(self) -> str:
        if self._httpd is None:
            raise RuntimeError("ControlServer has not started")
        host, port = self._httpd.server_address
        return f"http://{host}:{port}"

    def _watch_child(self, proc: subprocess.Popen) -> None:
        rc = proc.wait()
        with self._lock:
            file_state = read_status_file(self.status_file)
            self.exit_code = rc
            if isinstance(file_state.get("endReason"), str) and file_state["endReason"]:
                self.end_reason = file_state["endReason"]
            terminal_phase = PHASE_FINISHED if rc == 0 else PHASE_FAILED
            self.phase = terminal_phase
            if file_state.get("phase") not in (PHASE_FINISHED, PHASE_FAILED):
                update_status_file(
                    self.status_file,
                    phase=terminal_phase,
                    exitCode=rc,
                    endReason=self.end_reason,
                )

    def handle_start(self, req: dict) -> tuple[int, dict]:
        err = _validate_start_request(req)
        if err:
            return 400, {"error": err}

        run_id = req["runID"].strip()
        with self._lock:
            if self.started_run_id:
                if self.started_run_id == run_id:
                    return 200, {"phase": self._current_phase_locked()}
                if self._current_phase_locked() not in (PHASE_FINISHED, PHASE_FAILED):
                    return 409, {"error": "already_started"}
                # Actor was forked from a completed run's MEMORY-fidelity sourceTag:
                # reset in-memory and state-file status so the new run starts cleanly
                # over the preserved /workspace volume.
                self.begin_event.clear()
                try:
                    os.remove(self.begin_file)
                except FileNotFoundError:
                    pass

            ca_bundle = merge_trust_bundle(
                bundle_path=self.trust_bundle_path,
                extra_ca_path=self.extra_ca_path,
                out_path=os.path.join(self.bootstrap_dir, "ca-bundle.pem"),
            )
            env = build_runner_env(req, self.bootstrap_dir, ca_bundle, base_env=self.base_env)

            self.started_run_id = run_id
            self.phase = PHASE_BOOTING
            self.exit_code = 0
            self.end_reason = ""
            update_status_file(self.status_file, runID=run_id, phase=PHASE_BOOTING)

            proc = self.launcher(env)
            self.proc = proc
            if proc is not None:
                self._watcher = threading.Thread(target=self._watch_child, args=(proc,), daemon=True)
                self._watcher.start()
            return 200, {"phase": PHASE_BOOTING}

    def _current_phase_locked(self) -> str:
        file_state = read_status_file(self.status_file)
        file_phase = file_state.get("phase")
        if self.phase in (PHASE_FINISHED, PHASE_FAILED):
            return self.phase
        if isinstance(file_phase, str) and file_phase:
            return file_phase
        return self.phase

    def status_snapshot(self) -> dict:
        with self._lock:
            file_state = read_status_file(self.status_file)
            phase = self._current_phase_locked()
            exit_code = self.exit_code
            if isinstance(file_state.get("exitCode"), int) and self.phase not in (PHASE_FINISHED, PHASE_FAILED):
                exit_code = file_state["exitCode"]
            end_reason = self.end_reason or str(file_state.get("endReason") or "")
            return {
                "runID": self.started_run_id or str(file_state.get("runID") or ""),
                "phase": phase,
                "exitCode": exit_code,
                "endReason": end_reason,
                "opencodeSessionID": str(file_state.get("opencodeSessionID") or ""),
                "opencodePassword": str(file_state.get("opencodePassword") or ""),
                "opencodeTerminal": bool(file_state.get("opencodeTerminal") or False),
            }

    def handle_begin_agent(self) -> tuple[int, dict]:
        with self._lock:
            _atomic_write(self.begin_file, "begin\n", mode=0o600)
            self.begin_event.set()
            cur = self._current_phase_locked()
            if cur in (PHASE_INSTALLING, PHASE_INSTALL_DONE, PHASE_BOOTING):
                self.phase = PHASE_RUNNING
                update_status_file(self.status_file, phase=PHASE_RUNNING)
        return 200, {"ok": True}

    def signal_child(self, sig: int = signal.SIGTERM) -> bool:
        with self._lock:
            proc = self.proc
        if proc is None or proc.poll() is not None:
            return False
        try:
            os.killpg(os.getpgid(proc.pid), sig)
            return True
        except ProcessLookupError:
            return False
        except OSError:
            try:
                proc.send_signal(sig)
                return True
            except OSError:
                return False

    def handle_stop(self) -> tuple[int, dict]:
        self.signal_child(signal.SIGTERM)
        return 200, {"ok": True}

    def signal_child_and_wait(self, timeout: float = STOP_WAIT_S) -> None:
        with self._lock:
            proc = self.proc
        if proc is None or proc.poll() is not None:
            return
        self.signal_child(signal.SIGTERM)
        try:
            proc.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            self.signal_child(signal.SIGKILL)
            try:
                proc.wait(timeout=2)
            except subprocess.TimeoutExpired:
                pass

    def start(self) -> str:
        ctrl = self

        class Handler(http.server.BaseHTTPRequestHandler):
            timeout = REQUEST_TIMEOUT_S

            def _send_json(self, code: int, payload: dict) -> None:
                raw = json.dumps(payload, separators=(",", ":")).encode("utf-8")
                self.send_response(code)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(raw)))
                self.end_headers()
                self.wfile.write(raw)

            def do_GET(self) -> None:  # noqa: N802
                if self.path == "/maku/readyz":
                    self._send_json(200, {"ok": True})
                elif self.path == "/maku/status":
                    self._send_json(200, ctrl.status_snapshot())
                else:
                    self._send_json(404, {"error": "not_found"})

            def _discard(self, length: int) -> None:
                """Read a refused body, up to a bound: closing on unread bytes resets the connection,
                and the sender then sees a broken pipe instead of the answer."""
                left = min(length, 4 * MAX_START_BODY_BYTES)
                deadline = time.monotonic() + REQUEST_TIMEOUT_S
                try:
                    while left > 0 and time.monotonic() < deadline:
                        got = self.rfile.read1(min(left, 65536))
                        if not got:
                            return
                        left -= len(got)
                except OSError:
                    return

            def do_POST(self) -> None:  # noqa: N802
                if self.path == "/maku/start":
                    try:
                        length = int(self.headers.get("Content-Length") or 0)
                    except ValueError:
                        self._send_json(400, {"error": "invalid content-length"})
                        return
                    if length < 0 or length > MAX_START_BODY_BYTES:
                        self._discard(length)
                        self._send_json(413, {"error": "body_too_large"})
                        return
                    raw = self.rfile.read(length) if length > 0 else b""
                    if len(raw) > MAX_START_BODY_BYTES:
                        self._send_json(413, {"error": "body_too_large"})
                        return
                    try:
                        data = json.loads(raw.decode("utf-8"))
                    except (UnicodeDecodeError, ValueError):
                        self._send_json(400, {"error": "invalid_json"})
                        return
                    code, payload = ctrl.handle_start(data)
                    self._send_json(code, payload)
                elif self.path == "/maku/begin-agent":
                    code, payload = ctrl.handle_begin_agent()
                    self._send_json(code, payload)
                elif self.path == "/maku/stop":
                    code, payload = ctrl.handle_stop()
                    self._send_json(code, payload)
                else:
                    self._send_json(404, {"error": "not_found"})

            def log_message(self, *args) -> None:
                pass

        self._httpd = _ControlHTTPServer((self.host, self.port), Handler)
        self._thread = threading.Thread(target=self._httpd.serve_forever, daemon=True)
        self._thread.start()
        return self.base_url

    def stop(self) -> None:
        if self._httpd is not None:
            self._httpd.shutdown()
            self._httpd.server_close()
            self._httpd = None
        if self._thread is not None:
            self._thread.join(timeout=2)
            self._thread = None


def main() -> int:
    port = int(os.environ.get("MAKU_CONTROL_PORT") or CONTROL_PORT)
    bootstrap_dir = os.environ.get("MAKU_BOOTSTRAP_DIR") or DEFAULT_BOOTSTRAP_DIR
    trust_bundle = os.environ.get("SUBSTRATE_TRUST_BUNDLE") or TRUST_BUNDLE_PATH
    extra_ca = os.environ.get("SSL_CERT_FILE") or None

    srv = ControlServer(
        host=CONTROL_HOST,
        port=port,
        bootstrap_dir=bootstrap_dir,
        trust_bundle_path=trust_bundle,
        extra_ca_path=extra_ca,
    )
    stop_event = threading.Event()

    def _on_sig(signum, frame):
        stop_event.set()

    signal.signal(signal.SIGTERM, _on_sig)
    signal.signal(signal.SIGINT, _on_sig)

    srv.start()
    print(f"substrate-bootstrap: listening on {CONTROL_HOST}:{port}", flush=True)
    try:
        while not stop_event.is_set():
            time.sleep(0.25)
    finally:
        srv.signal_child_and_wait(STOP_WAIT_S)
        srv.stop()
    return 0


if __name__ == "__main__":
    sys.exit(main())
