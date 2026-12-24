# syntax=docker/dockerfile:1.7
# SPDX-License-Identifier: Apache-2.0
#
# Build from the repository root because providers/reference/go.mod replaces
# github.com/Smana/maku with ../..:
#   docker build -f providers/reference/Dockerfile .

FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY providers/reference/go.mod providers/reference/go.sum ./providers/reference/
RUN go -C providers/reference mod download
COPY internal/capwire ./internal/capwire
COPY internal/httpx ./internal/httpx
COPY internal/tlsreload ./internal/tlsreload
COPY providers/reference ./providers/reference
RUN CGO_ENABLED=0 GOOS=linux go -C providers/reference build -trimpath -ldflags="-s -w" -o /out/maku-provider ./cmd/provider

FROM gcr.io/distroless/static-debian12:nonroot
USER 65532:65532
COPY --from=build /out/maku-provider /usr/local/bin/maku-provider
ENTRYPOINT ["/usr/local/bin/maku-provider"]
