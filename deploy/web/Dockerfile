# The web image: Caddy as the public entry, the static web app, built by
# `make web-build` into web/dist, and this version's documentation site
# at /docs/, built by `make docs-build` into docs/.vitepress/dist (the
# build context is the repository root). /data (Caddy's certificates) and
# /config belong to the unprivileged user it runs as, so named volumes
# start out writable for it. The Alpine packages with a fixed known
# vulnerability are upgraded to at least the fixed release, so the build
# fails rather than ship one the release scan would stop; drop a floor
# once the base image carries it.
#
# Caddy itself is rebuilt with xcaddy at the base image's version, cross-
# compiled on the build's platform, so a dependency with a fixed
# vulnerability is raised to at least the fixed release; drop a floor
# once a Caddy release carries it. Caddy 2.11.9 ships
# github.com/klauspost/compress v1.20.1 (COMPRESS: GHSA-fpmh-frq8-7rj8)
# and golang.org/x/net v0.60.0 (XNET: GO-2026-6860, GO-2026-6866,
# GO-2026-7051). The build tags are the official image's. XCADDY_SETCAP=0:
# the builder would give the binary cap_net_bind_service as effective,
# which the kernel refuses to run under cap_drop ALL with
# no-new-privileges, as Compose and Kubernetes run it; Caddy binds only
# 8443 and needs no capability.
FROM --platform=$BUILDPLATFORM caddy:2.11.9-builder-alpine@sha256:9b3b78b3c3217d80a9c3b1ed0bef225f88a08b13b6ab49d2acb9c25236ce2d8b AS caddy
ARG TARGETARCH
ARG CADDY=v2.11.9
ARG COMPRESS=v1.20.2
ARG XNET=v0.64.0
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH XCADDY_SETCAP=0 \
    XCADDY_GO_BUILD_FLAGS="-trimpath -ldflags=-s -tags=nobadger,nomysql,nopgx" \
    xcaddy build ${CADDY} --with github.com/klauspost/compress@${COMPRESS} \
    --replace golang.org/x/net=golang.org/x/net@${XNET} --output /caddy

FROM caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
COPY --from=caddy --chmod=0555 /caddy /usr/bin/caddy
RUN apk add --no-cache --upgrade "libcrypto3>=3.5.9-r1" "libssl3>=3.5.9-r1" "zlib>=1.4-r0" \
    "busybox>=1.37.0-r32" "busybox-binsh>=1.37.0-r32" "ssl_client>=1.37.0-r32" \
    && mkdir -p /data /config /srv && chown 65532:65532 /data /config
COPY deploy/web/Caddyfile /etc/caddy/Caddyfile
COPY --chmod=0555 deploy/web/reload-on-renewal.sh /usr/local/bin/reload-on-renewal.sh
COPY web/dist/ /srv/
COPY docs/.vitepress/dist/ /srv/docs/
# Served at /docs/THIRD_PARTY_LICENSES, built by `make third-party-licenses`.
COPY build/THIRD_PARTY_LICENSES /srv/docs/THIRD_PARTY_LICENSES
# Aiyori's app and documentation under its license, Caddy under its own;
# without these the image would carry the Caddy image's labels.
LABEL org.opencontainers.image.title="aiyori-web" \
      org.opencontainers.image.licenses="LicenseRef-PolyForm-Internal-Use-1.0.0 AND Apache-2.0" \
      org.opencontainers.image.source="https://github.com/data-insights-ai/aiyori"
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/reload-on-renewal.sh"]
