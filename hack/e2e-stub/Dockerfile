# Stdlib-only stub for spec-intake k3d; built with the repo root as context.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY hack/e2e-stub ./hack/e2e-stub
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/e2e-stub ./hack/e2e-stub

FROM --platform=$TARGETPLATFORM golang:1.27.5-alpine@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d
RUN apk add --no-cache git git-daemon ca-certificates
COPY --from=build /out/e2e-stub /usr/local/bin/e2e-stub
RUN git init --bare /srv/git/owner/repo.git \
  && work="$(mktemp -d)" \
  && git -C "$work" init -q \
  && mkdir -p "$work/.github" \
  && printf 'factory: demo\n' > "$work/.github/agent-factory.yaml" \
  && printf '# e2e-stub repository\n' > "$work/README.md" \
  && git -C "$work" add . \
  && git -C "$work" -c user.name=e2e -c user.email=e2e@example.invalid commit -q -m init \
  && git -C "$work" push -q /srv/git/owner/repo.git HEAD:main \
  && git --git-dir=/srv/git/owner/repo.git symbolic-ref HEAD refs/heads/main \
  && rm -rf "$work" \
  && chown -R 65532:65532 /srv/git
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/e2e-stub"]
