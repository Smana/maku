# syntax=docker/dockerfile:1
# Maku Codex runner image (Codex harness design H3). Built from the repository root:
#   docker build -f images/maku-codex/Dockerfile .
# The base is images/maku-opencode's Alpine release, so its Python lock serves both.
FROM docker.io/library/alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS base

# Downloads happen in a stage of their own: nothing of them stays in the image but what is copied out.
FROM base AS fetch
# openai/codex release (Apache-2.0): the app-server alone, a static musl binary. Move the version and
# both sums together, then run the `test` target: tests/test_codex_contract.py is what holds an upgrade.
ARG CODEX_VERSION=0.179.0
ARG CODEX_SHA256_AMD64=c1a06842aa3831c2f30ad5bb7412e343aebad5681c77a3396fdee2ee01d9245d
ARG CODEX_SHA256_ARM64=14985dc943510244af525d94217615dbf343669d87d2f234155c1b692a6adf57
# cli/cli release: move GH_VERSION and both sums together with images/maku-harness/Dockerfile.
ARG GH_VERSION=2.101.0
ARG GH_SHA256_AMD64=9bca2d1c16825f109907a23307628a2f0698fbf99662b73a5cf0b020293072b8
ARG GH_SHA256_ARM64=b57e8063f18862647c9d22727c32e9da1b963f8bf9db648fe123a6975695640f
# jdx/mise musl release: move MISE_VERSION and both sums together with images/maku-harness/Dockerfile.
ARG MISE_VERSION=2026.10.3
ARG MISE_SHA256_AMD64=23c45c76567f8f1e4cfc40efff3f19e3352d3745e6c25e74891102765d1cdc3c
ARG MISE_SHA256_ARM64=0af3379b7a8060b047416576a746078daee3c9d2bf57fa8f6ba07d3cdf5f47aa
ARG TARGETARCH
COPY images/maku-harness/fetch_release.py /tmp/fetch_release.py
RUN set -eux; \
    apk add --no-cache python3 ca-certificates; \
    case "${TARGETARCH}" in \
      amd64) csum="${CODEX_SHA256_AMD64}" gsum="${GH_SHA256_AMD64}" msum="${MISE_SHA256_AMD64}" carch=x86_64 march=x64 ;; \
      arm64) csum="${CODEX_SHA256_ARM64}" gsum="${GH_SHA256_ARM64}" msum="${MISE_SHA256_ARM64}" carch=aarch64 march=arm64 ;; \
      *) exit 1 ;; \
    esac; \
    asset="codex-app-server-${carch}-unknown-linux-musl"; \
    python3 /tmp/fetch_release.py openai/codex "rust-v${CODEX_VERSION}" "${asset}.tar.gz" /tmp/codex.tgz; \
    python3 /tmp/fetch_release.py cli/cli "v${GH_VERSION}" "gh_${GH_VERSION}_linux_${TARGETARCH}.tar.gz" /tmp/gh.tgz; \
    python3 /tmp/fetch_release.py jdx/mise "v${MISE_VERSION}" "mise-v${MISE_VERSION}-linux-${march}-musl.tar.gz" /tmp/mise.tgz; \
    printf '%s  %s\n' "${csum}" /tmp/codex.tgz "${gsum}" /tmp/gh.tgz "${msum}" /tmp/mise.tgz | sha256sum -c -; \
    for f in codex gh mise; do tar -xzf "/tmp/$f.tgz" -C /tmp; done; \
    install -D -m 0755 "/tmp/${asset}" /out/codex-app-server; \
    install -D -m 0755 "/tmp/gh_${GH_VERSION}_linux_${TARGETARCH}/bin/gh" /out/gh-real; \
    install -D -m 0755 /tmp/mise/bin/mise /out/mise

FROM base AS codex
# The harness userland contract (images/maku-harness/tests/userland-contract.sh), as in maku-opencode. Codex
# runs the model's commands in the user's own shell: bash, never BusyBox ash.
RUN set -eux; \
    apk add --no-cache python3 py3-pip git rsync ripgrep ca-certificates tini \
      bash coreutils findutils grep sed diffutils make tar gzip xz curl wget jq perl gcompat libstdc++ py3-yaml; \
    addgroup -g 10001 -S agent; \
    adduser -u 10001 -S -G agent -h /home/openhands -s /bin/bash agent; \
    mkdir -p /workspace /opt/agent/bin /etc/agent/git-hooks; \
    chown 10001:10001 /workspace; \
    find / -xdev -type f -perm /6000 -exec chmod ug-s {} +
