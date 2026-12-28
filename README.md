# 🎉 OpenRSVP

A self-hosted, privacy-first alternative to Evite. Create beautiful event invitations, manage RSVPs, and communicate with guests — all without ads or data tracking. Perfect for birthday parties, gatherings, and celebrations.

## ✨ Features

- 🎨 **Illustrated Invitations** — 26 drawn designs in 103 color versions. Describe your party in a sentence to find one. Each opens from an envelope, prints at 5×7 inches and shows up in link previews. 10 classic templates take your own photo
- 🔐 **Passwordless Auth** — Magic link sign-in, no passwords to manage
- 📋 **Easy RSVPs** — Guests respond with one click, no account needed. Track dietary needs and plus-ones, with separate totals for adults and children if you need them. For seated dinners and weddings, guests can name each person they bring, with a diet or allergy note and the meal
- 🪑 **Seating Plan** — Set up tables and let the planner seat up to 2,000 people in seconds: it keeps parties together and chosen people apart, and says which wishes it could not meet. Move anyone by touch, mouse or keyboard, take back every step, and print a chart, a list by name, place cards and a caterer sheet
- 🥗 **Sign-up Lists** — Ask for what to bring or who helps when, starting with a ready-made list. Guests sign up on their own page, never more than you need, and their reminder email names it
- 📬 **Notifications** — Pluggable email (SMTP, SendGrid, SES) and SMS (Twilio, Vonage, SNS) providers
- 💌 **Answers by Email (experimental)** — Guests can answer an invitation in their own words. You see a filled-in answer next to them, and accept or correct it. Off until you set up a mailbox
- 💬 **Messaging** — Two-way communication between organizers and attendees
- ⏰ **Scheduled Reminders** — Automatic event reminders to guests
- 📝 **Guestbook** — Attendees can leave comments on event pages, delete their own, with organizer moderation
- ✍️ **Add Guests** — Enter one or a few guests by hand, or paste a list of names and addresses
- 📥 **CSV Import** — Bulk import guest lists from CSV files with validation and duplicate detection
- 🔗 **Webhooks** — Real-time HTTP callbacks for RSVP and event lifecycle events with HMAC signing
- 📊 **Email Tracking** — Delivery status, open tracking, bounce/complaint handling, and per-event email statistics
- ✉️ **Unsubscribe & Suppression** — One-click unsubscribe footer on reminder/message emails, with a suppression list that skips opted-out addresses
- 🗣️ **Guest Feedback** — A "Report a problem" widget on public RSVP pages lets guests flag issues without logging in
- 🧭 **Setup Wizard** — First-run wizard for instance name, default timezone, sign-up policy, and support email
- 📦 **Data Export & Account Deletion** — Organizers can export all their data and permanently delete their account from an Account settings page
- 🛡️ **Privacy by Design** — Data auto-deletes after a configurable retention period (default 30 days post-event)
- 🤖 **Bot Protection** — Honeypot fields and IP-based rate limiting
- 📈 **Instance Admin** — Aggregate dashboard for instance-wide statistics (events, guests, RSVP rates, notification health, feature adoption) — privacy-first, no individual tracking
- 🏠 **Self-Hosted** — Single Docker container, you own your data
- 🗄️ **SQLite or PostgreSQL** — SQLite by default; PostgreSQL is fully supported and CI-tested. The full test suite runs against both

## 🚀 Quick Start

### Docker One-Liner

```bash
docker run -d --name openrsvp -p 8080:8080 -v openrsvp-data:/data -e BASE_URL=http://localhost:8080 ghcr.io/yannkr/openrsvp:latest
```

The log shows a setup code:

```bash
docker logs openrsvp
```

Open http://localhost:8080, enter the code and your email address, and you're good to go! 🎊 To invite real guests, continue with the [self-hosting guide](#-self-hosting-guide).

### Docker Compose

This stack is for a look around and for development, on your own computer. It comes with a mail catcher, so no email leaves your computer.

```bash
git clone https://github.com/yannkr/openrsvp.git
cd openrsvp
cp .env.example .env
docker compose up -d
```

1. Open http://localhost:8091 and enter any email address to sign in
2. Open http://localhost:8025, where every email of this stack arrives, and click the sign-in link

