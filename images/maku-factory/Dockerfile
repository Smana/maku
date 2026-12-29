# Static binary on Chainguard's Wolfi git image (hardening H3, HR24): the push applier shells out to
# git to inspect and push a run's bundle, so the final stage carries git and nothing it does not
# need; nonroot, uid 65532. The factory's pod securityContext (restricted PSS) overrides the uid
# anyway. The image job checks git --version is at least 2.48, the first git that fscks the objects
# fetched from a bundle (fetch.fsckObjects).
# The build stage runs on the runner's own arch and cross-compiles: compiling under QEMU
# arm64 emulation outran the prerelease job's 30 minute timeout.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
      -ldflags="-s -w -X github.com/Smana/maku/internal/version.Version=${VERSION}" \
      -o /out/maku-factory ./cmd/maku-factory

FROM cgr.dev/chainguard/git:latest@sha256:ab199d57e831eaae4e1bdaf127f017e595a22f466539f74c01dabec058a38b4e
COPY --from=build /out/maku-factory /maku-factory
USER 65532:65532
ENTRYPOINT ["/maku-factory"]