COPY --from=fetch /out/codex-app-server /usr/local/bin/codex-app-server
COPY --chmod=0755 images/maku-codex/codex_config.py images/maku-codex/codex_rpc.py /opt/agent/

# The H1 proof's harness (charts/agent-factory/tests/intake.sh HARNESS=codex). Never published.
FROM codex AS probe
COPY --chmod=0755 images/maku-codex/probe.py /opt/agent/
USER 10001
ENTRYPOINT ["tini", "--", "python3", "/opt/agent/probe.py"]

FROM codex AS harness
COPY --from=fetch /out/gh-real /usr/local/lib/gh-real
COPY --from=fetch /out/mise /opt/agent/bin/mise

# The venv lives where agent_run.py's shebang names it (images/maku-opencode/Dockerfile says why).
COPY images/maku-opencode/requirements.txt /opt/agent/requirements.txt
RUN python3 -m venv /agent-server/.venv \
 && /agent-server/.venv/bin/pip install --no-cache-dir --require-hashes --only-binary=:all: -r /opt/agent/requirements.txt \
 && ln -s /agent-server/.venv /opt/agent/.venv

# Shared runner modules and git/gh wrappers from images/maku-harness/, both proxies from maku-opencode.
COPY --chmod=0755 \
    images/maku-harness/agent_run.py \
    images/maku-harness/substrate_bootstrap.py \
    images/maku-harness/harness_types.py \
    images/maku-harness/harness_driver.py \
    images/maku-harness/openhands_driver.py \
    images/maku-harness/loop_guard.py \
    images/maku-harness/event_tracing.py \
    images/maku-harness/agent_push.py \
    images/maku-harness/agent_checks.py \
    images/maku-harness/test_contract.py \
    images/maku-harness/git_credential_agent.py \
    images/maku-harness/loop_policy.py \
    images/maku-harness/pr_footer.py \
    images/maku-harness/coordination_integration.py \
    images/maku-harness/browser_tools.py \
    images/maku-harness/skills_boot.py \
    images/maku-harness/guidance.py \
    images/maku-opencode/mcp_proxy.py \
    images/maku-opencode/llm_proxy.py \
    images/maku-codex/codex_api.py \
    images/maku-codex/codex_events.py \
    images/maku-codex/codex_roles.py \
    images/maku-codex/codex_driver.py \
    /opt/agent/
COPY --chmod=0755 images/maku-harness/gh /usr/local/bin/gh
COPY --chmod=0755 images/maku-harness/git /usr/local/bin/git
COPY --chmod=0755 images/maku-harness/commit-msg /etc/agent/git-hooks/commit-msg
COPY --chmod=0755 images/maku-harness/pre-commit /etc/agent/git-hooks/pre-commit
COPY images/maku-harness/gitconfig /etc/gitconfig
RUN ln -s /opt/agent/agent_run.py /usr/local/bin/agent-run \
 && ln -s /opt/agent/agent_push.py /usr/local/bin/agent-push \
 && ln -s /opt/agent/agent_checks.py /usr/local/bin/agent-checks \
 && ln -s /opt/agent/test_contract.py /usr/local/bin/test-contract \
 && ln -s /opt/agent/git_credential_agent.py /usr/local/bin/git-credential-agent

ENV AGENT_HARNESS=codex
ENV GIT_TERMINAL_PROMPT=0
USER 10001
ENTRYPOINT ["tini", "--", "/bin/sh", "-c", "if [ \"${SUBSTRATE_MODE:-}\" = \"1\" ]; then exec /agent-server/.venv/bin/python /opt/agent/substrate_bootstrap.py \"$@\"; else exec /usr/local/bin/agent-run \"$@\"; fi", "--"]

FROM harness AS test
COPY --chown=10001:10001 images/maku-codex/tests /opt/agent/tests
# The harness userland contract, shared with the other images' test stages.
COPY --chown=10001:10001 images/maku-harness/tests/userland-contract.sh /opt/agent/tests/
RUN sh /opt/agent/tests/userland-contract.sh
RUN rg --version \
 && /usr/local/lib/gh-real --version \
 && /opt/agent/bin/mise --version \
 && [ "$(command -v git)" = /usr/local/bin/git ] && [ -x /usr/bin/git ] \
 && cd /opt/agent && /opt/agent/.venv/bin/python -m unittest discover -s tests -v

FROM harness