SMTP settings in `.env` have no effect here, because `docker-compose.yml` sets its own. For real email, use the compose file in the [self-hosting guide](#-self-hosting-guide).

### With PostgreSQL

Set `POSTGRES_USER`, `POSTGRES_PASSWORD` and `POSTGRES_DB` in `.env` first. They are commented out in `.env.example`.

```bash
docker compose -f docker-compose.yml -f docker-compose.postgres.yml up -d
```

## 🛠️ Development

### Prerequisites

- Go 1.26+ (when `GOTOOLCHAIN=auto`, the default, the `toolchain go1.27.5` directive downloads the patched compiler)
- Node.js 24+
- Make

### Setup

```bash
# Install dependencies
go mod download
cd web && npm install && cd ..

# Copy environment config, then set these in .env:
#   ENV=development              (writes the sign-in links to the log)
#   DB_DSN=openrsvp.db
#   UPLOADS_DIR=tmp/uploads
#   BASE_URL=http://localhost:5173
cp .env.example .env

# Start the Go backend
make dev

# In another terminal, start the Svelte dev server
cd web && npm run dev
```

The Svelte dev server at http://localhost:5173 proxies API requests to the Go backend at http://localhost:8080.

### Build

```bash
# Build everything (frontend + backend)
make build

# Output: bin/openrsvp
```

### 🗄️ Database & Migrations

`make replay` plays a few hundred invented parties against the last release and your version, and shows every difference that people would notice, for example before you merge a dependency update. See [tests/replay](tests/replay/README.md).

The full test suite runs against both SQLite and PostgreSQL in CI. Migrations live in per-dialect directories, `internal/database/migrations/sqlite` and `internal/database/migrations/postgres`, because some schema changes (for example CHECK-constraint edits) differ between the two engines. When you add a migration, add it to both directories. Each one runs in a single transaction together with its version number, so it must not contain `BEGIN`, `COMMIT`, or a statement that cannot run inside a transaction.

### 📁 Project Structure

```
openrsvp/
├── cmd/openrsvp/main.go          # Entry point
├── internal/
│   ├── config/                    # Environment-based configuration
│   ├── database/                  # DB interface, SQLite/Postgres drivers, migrations
│   ├── auth/                      # Magic link authentication + middleware
│   ├── event/                     # Event CRUD
│   ├── rsvp/                      # RSVP system
│   ├── invite/                    # Invite card templates + customization
│   ├── message/                   # Organizer-attendee messaging
│   ├── comment/                   # Event page guestbook/comments
│   ├── webhook/                   # Webhook endpoints + SSRF-safe dispatcher
│   ├── notification/              # Email/SMS provider interface + implementations
│   ├── reply/                     # Answers by email: mailbox, readers, rules
│   ├── scheduler/                 # Background jobs (reminders, cleanup)
│   ├── seating/                   # Seating plans and the planner
│   ├── signup/                    # Sign-up lists: what to bring, who helps
│   ├── security/                  # Rate limiting, honeypot, CSRF, sanitization
│   ├── stats/                     # Instance admin statistics (aggregate-only)
│   └── server/                    # HTTP server, router, embedded frontend
├── web/                           # SvelteKit frontend (Tailwind CSS)
├── Dockerfile                     # Multi-stage build
├── docker-compose.yml             # SQLite mode
└── docker-compose.postgres.yml    # PostgreSQL override
```

## ⚙️ Configuration

All configuration is via environment variables. See [`.env.example`](.env.example) for all options.

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | Server port |
| `ENV` | `development` | Environment (`development` or `production`) |
| `DB_DRIVER` | `sqlite` | Database driver (`sqlite` or `postgres`) |
| `DB_DSN` | `/data/openrsvp.db` | Database connection string |
| `UPLOADS_DIR` | `/data/uploads` | Directory for uploaded files |
| `BASE_URL` | `http://localhost:8080` | The address that people type to open the site. Links in emails start with it. With `ENV=production` it must start with `https://`, unless `ALLOW_HTTP=true`. An admin who opens the site at another address sees a warning |
| `ALLOW_HTTP` | `false` | `true` lets people sign in on pages opened over `http://`. Use it on a home network only: others on the same network can read along and use the sign-in. It does not apply to the host of an `https://` `BASE_URL`: that site still refuses to sign people in over `http://`. Requests over `https://` always get secure cookies |
| `SETUP_CODE` | _(empty)_ | Your own setup code for a new instance, instead of the random one in the log. It needs 20 letters or digits or more. The server does not start with one that is easy to guess, such as words or `123456…`. `openssl rand -hex 16` makes a good one. Once the instance has an owner, it does nothing |
| `NOTIFICATION_EMAIL_PROVIDER` | `smtp` | Email provider (`smtp`, `sendgrid`, `ses`) |
| `DEFAULT_RETENTION_DAYS` | `30` | Days after event to auto-delete data. An event you delete before its date is erased this many days after the deletion |
| `FEEDBACK_GITHUB_TOKEN` | _(empty)_ | GitHub PAT for posting feedback as Issues |
| `FEEDBACK_GITHUB_REPO` | _(empty)_ | Target repo for Issues, e.g. `owner/repo` |
| `FEEDBACK_EMAIL` | _(empty)_ | Email address to receive feedback (fallback) |
| `TRUSTED_PROXIES` | _(empty)_ | Comma-separated CIDR ranges of trusted reverse proxies (e.g. `10.0.0.0/8,172.16.0.0/12`). When set, `X-Forwarded-For` / `X-Real-IP` headers are trusted to determine client IP. When empty (default), only `RemoteAddr` is used, which prevents IP spoofing. Without it, all visitors behind a proxy count as one, so one of them can use up the sign-in limit for everybody. **Set this when running behind a reverse proxy (Nginx, Caddy, etc.)** |
| `WEBHOOK_SECRET` | _(empty)_ | Shared secret for the SendGrid and SES delivery webhooks. It must be 32 characters or more. `openssl rand -hex 32` gives 64 characters, which is a good value. Give the provider the webhook URL with `?token=<secret>` appended. While this value is empty, the webhook routes answer `404` for every request. **The token travels in the URL, so reverse-proxy access logs record it. Rotate the secret if you share those logs.** |
| `MAX_COHOSTS_PER_EVENT` | `10` | Maximum number of co-hosts allowed per event |
| `NOTIFICATION_WORKERS` | `5` | Number of emails and texts sent at the same time (1 to 100). Mail providers limit parallel connections, so check their limit before you raise it |
| `ALLOW_SIGNUPS` | `true` | If `true`, any email can create an organizer account with a magic link. If `false`, only existing organizers and the emails in `ADMIN_EMAILS` can sign in. The setup wizard can change this value while the server runs. A new instance can always be opened with the setup code |
| `ADMIN_EMAILS` | _(empty)_ | Comma-separated list of instance admin emails (e.g. `admin@example.com,ops@example.com`). Admin status is synced on every page load — add or remove emails and changes take effect immediately without requiring re-login. While this is empty, the person who used the setup code is the admin |

### 📧 Email Providers

Signing in needs working email. The server checks the settings when it starts and logs what is wrong. To send a test email and see the reason if it fails:

```bash
docker exec openrsvp openrsvp test-email you@example.com
```

With Docker Compose, use `docker compose exec openrsvp openrsvp test-email you@example.com`. Without Docker, run `openrsvp test-email you@example.com` with the same environment variables as the server.

**SMTP** (default):

| Variable | Description |
|----------|-------------|
| `SMTP_HOST` | SMTP server hostname |
| `SMTP_PORT` | SMTP server port (default: `587`). Port `465` uses TLS from the start. Other ports use STARTTLS when the server offers it |
| `SMTP_USERNAME` | SMTP username. The login is only sent over TLS, except to `localhost` |
| `SMTP_PASSWORD` | SMTP password |
| `SMTP_FROM` | Sender email address, with an optional name: `Party <party@example.com>` |

**SendGrid** (`NOTIFICATION_EMAIL_PROVIDER=sendgrid`):

| Variable | Description |
|----------|-------------|
| `SENDGRID_API_KEY` | SendGrid API key (`SG.xxxxx`) |
| `SENDGRID_FROM` | Sender email address, with an optional name: `Party <party@example.com>` |

**AWS SES** (`NOTIFICATION_EMAIL_PROVIDER=ses`):

| Variable | Description |
|----------|-------------|
| `SES_REGION` | AWS region (e.g. `us-east-1`) |
| `SES_USERNAME` | SES SMTP username |
| `SES_PASSWORD` | SES SMTP password |
| `SES_FROM` | Sender email address, with an optional name: `Party <party@example.com>` |

### 💌 Answers by Email (Optional, Experimental)

Guests can answer an invitation in their own words, such as "Yes, there will be 3 of us". This is off until you set up a mailbox here **and** the host turns it on for an event.

| Variable | Default | Description |
|----------|---------|-------------|
| `REPLY_ADDRESS` | _(empty)_ | The address that guests answer to, with `{token}` where the secret of each guest goes: `party+{token}@example.com` for a mailbox with plus addresses, or `{token}@reply.example.com` for a domain whose mail all goes to one mailbox. An address without `{token}` works too, but less well: an answer then only finds its guest if the mail program says which mail it answers or quotes it |
| `IMAP_HOST`, `IMAP_USERNAME`, `IMAP_PASSWORD` | _(empty)_ | The mailbox where the answers arrive. Gmail, iCloud and others need an app password. Microsoft 365 and Outlook.com do not work, because they no longer allow passwords for IMAP |
| `IMAP_PORT` | `993` | `993` uses TLS from the start, `143` switches to it. There is no way without TLS |
| `IMAP_FOLDER` | `INBOX` | The folder to read |
| `IMAP_DELETE` | `false` | `true` deletes an answer from the mailbox once it is stored whole. With `false` it stays there until you delete it, also when the guest or the event is deleted on the site |
| `REPLY_CHECK_EVERY` | `1m` | Pause between two looks into the mailbox |
| `REPLY_KEEP_DAYS` | `14` | How long the words of a guest are kept after the answer was dealt with. An answer that waits for the host stays until then, at the longest as long as the event |

Test the mailbox with `docker exec openrsvp openrsvp test-mailbox`. A mailbox of its own is best. In a shared one, other mail is recognized by its headers and left alone; the server never marks anything as read.

**What happens to an answer.** It belongs to the guest whose secret address it was sent to, whoever the sender claims to be. The host sees the guest's own words next to a filled-in RSVP form, and accepts it with one click, corrects it or closes it. **Nothing is entered without the host.**

- What the guest does not plainly say stays empty, such as how many "we" are. The host fills it in
- Only answers to an invitation or a reminder get a suggestion. "No, thanks" to any other email is shown as a message
- The page says so when a suggestion would turn an earlier answer around or change the number of people, when the RSVP was changed after the email was sent, when the email came from another address, and when a part of it is missing or was not opened. The whole email is then in the mailbox, also with `IMAP_DELETE=true`
- Answers that seem to mention an allergy, an illness or a medicine are marked and come first. The mark is a help and can be missing: read what the guests wrote. A diet note is always the guest's own sentence
- A guest gets one short note that the host has the message, and a confirmation with a link once the host has entered an answer. Automatic replies and bounces get nothing

**Who fills in the form.** The built-in reader works without any other service. It knows phrases in English, German, French, Spanish, Italian, Portuguese, Dutch, Polish, Swedish and Turkish, and prefers no suggestion to a wrong one. That shows: of 150 made-up answers in free wording, written after the reader, it filled in 13, 12 of them right, and one yes as a no. It left 137 empty, and 5 of 20 allergies and illnesses had no mark. Answers that say one plain thing, such as "Yes, there will be 3 of us", do much better. Made-up answers show bugs and say little about real guests, so the server counts how often hosts accept a suggestion unchanged or correct it. The admin page shows the counts. They hold no text.

You can add a language model, on your own server or elsewhere. It fills in far more. This is how some did with 100 made-up answers that neither the program nor its prompt was written with (December 2026). In 80 of them the guest says yes, no or maybe:

| Model | Right, of 80 | Wrong, of 100 | Number of people right, of 32 parties of 2 or more | Allergy or illness without a mark, of 20 | Price of 1,000 answers |
|-------|---|---|---|---|---|
| Claude Haiku 5.5 | 76 | 1 | 28 | 0 | $0.45 |
| GPT-5.6 Luna | 78 | 0 | 28 | 1 | $0.45 |
| Gemini 3.5 Flash-Lite | 79 | 1 | 25 | 1 | $0.55 |
| Mistral Small 3.2 (24B), which can run at home | 65 | 0 | 24 | 0 | |
| Ministral 8B, which runs on a small computer | 50 | 0 | 19 | 1 | |

They leave the rest empty. To try yours, see `internal/reply/model_eval_test.go`.

| Variable | Description |
|----------|-------------|
| `REPLY_MODEL_PROVIDER` | `openai` for every service with that API, such as Ollama, llama.cpp or vLLM, or `anthropic` |
| `REPLY_MODEL_URL` | For example `http://ollama:11434/v1`. It must start with `https://`, except on your own network. Not needed for `anthropic` |
| `REPLY_MODEL_NAME` | The name of the model |
| `REPLY_MODEL_KEY` | The API key, if there is one |

The model gets the words of one answer to an invitation or a reminder, the name of that guest, the names in the party and your questions, and nothing about other guests. Each invitation tells the guest that a model reads the answer and where it runs. A model that a guest was not told about does not read their answer, and none reads mail from another address or a mailing list. Links and secret addresses of the guest are taken out before. What it says is a suggestion like any other, and a number counts only if it stands in the answer or the model shows the words for each person. If the model fails, the built-in reader takes over.

### 📱 SMS Providers (Optional)

Set `NOTIFICATION_SMS_PROVIDER` to enable SMS notifications for reminders.

**Twilio** (`NOTIFICATION_SMS_PROVIDER=twilio`):

| Variable | Description |
|----------|-------------|
| `TWILIO_ACCOUNT_SID` | Twilio Account SID (`ACxxxxx`) |
| `TWILIO_AUTH_TOKEN` | Twilio Auth Token |
| `TWILIO_FROM_NUMBER` | Twilio sender phone number (`+15551234567`) |

**Vonage** (`NOTIFICATION_SMS_PROVIDER=vonage`):

| Variable | Description |
|----------|-------------|
| `VONAGE_API_KEY` | Vonage API key |
| `VONAGE_API_SECRET` | Vonage API secret |
| `VONAGE_FROM` | Sender name or number |

**Amazon SNS** (`NOTIFICATION_SMS_PROVIDER=sns`):

| Variable | Description |
|----------|-------------|
| `SNS_SMS_REGION` | AWS region (e.g. `us-east-1`) |
| `SNS_SMS_ACCESS_KEY_ID` | AWS access key ID |
| `SNS_SMS_SECRET_ACCESS_KEY` | AWS secret access key |

## 📡 API

All API endpoints are under `/api/v1`. The server also provides:

- `GET /health` — Health check
- `GET /health/ready` — Readiness check (includes DB connectivity)

### 🔑 Authentication

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/auth/magic-link` | Request magic link |
| POST | `/api/v1/auth/verify` | Verify magic link token |
| GET | `/api/v1/auth/setup` | Whether a new instance waits for the setup code (public) |
| POST | `/api/v1/auth/setup` | First sign-in with the setup code |
| POST | `/api/v1/auth/logout` | Logout |
| GET | `/api/v1/auth/me` | Get current user |
| GET | `/api/v1/auth/me/export` | Export all your data |
| DELETE | `/api/v1/auth/me` | Delete account and all associated data |

### 📅 Events

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/events` | Create event |
| GET | `/api/v1/events` | List your events |
| GET | `/api/v1/events/:id` | Get event |
| PUT | `/api/v1/events/:id` | Update event |
| POST | `/api/v1/events/:id/publish` | Publish event |
| POST | `/api/v1/events/:id/cancel` | Cancel event |
| POST | `/api/v1/events/:id/reopen` | Re-open cancelled event as draft |
| POST | `/api/v1/events/:id/duplicate` | Duplicate event |
| DELETE | `/api/v1/events/:id` | Delete event |

### 📋 RSVPs

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/rsvp/public/:shareToken` | Submit RSVP (public) |
| GET | `/api/v1/rsvp/public/token/:rsvpToken` | Get RSVP (public) |
| PUT | `/api/v1/rsvp/public/token/:rsvpToken` | Update RSVP (public) |
| GET | `/api/v1/rsvp/event/:eventId` | List RSVPs |
| GET | `/api/v1/rsvp/event/:eventId/stats` | RSVP stats |
| GET | `/api/v1/rsvp/event/:eventId/export` | Guest list as CSV. `?status=attending` filters it, `?rows=people` gives one row per person |
| PATCH | `/api/v1/rsvp/event/:eventId/:attendeeId` | Change an RSVP as the host |
| DELETE | `/api/v1/rsvp/event/:eventId/:attendeeId` | Remove attendee |

An RSVP is a party of 1 + `plusOnes` people, of whom `children` are children. When the event has `namedGuestsEnabled`, it can send `people` instead of the two numbers:

```json
{"name": "Anna", "rsvpStatus": "attending", "dietaryNotes": "vegan", "people": [
  {"name": ""},
  {"name": "Tom", "child": true, "dietaryNotes": "nuts", "answers": {"<question id>": "Pasta"}}
]}
```

- The first person is the guest who replies. An empty name means the guest comes; another name is somebody who comes instead. The diet note and the answers of this person are those of the RSVP
- `child` counts only when the event has `childCountEnabled`, and `answers` only for questions with `perPerson`
- When `answers` are sent, for the RSVP or for a person, they must include the required questions, unless the guest declines. A change to an RSVP may leave out what is stored already, and what one of the other people had not answered before
- To change a party, send the whole list, with the `id` of each person who stays. Without `answers`, a person keeps the stored ones
- A client that sends only the numbers still works. When a party shrinks, people without a name leave first, then the last ones

### 🪑 Seating Plan

All for the hosts of the event.

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/seating/event/:eventId` | The plan with its people, and what is not as wished |
| PUT | `/api/v1/seating/event/:eventId` | Save the plan. `version` is the one that was read; `409` means that somebody else saved in between |
| POST | `/api/v1/seating/event/:eventId/suggest` | Places for everybody, without saving them. `"repair": true` moves as few people as possible. `503` means that the planner is busy: try again in a moment |
| GET | `/api/v1/seating/event/:eventId/export` | One row per person as CSV, table by table |

The planner runs on the server and needs no other service. It keeps this order: everybody gets a place, people to keep apart sit apart, no party is divided, who needs a place that is easy to reach gets one, and then the other wishes. It never moves somebody whom the host placed by hand.

### 🥗 Sign-up Lists

Lists of things to bring or tasks to do, each with an optional time on the day of the event and how many are needed. An event has none unless the host adds one. There are never more sign-ups than places: whoever is too late gets `409` with the reason. Only guests who are attending can sign up. Any other reply, and removing the guest, frees their places. Guests see how many places are left, and names only if the event shows its guest list. Notes are for the hosts.

Guests can sign up, change it and withdraw until the event ends, also after the RSVP deadline. The end is the end date or, without one, a day after the start. When the event gets another time of day, the times on its lists move by as much. A time that would end up on another day stays. The answer to `PUT /api/v1/events/:eventId` says so in `movedTasks`: `minutes`, how many times `moved`, and the names to `check`.

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/signup-lists/event/:eventId` | All lists with who took what. Each change below answers with the same |
| POST | `/api/v1/signup-lists/event/:eventId` | Add a list: `title` and `items` with `name`, `needed`, and optional `note`, `startsAt` and `endsAt` as `HH:MM` |
| PUT | `/api/v1/signup-lists/event/:eventId/lists/:listId` | Replace a list. Items keep their `id`, in the order you send them. `version` is the one that was read; `409` means that somebody else saved in between |
| DELETE | `/api/v1/signup-lists/event/:eventId/lists/:listId` | Delete a list with its sign-ups |
| PUT | `/api/v1/signup-lists/event/:eventId/order` | Reorder the lists: `{"lists": [ids]}` |
| PUT, DELETE | `/api/v1/signup-lists/event/:eventId/items/:itemId/guests/:attendeeId` | Sign a guest up with `quantity` and `note`, or take them off. With `"change": true`, `PUT` only changes a sign-up that is still there, and answers `409` otherwise |
| GET | `/api/v1/signup-lists/event/:eventId/export` | One row per sign-up as CSV, and one for each item that is still open |
| PUT, DELETE | `/api/v1/signup-lists/public/:rsvpToken/items/:itemId` | Public. A guest signs up or withdraws, with the same fields. The lists are in `signupLists` of `GET /api/v1/rsvp/public/token/:rsvpToken` |

### 🎨 Invite Cards

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/invite/templates` | List templates |
| GET | `/api/v1/invite/event/:eventId` | Get invite card |
| PUT | `/api/v1/invite/event/:eventId` | Save invite card |
| GET | `/api/v1/invite/event/:eventId/preview` | Preview invite |

### 💬 Messages

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/messages/event/:eventId` | Send message (organizer) |
| GET | `/api/v1/messages/event/:eventId` | List messages (organizer) |
| POST | `/api/v1/messages/attendee/:rsvpToken` | Send message (attendee) |
| GET | `/api/v1/messages/attendee/:rsvpToken` | List messages (attendee) |

### ⏰ Reminders

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/reminders/event/:eventId` | Create reminder |
| GET | `/api/v1/reminders/event/:eventId` | List reminders |
| PUT | `/api/v1/reminders/:reminderId` | Update reminder |
| DELETE | `/api/v1/reminders/:reminderId` | Cancel reminder |

### 📝 Comments / Guestbook

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/comments/public/:shareToken` | List public comments (paginated) |
| POST | `/api/v1/comments/public/:shareToken` | Post comment (requires `X-RSVP-Token` header) |
| DELETE | `/api/v1/comments/public/:commentId` | Delete own comment (requires `X-RSVP-Token`) |
| GET | `/api/v1/comments/event/:eventId` | List all comments (organizer) |
| DELETE | `/api/v1/comments/event/:eventId/:commentId` | Delete any comment (organizer) |

### 💌 Answers by Email

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/replies/event/:eventId` | The answers that wait for the host, each with a suggestion, and the ones that are done |
| POST | `/api/v1/replies/event/:eventId/:replyId/accept` | Enter an answer. The body is the suggestion, changed or not, with `attendeeUpdatedAt` and `mails`, the ids of all emails of the card |
| POST | `/api/v1/replies/event/:eventId/:replyId/dismiss` | Close an answer and enter nothing. The body has `mails` too |

An event has `emailReplies` (`true` or `false`). In a suggestion, `plusOnes` and `children` are `null` when the guest does not say them; to accept it, send numbers.

### 🔗 Webhooks

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/webhooks/event/:eventId` | Create webhook |
| GET | `/api/v1/webhooks/event/:eventId` | List webhooks |
| GET | `/api/v1/webhooks/:webhookId` | Get webhook |
| PUT | `/api/v1/webhooks/:webhookId` | Update webhook |
| DELETE | `/api/v1/webhooks/:webhookId` | Delete webhook |
| POST | `/api/v1/webhooks/:webhookId/rotate-secret` | Rotate signing secret |
| GET | `/api/v1/webhooks/:webhookId/deliveries` | Delivery history |
| POST | `/api/v1/webhooks/:webhookId/test` | Send test webhook |

### 📥 CSV Import

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/rsvp/import/template` | Download CSV template |
| POST | `/api/v1/rsvp/event/:eventId/import/preview` | Preview CSV upload |
| POST | `/api/v1/rsvp/event/:eventId/import` | Execute confirmed import, or add guests by hand with `"source": "manual"` |

### 🔑 Instance Admin

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/admin/stats` | Instance-wide aggregate statistics (admin only) |

### 📊 Email Tracking

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/notifications/track/open/:logId` | Tracking pixel (public) |
| GET | `/api/v1/notifications/event/:eventId/stats` | Email delivery stats (organizer) |
| GET | `/api/v1/notifications/event/:eventId` | Delivery log (organizer) |
| POST | `/api/v1/notifications/webhooks/sendgrid` | Inbound SendGrid delivery events (public) |
| POST | `/api/v1/notifications/webhooks/ses` | Inbound SES delivery events (public) |

Open tracking is gated by `EMAIL_OPEN_TRACKING_ENABLED`. The inbound delivery webhooks record bounces and complaints; provider signature verification is a tracked follow-up (see [Known limitations](#known-limitations)).

**How messages are sent.** Invitations, reminders, confirmations and messages are stored in the database together with the action that causes them, and a background worker sends them. A restart or a crash loses none of them. A temporary failure, such as the daily limit of a mailbox, is retried for up to 3 days. A refused address does not hold up the others, and the event page shows the organizer who did not get an email and why.

Each message goes out once, with one exception that no mail sender can avoid: when the server dies in the moment between the mail server accepting a message and OpenRSVP recording it, the message is sent again. Over SMTP the repeat has the same `Message-ID`. Many mailboxes then show it once, but that depends on the mailbox. SES and SendGrid assign their own ids, so with them a repeat is not marked.

Sign-in links and "find my RSVP" emails are sent directly. If one fails, the person asks for a new one. The sign-in page says so when the email could not be sent.

### ✉️ Unsubscribe

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/unsubscribe?token=…` | Resolve an unsubscribe token (public) |
| POST | `/api/v1/unsubscribe` | Confirm unsubscribe — adds the address to the suppression list (public) |

### 🧭 Setup

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/setup/status` | Whether the instance has been configured (public) |
| GET | `/api/v1/setup/config` | Read non-secret instance settings (admin) |
| POST | `/api/v1/setup/config` | Update non-secret instance settings (admin) |

Non-secret instance settings (instance name, default timezone, allow-signups, support email) are stored in the database and overlaid on the environment config at startup. Secrets remain environment-only.

## 🏠 Self-Hosting Guide

### 🐳 Docker (recommended)

The fastest way to get a production instance running:

```yaml
# docker-compose.yml
services:
  openrsvp:
    image: ghcr.io/yannkr/openrsvp:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:8080" # for the reverse proxy on this server
    environment:
      ENV: production
      BASE_URL: https://rsvp.yourdomain.com
      DB_DSN: /data/openrsvp.db
      UPLOADS_DIR: /data/uploads
      SMTP_HOST: smtp.yourdomain.com
      SMTP_PORT: 587
      SMTP_USERNAME: noreply@yourdomain.com
      SMTP_PASSWORD: yourpassword
      SMTP_FROM: noreply@yourdomain.com
    volumes:
      - openrsvp-data:/data

volumes:
  openrsvp-data:
```

```bash
docker compose up -d
docker compose exec openrsvp openrsvp test-email you@example.com
```

Then set up HTTPS with a [reverse proxy](#reverse-proxy-nginx) and open your site. If something does not work, see [Troubleshooting](#-troubleshooting).

If you already use `./data:/data`, keep it: a new volume starts empty. A folder that Docker creates belongs to root, and OpenRSVP cannot write to it. [Troubleshooting](#-troubleshooting) has the fix.

**Required variables for production:**

| Variable | Why it's required |
|----------|-------------------|
| `ENV=production` | Keeps sign-in links out of the log and sends the session cookie only over HTTPS |
| `BASE_URL` | Used in magic links and invite emails — must be the public HTTPS URL. On `http://`, browsers drop the session cookie and nobody stays signed in |
| `SMTP_*` | Email delivery is required for magic link login |

> **Data persistence:** all state lives under `/data` (SQLite DB + uploads). Mount a volume there — losing it means losing all events and RSVPs.

### Reverse Proxy (Nginx)

```nginx
server {
    listen 443 ssl;
    server_name rsvp.yourdomain.com;

    ssl_certificate /path/to/cert.pem;
    ssl_certificate_key /path/to/key.pem;

    location / {
        proxy_pass http://localhost:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

### 🩺 Troubleshooting

Read the log first: `docker compose logs openrsvp`. The commands below are for Docker Compose. With `docker run`, use `docker exec openrsvp openrsvp …`.

**The sign-in email does not arrive.** Send yourself a test:

```bash
docker compose exec openrsvp openrsvp test-email you@example.com
```

It shows the settings in effect and says what went wrong. Common causes:

| Cause | Fix |
|-------|-----|
| `SMTP_HOST` is `localhost`, which inside a container means the container itself | Set it to the name of your mail server |
| Wrong port | Port 465 uses TLS from the start, port 587 switches to it. Many hosting providers block port 25 |
| Wrong password | Gmail, iCloud and others need an app password. In a compose file, write `$` as `$$` |
| Sender refused | `SMTP_FROM` must be an address that your account may send from |
| The settings have no effect | Changes need `docker compose up -d`. The `docker-compose.yml` of this repository ignores SMTP settings in `.env`: it sends all email to http://localhost:8025 |

**Sign in without email.** This prints a link that works once. It also opens an account if there is none:

```bash
docker compose exec openrsvp openrsvp signin-link you@example.com
```

Only people who can run commands on the server can do this. With `ENV=production`, sign-in links never appear in the log or on a page.

**Setup code.** A new instance shows a code in its log, and the sign-in page asks for it. The person who enters it becomes the admin. It works once and for an hour, then the log shows a new one. This goes on until somebody uses the code or an admin from `ADMIN_EMAILS` signs in. Other people can sign in with a link meanwhile, and that changes nothing. If you did that yourself, stay signed in, open `/auth/login` and enter the code with the same address. An instance that already has accounts, events or settings never shows a code.

**You are signed out right after signing in, or the page says that it was opened over http://.** With `ENV=production`, browsers keep the session cookie only over HTTPS. Set up a [reverse proxy](#reverse-proxy-nginx) with a certificate, set `BASE_URL` to the `https://` address and open the site there. To use OpenRSVP on your own network without HTTPS, set `ALLOW_HTTP=true`.

**The links in emails lead to the wrong address.** Set `BASE_URL` to the address that you type into the browser, with `https://` at the start and the port if there is one.

**The container restarts again and again, and the log says "unable to open database file".** OpenRSVP cannot write to `/data`. This happens with a folder such as `./data:/data`. Give the folder to the user of the container:

```bash
docker compose run --rm --user root --entrypoint chown openrsvp -R openrsvp:openrsvp /data
```

### 💬 Feedback

The in-app feedback button requires at least one delivery channel. **If neither is configured, submissions return 200 OK but are silently discarded** — a warning is logged at startup.

**Option 1 — GitHub Issues (recommended)**

Create a [Personal Access Token](https://github.com/settings/tokens) with `repo` scope (classic) or Issues write permission (fine-grained):

```
FEEDBACK_GITHUB_TOKEN=ghp_xxxxxxxxxxxxxxxxxxxx
FEEDBACK_GITHUB_REPO=yourorg/yourrepo
```

Each submission opens an Issue titled `[Feedback - bug] …` with labels `feedback` and the feedback type.

**Option 2 — Email fallback**

Requires `SMTP_*` (or another email provider) to be configured:

```
FEEDBACK_EMAIL=feedback@yourdomain.com
```

GitHub Issues takes priority if both are set. Email is used as fallback when only `FEEDBACK_EMAIL` is provided.

### 💾 Backups

For SQLite, back up the database file:
```bash
sqlite3 /data/openrsvp.db ".backup /backups/openrsvp-$(date +%Y%m%d).db"
```

For PostgreSQL, use `pg_dump`:
```bash
docker compose exec postgres pg_dump -U openrsvp openrsvp > backup.sql
```

### ⚠️ Known limitations

**Answers by email can be faked by somebody who knows the secret address of a guest.** The address stands in the emails to that guest, so it gets around when the guest forwards one or answers to all. Such a person can also fake the sender. They can then put a false answer in front of the host, but see nothing. If the host accepts it, the guest gets an email with a link to correct it.

**Inbound delivery webhooks are unauthenticated.** The SendGrid/SES delivery webhooks record bounces and complaints but do not yet verify provider signatures. Restrict access at the reverse proxy if you expose them. Signature verification is a tracked follow-up.

### 🔑 Operator note: rotate pre-v1.5.1 Postgres credentials

If you deployed `docker-compose.postgres.yml` **before v1.5.1**, rotate your Postgres password and confirm the Postgres port binds to `127.0.0.1` only. The old file shipped default `openrsvp:openrsvp` credentials and exposed the port on all interfaces; both were fixed in v1.5.1 (credentials now come from `.env`, port bound to localhost).

## 🧰 Tech Stack

| Layer | Technology |
|-------|-----------|
| Backend | Go with chi router |
| Frontend | SvelteKit + Tailwind CSS |
| Database | SQLite or PostgreSQL (both supported, both CI-tested) |
| Auth | Magic links (passwordless) |
| Notifications | SMTP, SendGrid, SES, Twilio, Vonage, SNS |
| Deployment | Docker (multi-stage, single binary) |

## 📝 Changelog

### Unreleased

**Dependencies:**
- AWS SDK for Go 1.51.2 with `config` 1.34.3, `credentials` 1.22.3 and `sns` 1.50.3, `golang.org/x/net` 0.65.0
- `@sveltejs/kit` 3.7.0, `svelte` 5.63.0, `svelte-check` 4.8.2, `vite` 8.4.6, `@sveltejs/vite-plugin-svelte` 7.4.0 and `@sveltejs/adapter-static` 4.0.2. `@sveltejs/adapter-auto` is gone, because nothing used it
- CI uses `golangci-lint` 2.16.0, `govulncheck` 1.11.0, `actions/setup-go` 7.1.0, `actions/setup-node` 7.2.0, `codecov-action` 7.2.0 and `golangci-lint-action` 10.0.0
- `mattn/go-sqlite3` stays at 1.14.52. 1.14.54 has the fixes for the two problems in 1.14.53, but it also moves to SQLite 3.55.0, which came out this month. That change gets a pull request and a test of its own
- TypeScript stays at 6 and the fonts at 5, because their next versions are major ones

### v1.12.0 (2026-12-26)

**Upgrade notes:**
- **Make a backup first.** v1.11.1 does not start with a database that this version has used

**Answers by email (experimental):**
- Guests can answer an invitation or a reminder in their own words, such as "Yes, there will be 3 of us". The host sees what they wrote next to a filled-in answer, and accepts, corrects or closes it. Nothing is entered without the host. This is off until the owner sets up a mailbox (`REPLY_ADDRESS` and `IMAP_*`) and the host turns it on for an event
- What a guest does not plainly say stays empty. Answers that seem to mention an allergy, an illness or a medicine come first. The page warns before an answer turns a yes into a no or changes the number of people
- Clear answers can be accepted one after another, also on a phone. The guest gets a confirmation with a link to change it
- The built-in reader leaves most answers to the host. A language model fills in far more, and the owner can add one, also a local one. Each invitation then tells the guests so
- The words of a guest are erased 14 days after the answer was dealt with, and with the guest, the event or the account. The account export includes them
- The admin page shows how often hosts accept a suggestion unchanged. Only counts are kept
- New command `openrsvp test-mailbox`

### v1.11.1 (2026-12-26)

- Security: the server log no longer contains the keys of invitation and RSVP links. Logs that older versions wrote still have them
- A guest who asks for their RSVP link gets it even when the mail server is busy at that moment. Before, the email could be lost
- The email that says an event will be deleted soon goes out once. Before, every restart of the server sent it again
- Two sign-in requests for a new address at the same moment, for example after a double click, both work
- The emails with the RSVP link and about the deletion now appear in the event's email log. Like the other emails, they have the pixel that shows whether they were opened, unless `EMAIL_OPEN_TRACKING_ENABLED` is `false`

### v1.11.0 (2026-12-25)

**Upgrade notes:**
- **Make a backup first.** v1.10.0 does not start with a database that this version has used

**Sign-up lists:**
- Ask guests what they bring or where they help, such as "Salad, 2" or "Set up, 9 to 10 am, 3 people". Start with a ready-made list for a potluck, a school party or a bake sale and change it. Events without a list look as before
- Guests who are coming sign up on their own page, with a number and a note for the host, and can change it or withdraw until the event ends, also after the RSVP deadline. There are never more sign-ups than places. Somebody with two tasks at the same time gets a friendly note
- When a guest changes the reply to anything but "Attending", is removed or goes on the waitlist, their places are free again
- When you move the event to another time of day, the times on its lists move along. OpenRSVP names those that you have to check yourself
- See who took what and what is still open, sign guests up or take them off, and print the lists or download them as a CSV file
- The reminder email names what the guest signed up for
- Guests see the names of others on a list only if the event shows its guest list. A copy of an event has its lists without the people, and the account export includes them

**Also:**
- The character NUL in a text no longer causes a server error with PostgreSQL. It is taken out
- Security: a request with extra text after its JSON skipped the clean-up that takes HTML out of texts. It is cleaned like any other now

### v1.10.0 (2026-12-25)

**Upgrade notes:**
- **Make a backup first.** v1.9.0 does not start with a database that this version has used
- When a party gets smaller at a full event, the next guests on the waitlist now move up and get an email. Before, this happened only when somebody left
- API clients: a required question also needs an answer when the list of answers is empty. Clients that leave out `answers` work as before

**Who is coming:**
- Count adults and children separately. When you turn this on for an event, guests say how many children they bring, and the guest list, the totals, the CSV file and the email to the host show both numbers. By hindseb (#29, issue #28)
- For weddings and seated dinners, guests can name each person they bring, with a diet or allergy note. Mark a question "for each person", such as the choice of a meal, to ask it for everybody in the party
- See the guest list by party or by person, and download either as a CSV file. The file by party and the email to the host also have the diet notes and the answers of the others in a party
- The account export includes the people in each party and all answers
- The event page shows what each person answered

**Seating planner:**
- Set up tables for a wedding or dinner and drag people to them, with the mouse, by keyboard or on a phone. Ask for an automatic plan that keeps parties together, respects who should sit together or apart, and says which wishes it could not meet
- When guests cancel or join, it suggests the fewest moves and leaves what you placed by hand. Everything can be undone
- Print or download the seating chart, a list by name, place cards and a sheet for the caterer with the diet notes and answers at each table

**Guests:**
- Guests can clear their diet note
- Giving a guest a phone number that another guest already has now says so, instead of a server error
- When a party gets smaller, the next guests on the waitlist move up, as they do when somebody cancels. Nobody moves up by themselves after the event has started
- A required question with checkboxes now needs at least one choice. Guests who cannot come need not answer required questions, and guests who replied before a question was there can still change to "Can't make it"

**First start without email:**
- A new instance shows a setup code in its log. Enter it on the sign-in page and you are the admin, before any mail server works. Instances that already have accounts, events or settings never show one
- `SETUP_CODE` sets that code, for app stores that show a generated password. It needs 20 characters, and the server does not start with one that is easy to guess
- Without `ADMIN_EMAILS`, the person who used the setup code is the admin
- If OpenRSVP cannot write to its data folder, the error now says which user needs access

**Home networks:**
- `ALLOW_HTTP=true` lets people sign in on pages opened over `http://`. It does not apply to the host of an `https://` `BASE_URL`
- On pages opened over `http://`, messages never appeared and "Copy link" failed. Both work now
- An admin who opens the site at an address other than `BASE_URL` sees a warning, because links in emails and previews would lead elsewhere
- Packages for Umbrel, CasaOS, TrueNAS, Unraid, Home Assistant, Runtipi and Coolify are in `deploy/`. They are not in the stores yet

**Also:**
- The settings page always said "Welcome", even after the setup

### v1.9.0 (2026-12-25)

**Upgrade notes:**
- **Make a backup first.** v1.8.6 does not start with a database that this version has used
- The first start erases events that were deleted long ago, as the retention setting promises
- `docker-compose.yml` no longer uses the external network `openrsvp-net`. If your reverse proxy reaches OpenRSVP through that network, add the override that is described at the top of the file
- An unknown command-line argument now stops the program

**Illustrated invitations:**
- 26 drawn designs in 103 color versions, for children's parties, weddings, dinners, seasons and schools. The text on the card is live, and always fits
- Describe the party in a sentence, such as "dinosaur tea party for Maya, turning 5". The invite designer finds fitting designs and suggests the words. This is plain code on your server, without AI and without a request to anyone
- The card opens from an envelope on the first visit. Guests can skip it, and it stays off for people who prefer less motion
- Print a card at 5×7 inches with bleed, crop marks and a QR code that leads to the invitation
- Link previews show the same design
- The 10 classic templates and the events that use them look as before
- Scripts are now compressed, so the invitation page of a classic template loads 200 KB instead of 294 KB. With an illustrated design it loads 290 to 355 KB

**First start and sign-in:**
- `docker compose up` failed on a new machine, because the compose file needed a network that nothing created. It now works, also with PostgreSQL
- The sign-in page asked people to check their email even when no email was sent (#16). It now says that the email failed, and the log names the setting to change, also at startup
- New command `openrsvp test-email <address>` sends a test email and says what went wrong. New command `openrsvp signin-link <address>` prints a sign-in link, for a server without working email. In Docker, run them with `docker exec`
- After a sign-in, a late answer to an earlier request could sign the person out again (#5)
- With `ENV=production`, browsers do not keep a sign-in over `http://`. The site now says so and does not use up the link
- `BASE_URL` may end with a slash

**Guests:**
- Organizers can add guests by hand or from a pasted list, without a CSV file (#13)
- A guest import checks every row on the server, and reports a repeated phone number as a duplicate
- Guests are matched by email in any letter case. An invited `Ana@example.com` was able to reply a second time as `ana@example.com`

**Invitation page:**
- Guests now see the description of the event. Before, no page showed it
- Every invitation card is readable in the light and the dark theme, with any colors or photo (#6). The other parts of the guest pages are too
- Organizers can turn off the emojis and decorations of a card (#6)
- When an event is full, the closed answer is no longer selected
- The event page fits on a phone

**Data safety:**
- An upgrade that was interrupted or failed was skipped at the next start, and tables were missing without an error. Each migration now commits together with its version. A skipped one runs at the next start if that is safe. If not, the server changes nothing, stops and says what to do
- Changing or deleting an event was able to delete an image that a copy of the event still showed
- Deleted events were never erased. They are now, with their files, after the retention period of the event
- Expired sessions and sign-in links are erased every hour. Deleting an account also deletes its images

### v1.8.6 (2026-12-25)

**Security:**
- The build used go1.27.4, which carries six advisories in the standard library that the code reaches (GO-2026-7037, GO-2026-7038, GO-2026-7039, GO-2026-7049, GO-2026-7051 and GO-2026-7052). They let a request use too much memory or CPU, among other things. The toolchain, the Docker build image and the `govulncheck` job now use go1.27.5, and the scan reports no findings that the code reaches

**Reliable sending:**
- Large guest lists lost invitations. At most 100 emails were in progress at once and the rest were dropped, while the import reported every guest as invited. Of 500 guests, as few as 100 got an email. Every message now goes through an outbox in the database, stored in the same transaction as the action that causes it
- A restart lost the messages that were not sent yet, and a reminder that was in progress stayed at `processing` for ever. Sending now continues after a restart. On upgrade, reminders stuck at `processing` and emails stuck at `pending` are set to `failed`, because nothing records which of them already went out
- Emails showed the event time in UTC. They now use the time zone of the event and name it (#26). Thanks to Troy Anderson for the fix (#27)
- Cancelled events still sent reminders. Now they do not, and invitations that still wait are dropped. If you reopen an event, cancellation emails that still wait are dropped too, but some guests may already have one. Reopening an event does not add a second set of reminders
- The reminders 1 week and 3 days before an event now move with its date
- The email about a new RSVP shows the date and time of the event
- A stalled request no longer delays the stop of the server for up to 30 seconds
- The event page shows how many emails are waiting, and lists the addresses that failed with the reason
- The SMTP port 465 did not work and a mail server that did not answer blocked the request. Port 465 now uses TLS from the start, and every step has a time limit. `SMTP_FROM` accepts a name, such as `Party <party@example.com>`
- Emails now have a `Message-ID` and a `List-Unsubscribe` header
- SendGrid bounces were not matched to the email they belong to
- The `rsvp.created` and `event.cancelled` webhooks now fire without an email provider and without the option to notify guests

**Link previews:**
- An invitation link in a messaging app showed the slogan of OpenRSVP. It now shows the name, date and place of the event with a picture of its card. Personal `/r/` links show nothing about the guest. Links to unknown events answer `404`, and invitations ask search engines not to list them

**Upgrade notes:**
- Migration 32 adds the `notification_outbox` table. v1.8.5 does not start with a database that v1.8.6 has used. To go back, restore the backup you made before the upgrade
- New setting `NOTIFICATION_WORKERS` (default `5`)

**Tests:**
- A reminder test used the fixed date 2026-12-25 and failed on every branch once that date was near

**Dependencies:**
- The visual tests and the E2E tests now use `@playwright/test` 1.65.1
- `mattn/go-sqlite3` stays at 1.14.52. The fixes for the two problems in 1.14.53 are on the upstream master branch, but no release has them yet
- These releases are less than three days old and stay at their current versions: the AWS SDK modules, `golang.org/x/net` 0.63.0, `@sveltejs/kit` 3.4.0, `svelte` 5.58.0 and `@sveltejs/adapter-auto` 9.0.0. TypeScript stays at 6

### v1.8.5 (2026-11-15)

**Fixes:**
- The login page that opens from a magic link called the SvelteKit `replaceState()` before the router was ready. On some loads this stopped the page with `Cannot read properties of undefined (reading '$set')`, and the login did not complete. The page now removes the token from the address bar with the browser History API. Thanks to @IanWardell (#8)

### v1.8.4 (2026-11-15)

**Security:**
- The build used go1.27.3, which carries one advisory in the standard library that the code reaches (GO-2026-6859, CVE-2026-97054). An HTTP/1 server that limits the request body with `MaxBytesReader` can stop with a panic when a handler reads the body while it writes the response header. OpenRSVP sets this limit on each request that has a body. The toolchain, the Docker build image and the `govulncheck` job now use go1.27.4, and the scan reports no findings

**Dependencies:**
- The frontend now uses `@sveltejs/kit` 3.2.0, `@sveltejs/adapter-auto` 8.0.1 and `vite` 8.3.8. The AWS SDK modules and `golang.org/x/sys` are at their latest releases
- `mattn/go-sqlite3` stays at 1.14.52. Since 1.14.53, `Close` can wait forever when an SQLite callback calls the connection, and the build fails on some Windows toolchains. No release has the fixes yet
- `@playwright/test` stays at 1.65.0, because 1.65.1 is one day old. TypeScript stays at 6, because SvelteKit 3 and `svelte-check` do not accept TypeScript 7 yet

### v1.8.3 (2026-11-06)

**Security:**
- A public RSVP with the email or phone of an existing guest changed that RSVP and returned its `rsvpToken`. A person who knew the address of a guest was able to change the reply and get the manage link. A repeat RSVP now changes nothing and returns an empty `rsvpToken` with the same `201`. If the request has an email, the server sends the manage link to the stored address. Invitations from the CSV import, organizer messages and reminders now link each guest to the page of their own RSVP (`/r/{token}`). On that page, an imported guest can give the first reply. When the event is full and the waitlist is on, "Attending" puts the guest on the waitlist
- `plusOnes` had no upper limit, so a guest was able to store a value near 2^62. The SQLite `SUM` in the event stats then failed on each call, and the capacity check overflowed. The API now rejects `plusOnes` above 20 on all write paths, also in the CSV import
- The body size limit did not apply to multipart requests, so a client without an account was able to send a body of any size. Multipart bodies now have a 4 MB limit
- API handlers read JSON from a body of any `Content-Type`. A page on a different site was able to post a `text/plain` form to `/api/v1/auth/verify`. This signed the visitor in to the account of the attacker. A `POST`, `PUT`, `PATCH` or `DELETE` request with a body now needs `application/json` or `multipart/form-data`, else the API answers `415`. The provider webhooks are exempt
- `ALLOW_SIGNUPS=false` had no effect, because a magic link request created an organizer for any email. With signups off, a new email that is not in `ADMIN_EMAILS` now gets the usual success message. The server creates no account and sends no email for it. If you set `ALLOW_SIGNUPS=false` and new organizers must still sign up, set it to `true` or add their emails to `ADMIN_EMAILS`. A change in the setup wizard now applies without a restart. The server logs a warning at startup when `ALLOW_SIGNUPS` is false and `ADMIN_EMAILS` is empty
- The webhook address guard did not block carrier-grade NAT, the benchmark range, multicast, `240.0.0.0/4` or the IPv6 forms that contain an IPv4 address (`::a.b.c.d`, `64:ff9b::/96`, `2002::/16`). An organizer was able to use these forms to reach an internal address. The guard now blocks them
- `GET /api/v1/uploads/` returned a list of all uploaded files. The route now serves files only and answers `404` for a directory
- Two verify requests with the same magic link at the same time were able to both get a session. The server now marks the link as used in one conditional update, so only one request gets a session
- `POST /api/v1/auth/verify` returned the session token in the JSON body and also in the `HttpOnly` cookie. A script on the page was able to read the copy in the body. The body no longer contains the token. Bearer authentication still works. If your client read `token` from the body, read the `session` cookie instead
- The CSV export did not defang the question labels in the header row. A label that starts with `=` ran as a formula in a spreadsheet. The header now gets the same defang as the data cells
- The rate limiter used the full IPv6 address as its key. One client usually has a full `/64`, so it was able to use a new address for each request. The key for an IPv6 client is now its `/64` prefix
- The build used go1.27.1, which carries 13 advisories in the standard library that the code reaches. Most of them are in the HTTP/1 and HTTP/2 server and client of `net/http`. Two are in the `html/template` escaper, and the others are in `crypto/x509`, `crypto/tls` and `net/textproto`. The toolchain, the Docker build image and the `govulncheck` job now use go1.27.3, and the scan reports no findings

**Fixes:**
- The setup page sent `snake_case` keys, but the API expects `camelCase` keys. Each save failed with `400`. The page now sends the correct keys, and the signup switch shows the value in effect
- An RSVP with an incorrect answer to a custom question failed, but the server stored the guest first. An update had the same fault. The server now validates the answers before it stores anything. Answer errors now return `400` with the message, not `500`
- A failed waitlist promotion returned the raw error text with `400`, also for database errors. A database error now returns the usual `500` with a reference, and the server writes the error to the log
- Guests from the CSV import get a link to their own RSVP page (`/r/{token}`). That page did not show the invitation design that the organizer saved. The page now shows the saved design above the RSVP controls. An event without a saved design shows the event header as before

**Dependencies:**
- The `go` directive is now 1.26.0, because `golang.org/x/net` v0.61.0 and `golang.org/x/sys` v0.49.0 need it. A build from source now needs Go 1.26 or later. CI tests Go 1.26 and 1.27
- The frontend now uses SvelteKit 3 (`@sveltejs/kit` 3.1.1, `@sveltejs/adapter-static` 4.0.1). The adapter settings moved from `svelte.config.js` into `vite.config.ts`, imports use the `#lib` alias instead of `$lib`, and pages read `page` from `$app/state` instead of `$app/stores`. The `cookie` override is gone, because SvelteKit 3 uses `cookie` 2
- The Docker image builds the frontend with Node.js 26 (`node:26-alpine`), the LTS line since 2026-10-28. The CI frontend job also uses Node.js 26. Node.js 24 can still build the frontend
- `mattn/go-sqlite3` is now 1.14.52, which contains SQLite 3.53.4. It stays at 1.14.52 until 1.14.53 has more use, because 1.14.53 changes how the driver runs queries
- CI passes on the `ubuntu-26.04` runner image, which `ubuntu-latest` now selects. The workflows needed no change for it
- The other Go modules, npm packages, CI tools and actions are at their latest releases. TypeScript stays at 6, because SvelteKit 3 and `svelte-check` do not accept TypeScript 7 yet

### v1.8.2 (2026-08-14)

**Security:**
- The SendGrid and SES delivery webhooks accepted any request. Anyone who knew the URL was able to post a fake bounce or spam complaint. That suppressed the address and dropped every reminder, RSVP confirmation and organizer message to that person. The routes now need the `WEBHOOK_SECRET` value as a `?token=` query parameter, compared in constant time. They answer `404` while the secret is unset, missing or wrong. Set `WEBHOOK_SECRET` to keep your delivery webhooks working
- `TRUSTED_PROXIES` was never compared against the address of the caller. Its presence alone made the server trust the `X-Forwarded-For` header from any client. A client sent a new value on each request and got a new rate limit bucket each time. That defeated the 10/min limit on magic links and the 30/min limit on RSVPs. The server now reads forwarded headers only from an address inside a trusted range. A malformed `TRUSTED_PROXIES` value stops startup instead of turning the protection off without a signal
- The rate limiter had no limit on the number of addresses it tracked. One client can present a new address on each request, so the map grew without a bound. The limiter now holds a fixed maximum and removes one random entry to make room. It never refuses a request because the map is full
- `SanitizeStrict` decoded HTML entities after it stripped tags, so `&lt;script&gt;` became a live `<script>` tag in storage. No page rendered that value as raw HTML, so this was a defense that did not work rather than a live fault. The sanitizer now repeats until the value stops changing. Plain text such as `a < b` keeps its characters
- `.env.example` shipped `ENV=development`. That flag writes the magic link token to the log, removes the `Secure` flag from the session cookie, and lets webhooks reach private addresses. Magic link is the only way to sign in, so read access to the log gave account access. The example file now ships `ENV=production`. The docker compose stack sets `ENV=development` for itself
- The `govulncheck` job used go1.26.5, which carries seven advisories in the standard library. Two of them sit on ordinary request paths. The job now uses go1.26.6 and reports no findings

**Fixes:**
- `docker-compose.yml` pointed `SMTP_HOST` at a `mailpit` service that no compose file defined. Every magic link send failed, so nobody was able to sign in to the stack. The API still answered with the generic message, so only the container log showed the fault. The compose file now defines the service. Its web UI listens on `127.0.0.1:8025` and its SMTP port stays on the compose network

### v1.8.1 (2026-07-26)

**Fixes:**
- Event-series endpoints classified errors the opposite way round to the v1.8.0 bug: `POST /series` reported *every* failure as `400 bad_request`, and the update/stop handlers fell through to the same branch. A database outage was therefore blamed on the caller — and since the handler echoed `err.Error()` verbatim, the raw driver text (`create event series: sql: database is closed`) was returned to the client. Genuine failures now log server-side and return a generic `500 internal_error`; validation still returns 400 with its message, via the same `errcode.ErrValidation` sentinel as the rest of the API

### v1.8.0 (2026-07-26)

**Fixes:**
- **Validation errors no longer return HTTP 500.** Handlers classified errors with hardcoded allowlists of message *prefixes*, so any message not on the list fell through to `500 internal_error` with an unactionable `ERR-XXXXXXXX` reference. In production this blocked real guests from RSVPing: a phone number the E.164 check rejected produced "an internal error occurred" instead of "invalid phone format" (67 occurrences across 18 distinct clients; one event saw 4 submission attempts and 0 successes). Classification now uses an `errcode.ErrValidation` sentinel matched with `errors.Is`, so new validation messages are covered automatically instead of failing open to 500
- The same defect is fixed in the event, comment, and CSV-import handlers. Event creation was the worst affected: the allowlist read `event_date is required` while the service raises `eventDate is required`, so that error — plus over-long title/description/location, invalid `contactRequirement`, `maxCapacity` bounds, an RSVP deadline after the event date, and unparseable dates — all reached organizers as 500s
- Phone numbers are normalized before validation, so `+32 479 12 34 56`, `+1 (415) 555-2671` and `+33.6.12.34.56.78` are accepted and stored as bare E.164. A national number with no country code is still rejected, now with an actionable message
- The invite form's phone placeholder was `+1 (555) 123-4567`, itself invalid under the server's E.164 check — the UI demonstrated a format the API rejects. Replaced with a valid example plus a country-code hint, and the field is normalized client-side

**Tests:**
- Deadline-enforcement fixtures used a hardcoded "future" date that had since passed, failing the suite regardless of code changes; they are now relative to `time.Now()`

### v1.7.0 (2026-06-10)

**Database:**
- PostgreSQL is now functional. A `?` → `$N` placeholder rewriter covers the stores and the transactional (`*sql.Tx`) paths, per-column boolean handling works with `lib/pq`, and a notification timestamp scan fix lands the last edge case
- Migrations split into per-dialect directories (`internal/database/migrations/sqlite`, `internal/database/migrations/postgres`) so CHECK-constraint changes use `ALTER CONSTRAINT` on Postgres
- CI runs the entire test suite against `postgres:16` alongside SQLite

**CI:**
- Re-gate `golangci-lint` and `govulncheck` as blocking. golangci-lint runs on the go1.26-built action (v2.12.2) without panicking, and govulncheck on go1.26.4 clears GO-2026-5037/5039
- Burned down ~176 pre-existing lint findings so the gate is genuine

### v1.6.0 (2026-06-10)

**Security:**
- Pin all GitHub Actions to commit SHAs; add least-privilege `permissions: contents: read` to `ci.yml`
- CSRF: authenticated requests now require a session-bound (HMAC) token, the token cookie is rebound at/after login, and the `/api/v1/auth/` CSRF exclusion is narrowed to the pre-auth magic-link/verify endpoints only, so `PATCH /auth/me` and `POST /auth/logout` are now CSRF-protected
- Webhooks: delivery URLs must be `https://` in production (`http://` allowed only in development)
- Web app: the session token no longer lives in `localStorage`; the SPA authenticates via the existing HttpOnly `session` cookie (Bearer is still accepted server-side for API/CLI clients). The magic-link token is stripped from browser history after use
- Repo hygiene: tooling directories moved into a tracked `.gitignore`, vendored e2e `node_modules` untracked, `.dockerignore` tightened

**Features:**
- Email delivery tracking is now functional. An open-tracking pixel is embedded in HTML emails (gated by `EMAIL_OPEN_TRACKING_ENABLED`), inbound SendGrid/SES delivery webhooks (`POST /api/v1/notifications/webhooks/sendgrid|ses`) record bounces and complaints, and the stats dashboard shows real numbers instead of always-zero. Provider webhook signature verification is a documented follow-up
- Email unsubscribe and suppression list. Reminder and message emails carry an unsubscribe footer, a public token-based unsubscribe page lives at `/unsubscribe`, and suppressed addresses are skipped before sending. Migration 000030
- Account deletion and data export. Organizers can export all their data (`GET /api/v1/auth/me/export`) and permanently delete their account and all associated data (`DELETE /api/v1/auth/me`) from a new Account settings page (`/account`)
- Setup wizard. DB-backed non-secret instance settings (instance name, default timezone, allow-signups, support email) via `/setup`, stored in `instance_config` (migration 000031) and overlaid on the environment config at startup. Secrets remain environment-only
- Guest comment deletion. Guests can delete their own guestbook comments
- Guest feedback. A "Report a problem" widget on public RSVP pages lets guests submit feedback without logging in

**Tests & CI:**
- Large test-coverage increase (overall ~51% to ~61%): webhook dispatcher/HMAC/SSRF, the reminder pipeline plus its double-send lock, all email/SMS providers including SMTP header-injection defense, and an end-to-end server `httptest` suite
- CI gained coverage reporting, a `govulncheck` job, a `golangci-lint` job (plus `.golangci.yml`), and a Go 1.24/1.25 matrix

**Known limitations:**
- PostgreSQL support is experimental and not functional in this release. The stores use `?` SQL placeholders with no rewrite layer (and transactional paths use raw `*sql.Tx`), while `lib/pq` requires `$1, $2, …`, so queries fail under Postgres. SQLite is the supported and tested database; a Postgres compatibility fix is tracked as a follow-up

### v1.5.2 (2026-05-29)

**Dependency upgrades + CVE patches:**
- Bump `golang.org/x/net` v0.40.0 → v0.55.0 (fixes GO-2026-4918: net/http2 infinite loop on bad `SETTINGS_MAX_FRAME_SIZE`) and `golang.org/x/sys` v0.33.0 → v0.45.0
- Add explicit `toolchain go1.26.3` directive to `go.mod` so local builds and CI (not just Docker) compile against the patched std-lib that fixes GO-2026-4980/4982 (html/template XSS escaper bypass), GO-2026-4977/4986 (net/mail quadratic concat), and GO-2026-4971 (net Dial NUL byte). `go` directive bumped 1.23.0 → 1.25.0 (required by upgraded modules)
- Upgrade all remaining Go modules to latest patch/minor: `aws-sdk-go-v2` suite, `go-chi/cors` v1.2.1 → v1.2.2, `golang-migrate/migrate/v4` v4.18.2 → v4.19.1, `lib/pq` v1.10.9 → v1.12.3, `mattn/go-sqlite3` v1.14.24 → v1.14.44, `rs/zerolog` v1.33.0 → v1.35.1, `smithy-go` v1.24.1 → v1.26.0
- Backend `govulncheck` clean: **0 vulnerabilities** (was 6 callable std-lib/x-net vulns)
- Frontend majors: `vite` 7 → 8, `typescript` 5 → 6, `@sveltejs/vite-plugin-svelte` 6 → 7; minors: `@sveltejs/kit` → 2.61.1, `svelte` → 5.55.10, `tailwindcss`/`@tailwindcss/vite` → 4.3.0, `@playwright/test` → 1.60.0, `svelte-check` → 4.4.8
- Add npm `overrides` pinning `cookie` ^0.7.2 (fixes GHSA-pxg6-pf52-xh8x: out-of-bounds chars in cookie name/path/domain; SvelteKit still transitively pins `cookie@^0.6.0`). Frontend `npm audit` clean: **0 vulnerabilities**

**Security hardening:**
- Eliminate modulo bias in base62 token generation for RSVP guest tokens (`internal/rsvp/service.go`) and event share tokens (`internal/event/service.go`) — switch to rejection sampling so all 62 alphabet characters are uniformly distributed (previously the first 8 characters were ~25% more likely)

### v1.5.1

**CVE patches:**
- Bump `github.com/go-chi/chi/v5` v5.2.1 → v5.3.0 (fixes GO-2025-3770: Host header injection → open redirect in `RedirectSlashes`)
- Bump `golang.org/x/net` v0.33.0 → v0.40.0 (fixes GO-2025-3595: html.Tokenizer incorrect input neutralization called via bluemonday)
- Bump Dockerfile base image `golang:1.23-alpine` → `golang:1.26-alpine` to pick up patched std-lib (go1.26.3): html/template XSS escaper bypass (GO-2026-4980), net/mail quadratic concat (GO-2026-4977), net/http2 frame infinite loop (GO-2026-4918)
- Frontend: `npm audit fix` resolved 3 high / 2 moderate / 2 low CVEs in svelte, vite, @sveltejs/kit, devalue, picomatch
- Production `govulncheck` clean: **0 callable vulnerabilities** in the shipped binary
- Fix race condition in `TestExecuteCSVImport_SendInvitations` — switch shared slice to `atomic.Int32` so the asyncNotify goroutines cannot race with the test goroutine

**Security hardening (full audit pass):**
- Fix HTML injection in feedback email body — user-supplied `message` is now HTML-escaped before being embedded in the operator email (`internal/feedback/service.go`)
- Remove hardcoded Postgres credentials from `docker-compose.postgres.yml`; the file now requires `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` from `.env` and binds the Postgres port to `127.0.0.1` only
- Add global `SecurityHeadersMiddleware` — sets `X-Content-Type-Options`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, `Cross-Origin-Opener-Policy: same-origin`, and `Strict-Transport-Security` (HTTPS only) on every response
- Defang CSV formula injection on export — cells starting with `=`, `+`, `-`, `@`, tab, or CR are now prefixed with a single quote so opening the file in Excel/Sheets/Calc cannot execute attacker-supplied formulas (DDE, HYPERLINK exfil)
- Validate invite-card customization server-side — `primaryColor`/`secondaryColor` must match `#hex`, `font` is allowlisted, and `customData.backgroundImage` must be a `/`-relative path or http(s) URL with no CSS-breakout characters; client-side `InviteCardPreview` re-validates the URL as defense-in-depth
- Strengthen image-upload validation — every uploaded image is verified against its format-specific magic bytes (PNG signature, JPEG SOI+EOI markers, RIFF/WEBP), not just `http.DetectContentType`
- Align session cookie `MaxAge` with `cfg.SessionExpiry` so the browser cookie no longer outlives the server-side session
- Add `ReadHeaderTimeout` (5s) and `MaxHeaderBytes` (1MB) to the HTTP server to defeat slowloris
- Defensive CRLF stripping on SMTP `From` / `To` / `Subject` headers

### v1.5.0

**Design System Overhaul:**
- New warm rose (`#E54666`) brand palette replacing indigo, with stone (warm gray) neutrals
- Satoshi (display), Plus Jakarta Sans (body), and Geist Mono (data) fonts — self-hosted, no CDN dependency
- Semantic color tokens via Tailwind CSS v4 `@theme` — change your brand in one file (`app.css`)
- Full dark mode with toggle in navbar, localStorage persistence, and system preference detection
- `bg-surface` token for cards/modals that flips white→dark automatically
- All 17 shared UI components updated to semantic design tokens
- All 19 page files updated with consistent design language
- InviteCardPreview: all 10 invite themes reworked with design system defaults
- Go `EmailColors` struct — email template colors defined once, used across 9 templates
- `/design` route: live component gallery showcasing all variants in light + dark mode
- Playwright visual regression tests for automated screenshot comparison
- Email rendering test framework via mailpit integration
- `DESIGN.md` — documented color system, typography, spacing, motion, and shadows
- Toast system deduplicated (single `Toast.svelte` component)

### v1.4.2

**Features:**
- Add instance admin dashboard with aggregate statistics — total events, guests, organizers, RSVP distribution, notification health, and feature adoption metrics
- Add `ADMIN_EMAILS` env var for instance admin role — comma-separated list of admin email addresses, synced on every page load (no re-login required to grant or revoke)
- Add `RequireAdmin` middleware — admin endpoints return 403 for non-admin users
- Privacy by design: all statistics are aggregate-only (COUNT, AVG, SUM) — no individual user data or PII is ever returned

**Backend:**
- New `internal/stats/` package with model, store, service (5-minute in-memory cache), and handler
- New database migration (000029): adds `is_admin` column to organizers table
- `GET /api/v1/admin/stats` endpoint with auth + admin middleware
- Admin status synced from `ADMIN_EMAILS` on session validation (not just login)

**Frontend:**
- New `/admin` dashboard page with metric cards, bar charts, notification health grid, and feature adoption breakdown
- Conditional "Admin" link in navbar (visible only to admins)
- Admin layout with auth + admin guard (redirects non-admins to /events)

### v1.4.1

**Performance:**
- Prerender landing page — full HTML delivered on first byte instead of blank SPA shell (19KB prerendered vs 1.2KB empty)
- Remove auth-blocking spinner from public pages — landing, invite, and RSVP pages render instantly without waiting for `/auth/me`
- Move auth loading gate to `/events` layout only, where it belongs
- Add gzip compression middleware (level 5) for HTML, CSS, JS, JSON, and SVG responses
- Add `Cache-Control` headers — `immutable` for Vite-hashed assets, `no-cache` for HTML to ensure safe updates
- Add inline critical CSS and fallback meta tags to `app.html` for faster first paint and SEO
- Enable SSR for prerenderable routes; separate SPA fallback (`200.html`) from prerendered `index.html`

### v1.4.0

**Features:**
- Add event guestbook/comments — authenticated attendees can post comments on public event pages with cursor-based pagination, rate limiting (5/hour), bluemonday sanitization, and organizer moderation
- Add webhooks/API events — organizers can register webhook endpoints per event, with HMAC-SHA256 payload signing, SSRF-safe delivery (private IP blocking, no redirects), exponential backoff retries, delivery history, test endpoints, and secret rotation
- Add CSV guest list import — upload CSV files with flexible column aliases (e.g. "full name" → name), preview with validation, duplicate detection, and optional invitation sending. Includes downloadable CSV template
- Add email delivery tracking — tracking pixel for open detection, delivery status progression (unknown → delivered → opened → clicked), bounce/complaint handling, and per-event email statistics dashboard
- Add comments_enabled toggle on events (enabled by default)
- Add import_source field on attendees to track CSV-imported guests

**Frontend:**
- Add guestbook section on public invite page with comment posting and pagination
- Add comments section on organizer event detail page with moderation (delete)
- Add CSV Import page with drag-and-drop upload, preview table, and step-by-step wizard
- Add Webhook management page with create/edit/delete, delivery history, test webhook, and secret rotation
- Add email delivery stats section on organizer event detail page

**Backend:**
- 5 new database migrations (000024–000028): notification tracking columns, event_comments table, comments_enabled column, webhooks + webhook_deliveries tables, attendee import_source column
- Webhook dispatch integrated into RSVP created, event published, and event cancelled callbacks
- Notification service extended with SendResult.MessageID capture for delivery tracking correlation

### v1.3.1

**Fix:**
- Fix timezone handling: event times now use the selected event timezone instead of the browser's local timezone for creation, editing, and display. Previously, entering 11:11 AM for a UTC-7 event from a UTC browser would store/display as 4:11 AM. Added `datetimeLocalToUTC` and `utcToDatetimeLocal` utilities; updated all event date formatting to pass the event timezone to `Intl.DateTimeFormat`.
- Fix Go module path and all GitHub/GHCR references to use `github.com/yannkr/openrsvp`

**CI:**
- Skip CI workflow on tag pushes to avoid double Docker build with the Release workflow

### v1.3.0

**Features:**
- Add event series with recurring event support (daily, weekly, monthly frequencies)
- Add co-host management — invite other organizers to manage your event
- Add waitlist with automatic promotion when spots open up
- Add custom RSVP questions (text, select, checkbox types) with drag-and-drop reordering
- Add co-host email notification when added to an event
- Add event date to organizer RSVP notification email subject for recurring event disambiguation

**Security:**
- Add `X-Content-Type-Options: nosniff`, `Content-Security-Policy`, and `X-Frame-Options` headers on uploaded file serving
- Add email and phone format validation via `security.ValidateEmail` / `security.ValidatePhone`
- Add field length limits: name (200), email (254), phone (20), dietary notes (500), event title (200), description (5,000), location (500), message subject (200), message body (10,000)
- Add message rate limiting: 1 per minute for organizers, 1 per 5 minutes for attendees
- Fix RSVP concurrency: per-event mutex on `RemoveAttendee` and `UpdateAttendeeAsOrganizer` to prevent capacity over-subscription
- Add notification semaphore (cap 100) to bound concurrent notification goroutines
- Add error reference codes (ERR-XXXXXXXX) — 500 responses no longer leak internal error details; codes correlate with server logs
- Add co-host notification throttle (1 per hour per event:email pair) to prevent spam
- Add per-event mutex on co-host add to prevent TOCTOU race on count check
- Add 200ms timing floor on co-host add endpoint to prevent email enumeration via timing side channel
- Add per-IP rate limiter (10/min) on co-host add endpoint
- Make co-host limit configurable via `MAX_COHOSTS_PER_EVENT` env var (default 10)

### v1.2

- Security: `middleware.RealIP` is now conditional on `TRUSTED_PROXIES` — prevents clients from spoofing their IP via `X-Forwarded-For` to bypass rate limiting
- Security: CSRF tokens are now bound to the session cookie via HMAC-SHA256 — a token issued for one session cannot be replayed against another
- Security: CSRF cookie is no longer regenerated on every GET request (only set when absent)
- Security: RSVP lookup now sends a magic link email instead of returning the token directly (prevents email enumeration)
- Fix: dashboard stats (attending, maybe, declined, headcount) now refresh after editing or removing attendees
- Fix: max attendees validation rejects non-numeric input on both create and edit forms
- Fix: rate limiting scoped to API routes only (no longer affects static SPA assets)
- Add: rate limit handling (429) in frontend API client

### v1.1.1

- Add calendar integration (.ics download and Add to Calendar button)
- Add CSV export for guest lists with status filtering
- Add RSVP deadlines with countdown display on invite page
- Add capacity limits with real-time spots-remaining display
- Add feedback follow-up opt-in checkbox and confirmation email
- Show headcount and guest list visibility toggles for events
- Default contact requirement to email-only when creating events
- Use shared email template for magic link sign-in email
- Add production Docker setup guide to self-hosting docs
- Warn at startup when no feedback channel is configured

### v1.1.0

- Default DB_DSN and UPLOADS_DIR to `/data` instead of relative paths

### v1.0.1

- SMS enable/disable controlled by `NOTIFICATION_SMS_PROVIDER` env var; email always required when SMS is off
- Public config endpoint (`GET /api/v1/config`) exposes feature flags to frontend
- Backend rejects phone-only contact requirement and sms contact method when SMS is disabled
- Frontend hides "Phone only" option and enforces email-required on RSVP forms when SMS is off
- Add Amazon SNS as an SMS notification provider
- Fix CORS to restrict allowed origins to configured BASE_URL
- Add request body size limit (1MB) to prevent DoS via large payloads
- Fix path traversal vulnerability in uploads endpoint
- Add event ownership checks on RSVP, message, reminder, and invite endpoints
- Sanitize internal error messages in HTTP responses
- Fix reminder CHECK constraint to allow 'processing' status
- Add unique indexes on attendees(event_id, email) and (event_id, phone)
- Fix warnExpiring to preserve event 'published' status for active RSVPs
- Add panic recovery in scheduler jobs and notification goroutines
- Fix rate limiter to key on IP address (strip port) with periodic cleanup
- Add notification send retry with exponential backoff
- Add CSRF token handling in frontend API client
- Wrap VerifyMagicLink in a database transaction
- Add PostgreSQL connection pool lifetime settings
- Add timeout to GitHub feedback API client
- Validate ENV, PORT, and DEFAULT_RETENTION_DAYS in config loading
- Return error from SNS provider constructor on AWS config failure

### v1.0.0 (2026-02-28)

- Event management: cancel confirmation modal, re-open cancelled events as draft, duplicate events (copies invite card design)
- Confirmation modals for removing attendees and cancelling reminders
- Inline editing for attendees (name, email, phone, status, dietary notes, plus-ones) and reminders
- Configurable RSVP contact requirements (email, phone, both, or either)
- Organizer email notifications on new RSVPs
- Two-way organizer-attendee messaging with email delivery
- Scheduled reminders with automatic defaults on publish (1 week + 3 days before)
- Feedback system with GitHub Issues integration and email fallback
- RSVP confirmation emails to attendees
- Pluggable notification providers: SMTP, SendGrid, SES (email); Twilio, Vonage (SMS)
- Security middleware: rate limiting, honeypot bot protection, CSRF tokens, HTML sanitization
- Data retention policy with warning emails and automatic cleanup
- Invite card designer with 5 templates, custom colors/fonts, background image uploads
- Magic link passwordless authentication
- SQLite (default) and PostgreSQL support
- Single-container Docker deployment with health checks
- Docker one-liner quick start

## 🤝 Contributing

Contributions are welcome! Here's how to get started:

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

## 📄 License

[MIT](LICENSE)
