# GoReleaser builds the static binary and puts it in $TARGETPLATFORM/.
# The CA bundle is only used by a tcp+TLS Docker context; a unix socket needs none.
FROM alpine AS certs

FROM scratch
ARG TARGETPLATFORM
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY $TARGETPLATFORM/ballast /ballast
ENTRYPOINT ["/ballast"]
