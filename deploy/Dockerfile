# The aiyori image: the one binary, cross-compiled by `make image`
# (build/linux-<arch>/aiyori), on a distroless base without shell or
# package manager. It runs as the distroless nonroot user (65532).
FROM gcr.io/distroless/static-debian13:nonroot@sha256:aafe993665bf6200db38a02c11a9351e782a84b6a45e7f33b6695638c88e3931
ARG TARGETARCH
ARG VERSION=dev
LABEL org.opencontainers.image.title="aiyori" \
      org.opencontainers.image.licenses="LicenseRef-PolyForm-Internal-Use-1.0.0" \
      org.opencontainers.image.source="https://github.com/data-insights-ai/aiyori" \
      org.opencontainers.image.version="${VERSION}"
COPY --chmod=0555 build/linux-${TARGETARCH}/aiyori /aiyori
# The licenses of the code in the binary and in the web image, built by
# `make third-party-licenses`.
COPY build/THIRD_PARTY_LICENSES /THIRD_PARTY_LICENSES
USER 65532:65532
# The attachments directory, owned by 65532, so an empty volume mounted
# here starts with that owner (distroless has no shell to mkdir).
WORKDIR /var/lib/aiyori/attachments
WORKDIR /
ENTRYPOINT ["/aiyori"]
CMD ["serve"]
