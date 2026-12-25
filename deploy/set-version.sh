#!/bin/sh
# Puts a released version into all packages: deploy/set-version.sh 1.8.7
# Run it after the image is on ghcr.io, because Umbrel also needs its digest.
set -eu
version=${1:?usage: set-version.sh <version>}
cd "$(dirname "$0")"

token=$(curl -fsS "https://ghcr.io/token?scope=repository:yannkr/openrsvp:pull" | sed 's/.*"token":"\([^"]*\)".*/\1/')
digest=$(curl -fsSI -H "Authorization: Bearer $token" -H "Accept: application/vnd.oci.image.index.v1+json" \
	"https://ghcr.io/v2/yannkr/openrsvp/manifests/$version" | tr -d '\r' | sed -n 's/^docker-content-digest: //Ip')
[ -n "$digest" ] || { echo "ghcr.io has no image $version" >&2; exit 1; }

sed -i.bak "s|openrsvp:[0-9.]*@sha256:[A-Za-z0-9_]*|openrsvp:$version@$digest|" umbrel/openrsvp/docker-compose.yml
sed -i.bak "s|openrsvp:[0-9][0-9.]*|openrsvp:$version|" casaos/OpenRSVP/docker-compose.yml \
	runtipi/apps/openrsvp/docker-compose.yml home-assistant/openrsvp/Dockerfile coolify/openrsvp.yaml
sed -i.bak "s|^\( *\)version: \"[0-9.]*\"|\1version: \"$version\"|" umbrel/openrsvp/umbrel-app.yml \
	casaos/OpenRSVP/docker-compose.yml home-assistant/openrsvp/config.yaml
sed -i.bak "s|\"version\": \"[0-9.]*\"|\"version\": \"$version\"|" runtipi/apps/openrsvp/config.json
sed -i.bak "s|^app_version: .*|app_version: $version|" truenas/openrsvp/app.yaml
sed -i.bak "/openrsvp\$/{n;s|tag: .*|tag: $version|;}" truenas/openrsvp/ix_values.yaml
find . -name '*.bak' -exec rm {} +
echo "All packages use $version ($digest)."
