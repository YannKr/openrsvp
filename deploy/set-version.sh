#!/bin/sh
# Puts a released version into all packages: deploy/set-version.sh 1.10.0
# Run it after the image is on ghcr.io, because most packages also need its digest.
set -eu
version=${1:?usage: set-version.sh <version>}
echo "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || { echo "not a version: $version" >&2; exit 2; }
cd "$(dirname "$0")"

token=$(curl -fsS "https://ghcr.io/token?scope=repository:yannkr/openrsvp:pull" | sed 's/.*"token":"\([^"]*\)".*/\1/')
digest=$(curl -fsSI -H "Authorization: Bearer $token" -H "Accept: application/vnd.oci.image.index.v1+json" \
	"https://ghcr.io/v2/yannkr/openrsvp/manifests/$version" | tr -d '\r' | sed -n 's/^docker-content-digest: //Ip')
echo "$digest" | grep -Eq '^sha256:[0-9a-f]{64}$' || { echo "ghcr.io has no image $version" >&2; exit 1; }

images="umbrel/openrsvp/docker-compose.yml casaos/OpenRSVP/docker-compose.yml runtipi/apps/openrsvp/docker-compose.yml
	home-assistant/openrsvp/Dockerfile coolify/openrsvp.yaml"
sed -i.bak "s|openrsvp:[0-9.]*@sha256:[A-Za-z0-9_]*|openrsvp:$version@$digest|" $images
sed -i.bak "s|tag: \"[0-9.]*@sha256:[A-Za-z0-9_]*\" # openrsvp|tag: \"$version@$digest\" # openrsvp|" truenas/openrsvp/ix_values.yaml
sed -i.bak "s|openrsvp:[0-9][0-9]*<|openrsvp:${version%%.*}<|" unraid/templates/openrsvp.xml
sed -i.bak "s|^\( *\)version: \"[0-9.]*\"|\1version: \"$version\"|" umbrel/openrsvp/umbrel-app.yml \
	casaos/OpenRSVP/docker-compose.yml home-assistant/openrsvp/config.yaml
sed -i.bak "s|\"version\": \"[0-9.]*\"|\"version\": \"$version\"|" runtipi/apps/openrsvp/config.json
sed -i.bak "s|^app_version: .*|app_version: $version|" truenas/openrsvp/app.yaml
find . -name '*.bak' -exec rm {} +

for file in $images truenas/openrsvp/ix_values.yaml; do
	grep -q "$version@$digest" "$file" || { echo "$file was not changed" >&2; exit 1; }
done
echo "All packages use $version ($digest)."
