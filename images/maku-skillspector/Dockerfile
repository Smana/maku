# syntax=docker/dockerfile:1
# maku-skillspector (plan 4, D46): NVIDIA SkillSpector, the static scanner the factory's skill-scan
# Job runs over a pull request's skill files, with no network, no token and a read-only root.
# Upstream publishes no image, so this one builds SkillSpector from a pinned commit, every
# dependency pinned by hash. Built with repository-root context:
#   docker build -f images/maku-skillspector/Dockerfile .
# Smoke test: images/maku-skillspector/tests/smoke.sh <image>

ARG PYTHON=python:3.12-slim-bookworm@sha256:8a7e7cc04fd3e2bd787f7f24e22d5d119aa590d429b50c95dfe12b3abe52f48b

FROM ${PYTHON} AS build
# v2.13.9. The checkout is verified against the full sha: a moved tag or a rewritten branch fails
# the build rather than changing the scanner.
ARG SKILLSPECTOR_REPO=https://github.com/NVIDIA/skillspector.git
ARG SKILLSPECTOR_SHA=9af01233e8f77a83c230829787e243e56d5c24e7
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PIP_NO_CACHE_DIR=1 PYTHONDONTWRITEBYTECODE=1
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends git ca-certificates; \
    rm -rf /var/lib/apt/lists/*; \
    git init -q /src; \
    git -C /src fetch -q --depth 1 "$SKILLSPECTOR_REPO" "$SKILLSPECTOR_SHA"; \
    git -C /src checkout -q FETCH_HEAD; \
    test "$(git -C /src rev-parse HEAD)" = "$SKILLSPECTOR_SHA"
COPY images/maku-skillspector/requirements.txt images/maku-skillspector/build-requirements.txt /req/
# The runtime venv takes the locked dependencies, hashes required; the build backend lives in its
# own venv, so SkillSpector's wheel is built with no unhashed download and installed without deps.
RUN set -eux; \
    python -m venv /opt/skillspector; \
    /opt/skillspector/bin/pip install --require-hashes --no-deps -r /req/requirements.txt; \
    python -m venv /opt/build; \
    /opt/build/bin/pip install --require-hashes --no-deps -r /req/build-requirements.txt; \
    /opt/build/bin/pip wheel --no-deps --no-build-isolation -w /wheels /src; \
    /opt/skillspector/bin/pip install --no-deps /wheels/skillspector-*.whl; \
    /opt/skillspector/bin/pip uninstall -y pip; \
    /opt/skillspector/bin/skillspector --help >/dev/null

FROM ${PYTHON}
COPY --from=build /opt/skillspector /opt/skillspector
COPY --from=build /src/LICENSE /src/THIRD_PARTY_NOTICES.md /usr/share/doc/skillspector/
# No pip at runtime and no setuid binary; nothing is written but the Job's /tmp and /out emptyDirs.
RUN set -eux; \
    rm -rf /usr/local/lib/python3.12/site-packages/pip /usr/local/bin/pip*; \
    find / -xdev -type f -perm /6000 -exec chmod ug-s {} +
ENV PATH=/opt/skillspector/bin:$PATH PYTHONDONTWRITEBYTECODE=1 HOME=/tmp
USER 65532:65532
ENTRYPOINT ["skillspector"]
