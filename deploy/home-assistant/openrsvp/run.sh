#!/bin/sh
# Starts OpenRSVP with the options from the Configuration tab.

option() {
	jq -r --arg key "$1" '.[$key] // empty' /data/options.json
}

export ENV=production ALLOW_HTTP=true
# Without email there is no easy way to sign in again, so stay signed in.
export SESSION_EXPIRY=8760h
# The network of all apps, where a proxy or tunnel app is. Without this, one
# visitor could use up the sign-in limit for everybody.
export TRUSTED_PROXIES=172.30.32.0/23
BASE_URL=$(option base_url)
export BASE_URL="${BASE_URL:-http://homeassistant.local:8125}"
export SMTP_HOST="$(option smtp_host)"
export SMTP_PORT="$(option smtp_port)"
export SMTP_USERNAME="$(option smtp_username)"
export SMTP_PASSWORD="$(option smtp_password)"
export SMTP_FROM="$(option smtp_from)"

chown -Rh openrsvp:openrsvp /data

# The way back in for somebody who is signed out and has no working email.
export SIGNIN_LINK_FOR="$(option signin_link_for)"
if [ -n "$SIGNIN_LINK_FOR" ]; then
	su -s /bin/sh openrsvp -c 'openrsvp signin-link "$SIGNIN_LINK_FOR"'
fi

exec su -s /bin/sh openrsvp -c 'exec openrsvp'
