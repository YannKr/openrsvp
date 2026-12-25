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

The packages need OpenRSVP 1.8.7 or newer. After a release, run `deploy/set-version.sh <version>`, which also fills in the image digest for Umbrel.

All of them set `ALLOW_HTTP=true`, except Coolify, which has HTTPS. Home servers are opened at `http://` addresses. They also keep people signed in for a year, because without email there is no easy way to sign in again.

**Render and Railway** have no package. Both mount the data disk as root, and OpenRSVP does not run as root. On Railway, deploy the image `ghcr.io/yannkr/openrsvp`, add a volume at `/data`, and set `RAILWAY_RUN_UID=0`, `ENV=production` and `BASE_URL`. On Render a disk needs a paid plan, and there is no documented way to change its owner.
