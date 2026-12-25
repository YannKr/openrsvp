# Umbrel

`openrsvp/` is the folder for the [Umbrel App Store](https://github.com/getumbrel/umbrel-apps).

1. Fork `getumbrel/umbrel-apps` and copy `openrsvp/` to its root.
2. Run `npm install && npm run lint:apps -- openrsvp --check-images`.
3. Install it on an Umbrel and try it. This was not possible while writing it.
4. Open a pull request with a few screenshots and `deploy/icon.svg`, and say that you maintain OpenRSVP: others may only request apps. Put its number into `submission`.

Umbrel wants apps that people already use. If they decline, use a [community app store](https://github.com/getumbrel/umbrel-community-app-store): there, the folder and `id` start with the ID of your store (also in `APP_HOST`), and `icon` is a link to the image.

First sign-in: the password that umbrelOS shows for the app. Email settings: in the settings of the app, from umbrelOS 2.0. Older versions cannot set them.
