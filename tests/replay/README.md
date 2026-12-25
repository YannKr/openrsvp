# Party replay

Shows what an update changes for people, or that it changes nothing.

    make replay

This invents 300 parties, plays each one against the last release and against your working tree, and compares every API answer, email, calendar file, CSV export and link preview, and the database rows at the end. It needs Go, a C compiler and git, and takes one to two minutes on 4 cores.

- **"no other difference"**: go ahead.
- **A difference you did not expect**: the report shows the smallest party that has it, step by step, and the command to play that party again.
- **A difference you meant**: copy the line from the report into [changes.txt](changes.txt) and write the reason above it. The file is part of the review, and tells what a release does differently. After a release, empty it and name the new release at its top.

Some rules hold in every version: nobody gets a message twice, no guest sees contact data of another, headcounts add up, a full party takes nobody, strangers are refused, and deleting takes everything of a party and nothing else. A rule that both versions break is mentioned, but is no failure.

| Command | Use |
|---|---|
| `make replay-night` | 3,000 parties with other numbers each day, 15 to 25 minutes |
| `go run ./tests/replay -old v1.8.5 -new v1.8.6` | Any two versions: tags, commits or directories |
| `go run ./tests/replay -party .replay/difference-1.json` | One party again |
| `go run ./tests/replay -alone` | Only the rules, without an old version |
| `go run ./tests/replay -postgres 'postgres://user@localhost/db?sslmode=disable'` | On PostgreSQL. Each party gets a schema, which is dropped afterwards |

## How it works

`play/party.go` decides the whole story from the number of the party. `internal/server/replay_test.go` is built into both versions and plays it against the HTTP handler, with a small mail server beside it. The clock is the one of Go's `testing/synctest`: it stands still while the server works and jumps when everything waits, so a month passes at once. It exists only in test programs, and the server has no switch for it.

Ids and tokens are random, so each gets a name such as `‹A.id›` that says where it was first seen. An id in the wrong place still shows. The few things that are left out have a comment: search for `inner`, `unsure`, `boundary` and `inOrder`.

To teach it a new feature, add a case to `happening` or a page to `look` in `play/party.go`. New rules go into `play/rules.go`. What the last release does not have yet cannot be compared: every fourth party is played once more with sign-up lists, only in the new version and only for the rules (`NewWithSignups`).

## What it does not see

The web app in the browser, `main.go` and the settings, SMS, SendGrid and SES, successful webhook deliveries, real crashes and load, and anything no party does.
