# syntax=docker/dockerfile:1.7
# SPDX-License-Identifier: Apache-2.0

FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/maku-provider ./cmd/provider

FROM gcr.io/distroless/static-debian12:nonroot
USER 65532:65532
COPY --from=build /out/maku-provider /usr/local/bin/maku-provider
ENTRYPOINT ["/usr/local/bin/maku-provider"]
