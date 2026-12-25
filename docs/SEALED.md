# Sealed events

Status: experimental, new in v1.11.0. No outside expert has reviewed this design or its code yet. Do not rely on it where a leak would put somebody in danger.

An ordinary event is readable for the server, because the server sends mail, counts seats and builds lists. In a sealed event the browser locks the private parts first. The server stores them and hands them out, and has no key to open them.

## What it is for

It helps when somebody gets a copy of the data: a stolen database, a lost backup, a log file, a curious look by an operator who is otherwise honest.

It does not help against an operator who sets out to cheat, because the browser gets the page's code from the same server. See "What a dishonest server can still do".

| Locked | Readable for the server |
| --- | --- |
| Place, description, end time | Title, date, time zone, answer deadline, whether it is cancelled |
| Names, answers, number of people, diets, contacts, messages to the host | Which account the event belongs to, and when it will be deleted |
| When a guest's device sent the answer | Number of answers, roughly how often each was changed, and the size of the invitation in steps of 2048 bytes. All answers have the same size |
| The host's private keys | When and from which network address somebody opens the page or answers |

The title and dates are readable because the host's list and the automatic deletion need them. The form says so.

The database holds no time for an answer. The request log of the server does have the time, the address, and the path with the event's ID and the answer's place.

## What a dishonest server can still do

- **Send altered code,** or send the browser on to another page. It can pass on the passphrase, the link or the answer. Nothing in this design notices that. There is no tool yet that compares the code a browser got with a published release. Somebody with the skills can build the release from source and compare the files under `/_app/`.
- **Hold back or delete.** It can withhold an answer, a change, or a newer version of the invitation, and keep what it was told to delete. It can show different guests different versions that the host signed at some time. A browser remembers the number and a digest of what it saw, and warns when the server shows less: for the host the invitation, each answer, deleted answers and the locks, for a guest the invitation and the own answer. A browser that sees the event for the first time, or that has cleared its storage, cannot know. The pages show when the invitation was last changed and when an answer was sent, so that people can compare.
- **Bring back an old passphrase or recovery code** by showing its old lock. Only a browser that saw the newer one warns.
- **See traffic:** times, addresses and counts, as in the table.
- **Read what a guest can read, if it has the link.** The operator may be a guest, or the link may have gone through the server's own mail. They can then read the place and the description and send answers under any name. They cannot read the answers of others, change them, or change the invitation.

Without the host's keys or the link, a server cannot read a locked record, change one, use an old one as a new one, move one to another guest or event, or make one up. Tests do each of these things to a running server (`events.spec.ts` and `hostile.spec.ts` in `web/tests/sealed`).

With unaltered code, no text or address from the server gets into a link, a form that the host signs, or a message on the pages for sealed events. They have a frame of their own for this reason, without the account's address and the notices of the app. The list of all events and the rest of the app do show text from the server, such as titles, and a dishonest one can write something else there. Never enter the passphrase anywhere but on the page of the event.

Other limits:

- Whoever has the invitation link can read the invitation and answer. The service that carries the link sees it.
- Whoever has a guest's own link can read and change that answer. The guest's browser remembers the link until the guest removes it there, or says that it cannot. Nobody can send a lost link again.
- When a browser keeps nothing, for example in a private window, it cannot give the warnings above, and a guest who comes back to the invitation counts as a new one.
- Somebody with the database can try out passphrases. 600,000 rounds slow this down, but a weak passphrase will not hold. The page makes a random one with 63 bits unless the host wants another. That must have four different words of three letters or more, or 12 characters in a script without spaces between words, or 14 mixed characters. Words from the title, about a hundred common words and rows such as `qwerty` or `1234` do not count. This stops the worst choices only: the page cannot know whether the words were chosen at random.
- A changed passphrase or recovery code does not lock older copies of the database. The old one still opens those.
- If a host key gets out, all answers of that event can be read, including those of the past. Each event has its own keys.
- P-256 is not safe against a future quantum computer.
- Malware, browser extensions and people who look over a shoulder see what the browser shows.

