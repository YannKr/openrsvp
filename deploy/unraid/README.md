# Unraid

The files here are a complete repository for [Community Apps](https://ca.unraid.net/submit).

1. Create a public GitHub repository, such as `unraid-templates`, with `ca_profile.xml`, `templates/` and an MIT `LICENSE` at its root.
2. Try it: copy `openrsvp.xml` to `/boot/config/plugins/dockerMan/templates-user/` on an Unraid server, then Docker, Add Container, and choose the template.
3. Submit the repository at https://ca.unraid.net/submit/new. Its Validate and Scan steps show problems first.

The icon needs `deploy/icon.png` on the main branch of OpenRSVP. The template uses the image tag `1`, which gets every update of version 1. Unraid never changes the tag of an installed app, so an exact version would leave people without security fixes. Unraid also cannot check for updates of an image with a digest.

First sign-in: setup code in the log. Email settings: in the template.
