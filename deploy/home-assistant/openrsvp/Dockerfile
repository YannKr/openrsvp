FROM ghcr.io/yannkr/openrsvp:1.12.0@sha256:ef7e2e60ade2891b31343acfcaa7ac069ceae52302cfd9fbd210d0dee3e881f0
# Home Assistant creates /data as root. run.sh gives it to the user openrsvp and
# then starts OpenRSVP as that user.
USER root
RUN apk add --no-cache jq
COPY run.sh /run.sh
ENTRYPOINT ["/bin/sh", "/run.sh"]
