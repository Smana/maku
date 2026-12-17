# Static binary on Chainguard's Wolfi git image (hardening H3, HR24): the push applier shells out to
# git to inspect and push a run's bundle, so the final stage carries git and nothing it does not
# need; nonroot, uid 65532. The factory's pod securityContext (restricted PSS) overrides the uid
# anyway. The image job checks git --version is at least 2.48, the first git that fscks the objects
# fetched from a bundle (fetch.fsckObjects).
# The build stage runs on the runner's own arch and cross-compiles: compiling under QEMU
# arm64 emulation outran the prerelease job's 30 minute timeout.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d AS build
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

FROM cgr.dev/chainguard/git:latest@sha256:4246e9df383bf55531524a9f483a65b245e7ab19c7468e49f913d1922356866d
COPY --from=build /out/maku-factory /maku-factory
USER 65532:65532
ENTRYPOINT ["/maku-factory"]
