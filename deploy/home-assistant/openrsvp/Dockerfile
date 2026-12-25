FROM ghcr.io/yannkr/openrsvp:1.10.0@sha256:REPLACE_WITH_DIGEST
# Home Assistant creates /data as root. run.sh gives it to the user openrsvp and
# then starts OpenRSVP as that user.
USER root
RUN apk add --no-cache jq
COPY run.sh /run.sh
ENTRYPOINT ["/bin/sh", "/run.sh"]
