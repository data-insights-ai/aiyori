# The aiyori-postgres image: the PostgreSQL image the stack ran before,
# with pgvector, which keeps the vectors of the workspace search
# (docs/explanation/assistants.md, "Asking the workspace"), and age, which
# the Kubernetes Job backup encrypts its dump with (deploy/OPERATIONS.md,
# Backup and restore). Built on the official image of the same
# PostgreSQL on Alpine 3.25, so the data directory keeps its owner (70);
# the database collates with musl's libc provider, which sorts by byte
# in every Alpine release, so a newer Alpine reorders no index. pgvector
# is compiled from its release tarball, pinned by checksum, without
# CPU-specific code (OPTFLAGS) and without the LLVM bitcode the JIT would
# need; the build tools go with their layer.

# age, cross-compiled on the build's own platform (no emulation) with the
# Go of the release, so the scan sees a current Go; the module and its
# dependencies are checked against Go's checksum database. It is built in
# a module of its own so a dependency with a fixed vulnerability is
# raised to at least the fixed release (XCRYPTO: age v1.4.0 requires
# golang.org/x/crypto v0.55.0, GO-2026-6354 and GO-2026-6355); drop the
# floor once an age release requires it.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS age
ARG TARGETARCH
ARG AGE=v1.4.0
ARG XCRYPTO=v0.60.0
WORKDIR /build
RUN go mod init build/age \
    && go get filippo.io/age/cmd/age@${AGE} golang.org/x/crypto@${XCRYPTO} \
    && CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /age filippo.io/age/cmd/age

FROM postgres:19.0-alpine3.25@sha256:6b82e2d3451fb17269ec8993e3aaad8e02f8d729c8c207a0a3cb83a3e938b6b8
ARG PGVECTOR=0.8.7
ADD --checksum=sha256:cac0b10c360f05b2d521200105ba3697e773d4cd3731f5a915a7e37ebe0bea85 \
    https://github.com/pgvector/pgvector/archive/refs/tags/v${PGVECTOR}.tar.gz /tmp/pgvector.tar.gz
# The base image's krb5-libs and busybox carry CVE-2026-155441,
# CVE-2026-124747, CVE-2026-38753 and CVE-2026-38755, which Alpine 3.25
# fixed after the digest; the floors take its fixed packages until a
# newer digest carries them.
RUN apk add --no-cache "krb5-libs>=1.22.5-r0" "busybox>=1.38.0-r13" "busybox-binsh>=1.38.0-r13" \
        "ssl_client>=1.38.0-r13" \
    && apk add --no-cache --virtual .build build-base \
    && mkdir /tmp/pgvector && tar -xzf /tmp/pgvector.tar.gz -C /tmp/pgvector --strip-components=1 \
    && make -C /tmp/pgvector OPTFLAGS="" with_llvm=no \
    && make -C /tmp/pgvector OPTFLAGS="" with_llvm=no install \
    && apk del .build && rm -rf /tmp/pgvector /tmp/pgvector.tar.gz \
    # The entrypoint switches from root with gosu, a Go binary the scan
    # flags whenever its Go is old. The image runs as postgres (uid 70)
    # itself, below, so the entrypoint never needs it.
    && rm /usr/local/bin/gosu
COPY --from=age --chmod=0555 /age /usr/local/bin/age
USER 70:70
LABEL org.opencontainers.image.title="aiyori-postgres" \
      org.opencontainers.image.licenses="PostgreSQL AND BSD-3-Clause" \
      org.opencontainers.image.source="https://github.com/data-insights-ai/aiyori"
