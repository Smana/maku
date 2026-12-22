# maku-codex

Pinned, non-root Codex CLI runner image (`ghcr.io/smana/maku-codex`) for opt-in `AgentRun.spec.harness: codex`.
How to use it: [Codex harness](https://maku.build/docs/use/repositories/codex-harness/).

## What is in it

- `codex-app-server` 0.179.0 (Apache-2.0), from the `openai/codex` release, checked by sha256
- `codex_driver.py`: the parent of that process. It keeps the thread, the turn and the approvals, and
  serves the bridge the same loopback HTTP as agent-server
- the shared runner and wrappers of `images/maku-harness/`, both proxies and the Python lock of
  `images/maku-opencode/`

## Move the version

1. Change `CODEX_VERSION` and both sums in the Dockerfile.
2. `docker build --target test -f images/maku-codex/Dockerfile .` If a case fails, read the protocol of
   that version (`codex app-server generate-json-schema --out <dir>`) before you change the driver.
3. `images/maku-codex/tests/runsc-contract.sh`
4. Record the bridge's session again, and run `go test ./internal/bridge/ -run Codex`:
   `PYTHONPATH=/opt/agent:tests python tests/record.py codex-session.json` inside the test image.
