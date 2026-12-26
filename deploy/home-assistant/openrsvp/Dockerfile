FROM ghcr.io/yannkr/openrsvp:1.11.0@sha256:a91d1e2cce2ff982a21da035e3bd4cec83be4b99ed1f26c5862898a951993d84
# Home Assistant creates /data as root. run.sh gives it to the user openrsvp and
# then starts OpenRSVP as that user.
USER root
RUN apk add --no-cache jq
COPY run.sh /run.sh
ENTRYPOINT ["/bin/sh", "/run.sh"]
