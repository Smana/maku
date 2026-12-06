# maku-skillspector

[NVIDIA SkillSpector](https://github.com/NVIDIA/skillspector) (Apache-2.0), the static scanner the
factory's skill scan runs over a pull request's `.agents/skills/` files. Upstream publishes no image,
so this one builds it from a pinned commit.

| Pin | Value |
|---|---|
| SkillSpector | `9af01233e8f77a83c230829787e243e56d5c24e7` (tag `v2.13.9`), verified after the fetch |
| Base | `python:3.12-slim-bookworm`, by its multi-arch index digest (upstream's own) |
| Dependencies | `requirements.txt`, hashed, exported from SkillSpector's `uv.lock` at the pin |
| Build backend | `build-requirements.txt`, hashed (`hatchling`) |
| User | `65532`, no pip, no setuid binary |

The factory's Job runs it with no network, no ServiceAccount token, a read-only root and `/tmp` and
`/out` as the only writable paths (`internal/factory/skillscan/job.go`). Its command copies the
projected skill volume to `/tmp/in` (the volume is a symlink farm SkillSpector refuses), scans it
statically (`--no-llm`) and prints the JSON report. Before it, the Job's `egress-probe` init
container runs this image's `python3 -I` with the probe embedded in the factory
(`internal/factory/skillscan/egressprobe.py`): it exits 0 after two consecutive rounds in which the
API server, the pod's nameserver (TCP 53) and `1.1.1.1:443` were all refused, unreachable or timed
out, and fails the Job if that has not happened within 30 s. The image needs no change for it, only
`python3` on `PATH`.

## Build and smoke test

```bash
docker build -t maku-skillspector:dev -f images/maku-skillspector/Dockerfile .
images/maku-skillspector/tests/smoke.sh maku-skillspector:dev
```

The smoke test runs the Job's command verbatim, offline, over a projected-volume layout, and pins
the exit codes the runner maps: 0 with a report (clean or with findings), 2 when SkillSpector fails,
3 when the input cannot be copied. It also runs the egress probe with no network (exit 0) and beside
a reachable loopback listener (exit 1).

## Moving the pin

1. Set `SKILLSPECTOR_SHA` in the `Dockerfile` to the new commit.
2. Regenerate the lock export from a checkout of that commit:
   `uv export --frozen --no-dev --no-emit-project --hashes --python 3.12` (uv 0.4 or later), and
   keep the comment header of `requirements.txt`.
3. If `pyproject.toml`'s `[build-system]` changed, regenerate `build-requirements.txt` with
   `uv pip compile --generate-hashes --python-version 3.12 --python-platform linux`.
4. Build, run the smoke test, then compare a real report with
   `internal/factory/skillscan/testdata`: the decoder reads the recursive report's shape.
