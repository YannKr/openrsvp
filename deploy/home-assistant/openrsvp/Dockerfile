FROM ghcr.io/yannkr/openrsvp:1.11.1@sha256:703396b99b1785c20f6ae3c1c0dff770727ceb255db5a18485cda026830a4e41
# Home Assistant creates /data as root. run.sh gives it to the user openrsvp and
# then starts OpenRSVP as that user.
USER root
RUN apk add --no-cache jq
COPY run.sh /run.sh
ENTRYPOINT ["/bin/sh", "/run.sh"]
