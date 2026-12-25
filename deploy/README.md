# Packages for app stores

Each folder holds the package for one store, and a README on how to submit it.

| Folder | Ready to submit | Setup code for the first sign-in | Email settings |
|--------|-----------------|----------------------------------|----------------|
| `umbrel` | pull request | the app password that umbrelOS shows | app settings, from umbrelOS 2.0 |
| `casaos` | pull request | log | app settings |
| `truenas` | issue, then pull request | log | install form |
| `unraid` | own repository, then a form | log | template |
| `home-assistant` | own repository, no review | log | Configuration tab |
| `runtipi` | own repository, the official store is closed | log | install form |
| `coolify` | closed at the moment, people can paste the file | log | environment variables |

The packages need OpenRSVP 1.10.0 or newer. After a release, run `deploy/set-version.sh <version>`. It fills in the version and the digest of the image. Until then the files contain `REPLACE_WITH_DIGEST` and do not work, so do not submit them. Unraid gets the major version only, see its README.

All of them set `ALLOW_HTTP=true`, except Coolify, which has HTTPS. Home servers are opened at `http://` addresses. They also keep people signed in for a year, because without email there is no easy way to sign in again.

**Behind a proxy** all visitors seem to come from one address, unless `TRUSTED_PROXIES` names the proxy. Then one visitor can use up the sign-in limit for everybody. The packages set it for Umbrel, Runtipi, Home Assistant and Coolify, where the network of the proxy is known. On the others it is a setting. umbrelOS 2.0 does not tell apps the address of visitors at home, only of those who come through a tunnel.

**Render and Railway** have no package. Both mount the data disk as root, and OpenRSVP does not run as root. On Railway, deploy the image `ghcr.io/yannkr/openrsvp`, add a volume at `/data`, and set `RAILWAY_RUN_UID=0`, `ENV=production` and `BASE_URL`. Railway does not document the address of its proxy, so `TRUSTED_PROXIES` has to be found out there. On Render a disk needs a paid plan, and there is no documented way to change its owner.
