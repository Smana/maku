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
ARG TARGETARCH
COPY images/maku-harness/fetch_release.py /tmp/fetch_release.py
RUN set -eux; \
    apk add --no-cache python3 ca-certificates; \
    case "${TARGETARCH}" in \
      amd64) csum="${CODEX_SHA256_AMD64}" carch=x86_64 ;; \
      arm64) csum="${CODEX_SHA256_ARM64}" carch=aarch64 ;; \
      *) exit 1 ;; \
    esac; \
    asset="codex-app-server-${carch}-unknown-linux-musl"; \
    python3 /tmp/fetch_release.py openai/codex "rust-v${CODEX_VERSION}" "${asset}.tar.gz" /tmp/codex.tgz; \
    echo "${csum}  /tmp/codex.tgz" | sha256sum -c -; \
    tar -xzf /tmp/codex.tgz -C /tmp; \
    install -D -m 0755 "/tmp/${asset}" /out/codex-app-server

FROM base AS codex
# The harness userland contract (images/maku-harness/tests/userland-contract.sh), as in maku-opencode. Codex
# runs the model's commands in the user's own shell: bash, never BusyBox ash.
RUN set -eux; \
    apk add --no-cache python3 py3-pip git rsync ripgrep ca-certificates tini \
      bash coreutils findutils grep sed diffutils make tar gzip xz curl jq gcompat libstdc++ py3-yaml; \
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
