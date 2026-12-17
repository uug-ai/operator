# syntax=docker/dockerfile:1.7
# Hardened image: static binary on scratch, runs as 65532, read-only root.

FROM golang:1.26.12-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff AS builder

ENV GOTOOLCHAIN=local

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY api/ ./api/
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY config/ ./config/
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
RUN --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build \
    -mod=readonly -trimpath -buildvcs=false \
    -tags timetzdata,netgo \
    -ldflags "-w -buildid= -X main.version=${VERSION}" \
    -o /out/main ./cmd/operator
RUN install -d -m 0755 /out/runtime /out/runtime/etc /out/runtime/etc/ssl /out/runtime/etc/ssl/certs && \
    install -m 0444 /etc/ssl/certs/ca-certificates.crt /out/runtime/etc/ssl/certs/ca-certificates.crt

# The controller tests need envtest binaries and run in the Check workflow;
# here they skip.
FROM builder AS test
RUN --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    test -z "$(gofmt -l api cmd internal)" && \
    go vet -tags=timetzdata,netgo ./... && \
    CGO_ENABLED=1 go test -race -mod=readonly -tags=timetzdata,netgo ./... && \
    /out/main version && \
    go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 -tags=timetzdata,netgo ./... && \
    go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 -mode=binary /out/main

FROM scratch
ARG VERSION=dev
ARG REVISION=unknown
ARG CREATED
LABEL org.opencontainers.image.title="operator" \
      org.opencontainers.image.description="Kubernetes operator that provisions Hub sites and groups through the hub-api" \
      org.opencontainers.image.source="https://github.com/uug-ai/operator" \
      org.opencontainers.image.vendor="UUG.AI" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.created="${CREATED}"
COPY --from=builder --chown=0:0 /out/runtime/ /
COPY --from=builder --chown=0:0 --chmod=0555 /out/main /app/main

USER 65532:65532
WORKDIR /app

# Serves metrics on :8080 and the health probes on :8081.
ENTRYPOINT ["/app/main"]