## The parts

Everything uses the browser's WebCrypto. The code is in `web/src/lib/sealed/`: `hpke.ts` (one mode of RFC 9180) and `protocol.ts` (everything below). There is no other library for it. WebCrypto exists only on `https://` and on localhost, so over plain `http://` the pages say why they do not work.

`H` is SHA-256, `HKDF(secret, info)` is HKDF-SHA-256 with an empty salt and 32 bytes of output, and `AES` is AES-256-GCM with a random nonce of 96 bits. All binary data is written as base64url without padding.

**Contexts.** Each key and each record is bound to its purpose with a text that starts with `openrsvp-sealed/1/`, followed by the purpose and its parts, joined by `/`. No part can contain a slash. `[details, id]` below stands for `openrsvp-sealed/1/details/<id>`.

**Filling up.** Messages are JSON, filled with spaces: details and vault to a multiple of 2048 bytes, answers and guest copies always to 16,384 bytes, so that a "no" is as long as a party of twenty. The fields have limits, and what is longer is refused with a message before it is sent. Nothing is cut, neither for the guest nor for the host. An answer of the wrong form is reported as one that cannot be opened. The server refuses records of another length.

### Keys of an event

The host's browser makes, for each event:

- an ECDH key pair and an ECDSA key pair, both P-256
- the **link secret**, 32 random bytes
- the **vault key**, 32 random bytes

`keys = 1.<ECDH public key>.<ECDSA public key>` is stored in the open. The event's ID is the first 16 bytes of `H([event] ‖ 0 ‖ keys)`. Browser and server work it out alike, so the server does not choose it. The ID goes into every context, so a record of one event does not open in another.

### Links

| Link | |
| --- | --- |
| Invitation | `/s/<id>#1i.<link secret>` |
| A guest's own | `/s/<id>#1r.<place>.<guest secret>` |

Browsers do not send what follows the `#`. The host's page makes the link from the keys in the vault and takes nothing from the server. Every page compares the keys that the server shows with the ID in its own address, so the server cannot put its own keys in place of the host's.

### Records

| Record | Format | Key | Bound to (additional data) |
| --- | --- | --- | --- |
| `details` | `1.<nonce>.<ciphertext>` | `HKDF(link secret, [details-key, id])` | `[details, id]` |
| `vault`: link secret and private keys | `1.<nonce>.<ciphertext>` | vault key | `[vault, id]` |
| `passphrase_lock`: vault key | `1.<rounds>.<salt>.<nonce>.<ciphertext>` | `PBKDF2-SHA-256(passphrase, salt, rounds)` | `[passphrase-lock, id, rounds]` |
| `recovery_lock`: vault key | `1.<nonce>.<ciphertext>` | `HKDF(recovery code, [recovery-key, id])` | `[recovery-lock, id]` |
| `reply` | `1.<ephemeral key>.<guest's public key>.<ciphertext>` | HPKE | see below |
| `guest_copy` | `1.<nonce>.<ciphertext>` | `HKDF(guest secret, [copy-key, id, place])` | `[copy, id, place, number]` |

**Details** hold a text and an ECDSA signature of the host over `[details-signature, id] ‖ 0 ‖ text`. All guests share the link secret, so without the signature any guest could change the invitation together with the server. The text repeats the title, the dates and the time until deletion, and the pages show those, not the readable ones of the server. It has a revision: the time of signing in milliseconds, or one more than the newest revision that the browser knows. It never comes from the server, and one browser never uses it twice. If the server shows no valid details, or older ones than the host's browser saw, the host gets an empty form. Whether the event is cancelled comes from what the browser saw signed last, or the host has to say it. So the host never signs what only the server says.

**Passphrase.** 600,000 rounds, which OWASP recommends for PBKDF2 with SHA-256. The number is stored, so that a later version can raise it, and fewer rounds are refused. The passphrase is brought into Unicode form NFKC first. The recovery code has 128 random bits, written in Crockford's base 32 with a check of 10 bits. Each of the two opens the vault without the other. They are replaced one at a time, and only if the server still has the lock that the page has read, so an old page cannot bring back an old lock. If the connection breaks meanwhile, the page looks up which lock the server has, and tells the host to keep both secrets until that is known. A passkey as a third way is not there yet.

