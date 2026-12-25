FROM ghcr.io/yannkr/openrsvp:1.10.0@sha256:854e52706813b4da188ab8bacc1a3122effe986b81131bdb022e8870c0f58e1b
# Home Assistant creates /data as root. run.sh gives it to the user openrsvp and
# then starts OpenRSVP as that user.
USER root
RUN apk add --no-cache jq
COPY run.sh /run.sh
ENTRYPOINT ["/bin/sh", "/run.sh"]
