# OpenRSVP

## First sign-in

1. Start the app and open the **Log** tab. It shows a setup code.
2. Choose **Open web UI** and enter the code and your email address.

The code works once, for an hour. After that, the log shows a new one.

## Email

To email invitations and sign-in links, fill in the SMTP settings of your email provider in the **Configuration** tab. Without email you can still share invitation links yourself. You then stay signed in only in the browser that you used first. If you lose that, use "Show a sign-in link for".

## Guests outside your home

They must be able to reach the page, for example through a reverse proxy with HTTPS or a Cloudflare Tunnel to port 8125. Then set "Address" to what they type. They do not need access to Home Assistant.

Use a proxy or tunnel that runs as a Home Assistant app. Behind one on another computer, all visitors count as one, and one of them can use up the sign-in limit for everybody.