### An answer

The guest's browser makes a P-256 key pair and a **guest secret** of 32 random bytes. The **place** of the answer is the first 16 bytes of `H([slot, id] ‖ 0 ‖ public key)`. Answers are numbered from 1. A browser uses each number once, also when sending failed, so numbers can be left out.

The answer is locked for the host with HPKE (RFC 9180) in `mode_auth_psk`, with DHKEM(P-256, HKDF-SHA256), HKDF-SHA256 and AES-256-GCM:

- recipient: the host's ECDH key. Sender: the guest's key
- `psk = HKDF(link secret, [reply-psk, id])`, `psk_id = [link, id]`
- `info = [reply, id]`, `aad = [reply, id, place, number]`

The pre-shared key keeps out everybody without the link, including the server, which knows the public keys. The sender's key keeps other guests out: they have the link, but cannot write to this place. The number and the place stop replays and swaps.

The guest cannot open what is locked for the host, so the browser stores a second copy for the guest, with the link secret and the guest's private key in it. That is why the own link works on another device.

To change an answer, the browser shows the server `HKDF(guest secret, [edit-token, id, place])`. The server keeps only its hash, and takes a change only with a higher number. This protects against other visitors. Against the server itself, the locks do.

### The server

`internal/sealed` stores sealed events in two tables of their own. It does not know the packages for ordinary events, so mail, reminders, webhooks, exports, previews and seating plans cannot come across a sealed event. It refuses unknown fields and everything that does not have the form of a locked record, so that a mistake in the browser's code does not end in the database.

The guest's page (`/s/…`) comes with a Content Security Policy that allows only the scripts of the app and only connections to the same server, and without a referrer. The host's pages do not have this policy yet, because they are part of the app for ordinary events.

Guests have no request limit of their own, only the general one of 200 requests a minute for one address. A school or office shares one address. IDs and places are hashes, so there is nothing to guess.

## Left out in this version

Email, text messages, reminders, guest limit, waitlist, own questions, comments, co-hosts, webhooks, calendar files, series, seating plan, invitation designs and link previews. A sealed event cannot be made from an ordinary one, or the other way round.

An event takes at most 1000 answers, because the server cannot tell a real answer from rubbish. Somebody who knows the address of the event, even without what follows the `#`, can use these up. The host sees that they do not open and can delete them all at once.

## Tests

`make build`, then `npm run test:sealed` in `web/`.

- `crypto.spec.ts`: the HPKE code against the test vectors of RFC 9180, both ways. Records of an earlier version that must still open, partly checked with other code. Changed, swapped and replayed records.
- `leaks.spec.ts`: a random word in each private field, then a search for it in the database with its write-ahead log, the uploads, the server's log, each request and answer with headers, the mail and the webhooks: plain, in base64, hex, percent encoding and UTF-16. An ordinary event shows that the search finds them all. For a sealed event it must find none.
- `events.spec.ts`: the whole way through the pages, a second device, the recovery code, and swapped records.
- `hostile.spec.ts`: a server that cheats with the real page code: its own link, title, dates and error messages, old locks, invitations and answers.
- `accidents.spec.ts`: an honest server, with broken connections, a way back, two tabs and long messages.
- `internal/server/sealed_test.go`: who may do what, and what the server refuses.

There is no machine-checked model of the messages. ProVerif is not in the packages of Ubuntu 24.04, where this was made.

## Questions for a reviewer

1. The HPKE code in `hpke.ts`: about 120 lines written for this, because no small library was at hand.
2. One link secret for all guests, used for the details and as the pre-shared key.
3. The host's vault: two independent locks around one key that never changes.
4. Whether the warnings about older and missing records are clear enough to act on.
5. The words on the page where the host chooses, against what the design gives.
