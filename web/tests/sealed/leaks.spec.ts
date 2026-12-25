import { test, expect } from '@playwright/test';
import { writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { Instance } from './instance.js';
import { answerParty, createParty, fillAnswer, openElsewhere } from './pages.js';
import { forms, search, summary, word, type Source } from './scan.js';

// Each private field gets a word that exists nowhere else. The test then looks
// for these words in everything the server stored, logged, sent or received.

test('the search finds every form of a word', () => {
	for (const marker of [word(), word()]) {
		const text = `before ${marker} after`;
		const samples: Record<string, Buffer> = {
			plain: Buffer.from(text.toUpperCase()),
			base64: Buffer.from(Buffer.from(text).toString('base64')),
			'base64 in mail': Buffer.from(Buffer.from('x'.repeat(50) + text).toString('base64').replace(/.{76}/g, '$&\r\n')),
			'quoted-printable': Buffer.from(text.slice(0, 15) + '=\r\n' + text.slice(15)),
			base64url: Buffer.from(Buffer.from('??' + text).toString('base64url')),
			hex: Buffer.from(Buffer.from(text).toString('hex')),
			percent: Buffer.from(Buffer.from(text).toString('hex').replace(/../g, '%$&')),
			'utf-16': Buffer.from(text, 'utf16le'),
			'utf-16 in base64': Buffer.from(Buffer.from('a' + text, 'utf16le').toString('base64')),
			'other utf-16': Buffer.from('a' + text, 'utf16le').swap16()
		};
		for (const [name, data] of Object.entries(samples)) {
			const source: Source = { kind: 'sample', name, data };
			expect(search([source], { m: marker }).length, name).toBeGreaterThan(0);
			expect(search([source], { m: word() }), name).toEqual([]);
		}
		expect(new Set(forms(marker).map((f) => f.name)).size).toBeGreaterThan(9);
	}
});

test('an ordinary event: the search finds every private word', async () => {
	const server = await Instance.start();
	try {
		const m = {
			place: word(), description: word(), question: word(),
			guest: word(), email: word(), diet: word(), answer: word(),
			companion: word(), companionDiet: word(), message: word(), comment: word(), changedName: word()
		};
		const session = await server.signIn('host@example.com');
		const event = await server.api<{ id: string; shareToken: string }>('POST', '/events', {
			title: 'Ordinary party', eventDate: '2031-06-14T13:00:00Z', timezone: 'Europe/Brussels',
			location: `${m.place} Lane`, description: `Hello ${m.description}`, namedGuestsEnabled: true
		}, session);
		const question = await server.api<{ id: string }>('POST', `/events/${event.id}/questions`, { label: m.question, type: 'text' }, session);
		await server.api('POST', `/webhooks/event/${event.id}`, { url: 'https://hooks.example.com/x', eventTypes: ['rsvp.created'] }, session);
		await server.api('POST', `/events/${event.id}/publish`, undefined, session);

		const reply = await server.api<{ rsvpToken: string }>('POST', `/rsvp/public/${event.shareToken}`, {
			name: m.guest, email: `${m.email}@example.com`, rsvpStatus: 'attending', dietaryNotes: m.diet,
			people: [{ name: '' }, { name: m.companion, dietaryNotes: m.companionDiet, child: true }],
			answers: { [question.id]: m.answer }
		});
		await server.api('PUT', `/rsvp/public/token/${reply.rsvpToken}`, { name: m.changedName });
		await server.api('POST', `/messages/attendee/${reply.rsvpToken}`, { subject: 'Hi', body: m.message });
		await server.api('POST', `/comments/public/${event.shareToken}`, { body: m.comment }, undefined, { 'X-RSVP-Token': reply.rsvpToken });
		await server.api('GET', `/rsvp/event/${event.id}`, undefined, session);
		await server.until(() => server.mail.length > 10);
		await server.until(() => server.sql('SELECT 1 FROM webhook_deliveries').length);

		// The log and the uploads hold no private words of a normal visit, so these
		// two put one there, to see that the search reads them.
		await fetch(`${server.url}/${m.place}`);
		writeFileSync(join(server.dir, 'uploads', 'photo.jpg'), Buffer.from(m.place, 'utf16le'));

		const hits = search(server.sources(), m);
		console.log('ordinary event:', hits.length, 'hits', summary(hits));
		for (const marker of Object.keys(m)) expect(hits.some((h) => h.marker === marker), marker).toBe(true);
		for (const kind of ['database', 'uploads', 'log', 'traffic', 'mail', 'webhooks']) {
			expect(hits.some((h) => h.kind === kind), kind).toBe(true);
		}
		expect(hits.some((h) => h.name.endsWith('-wal')), 'the write-ahead log').toBe(true);
	} finally {
		await server.stop();
		server.remove();
	}
});

test('a sealed event: the search finds none', async ({ browser }) => {
	const server = await Instance.start();
	try {
		const title = word();
		// Everything around a private word is common, so that only the word is searched for.
		const words = (text: string) => `violet kettle ladder ${text}`;
		const m = {
			place: word(), description: word(), passphrase: word(),
			guest: word(), contact: word(), diet: word(), note: word(), companion: word(), companionDiet: word(), changedNote: word(),
			second: word(), secondNote: word(),
			newPlace: word(), newDescription: word(), newPassphrase: word(), thirdPassphrase: word()
		};
		const host = await createParty(browser, server, { title, place: `${m.place} Lane`, description: `Hello ${m.description}`, passphrase: words(m.passphrase) });
		// Every request that leaves a browser goes through the recording proxy.
		const elsewhere: string[] = [];
		const watch = (page: typeof host.page) => page.context().on('request', (r) => !r.url().startsWith(server.url) && !/^(data|blob):/.test(r.url()) && elsewhere.push(r.url()));
		watch(host.page);

		// A guest answers with everything, then changes it on another device.
		const guest = await answerParty(browser, host.link, {
			name: m.guest, diet: m.diet, contact: `${m.contact}@example.com`, note: m.note,
			companion: { name: m.companion, diet: m.companionDiet, child: true }
		});
		watch(guest.page);
		const other = await (await browser.newContext()).newPage();
		watch(other);
		await other.goto(guest.own);
		await other.getByRole('button', { name: 'Change my answer' }).click();
		await expect(other.getByLabel('Your Name')).toHaveValue(m.guest);
		await fillAnswer(other, { name: m.guest, status: 'Maybe', note: m.changedNote });
		await other.getByRole('button', { name: 'Send the change' }).click();
		await expect(other.getByText('Your answer is on its way')).toBeVisible();
		await answerParty(browser, host.link, { name: m.second, status: "Can't make it", note: m.secondNote });

		// The host reads, edits, and changes both locks.
		await host.page.getByRole('button', { name: 'Check again' }).click();
		await expect(host.page.getByText(m.changedNote)).toBeVisible();
		await expect(host.page.getByText(m.secondNote)).toBeVisible();
		await host.page.getByRole('button', { name: 'Edit' }).click();
		await host.page.getByLabel('Location').fill(m.newPlace);
		await host.page.getByLabel('Description').fill(m.newDescription);
		await host.page.getByRole('button', { name: 'Save' }).click();
		await expect(host.page.getByText(m.newPlace)).toBeVisible();
		await host.page.getByRole('button', { name: 'Change passphrase' }).click();
		await host.page.getByRole('button', { name: 'Choose my own' }).click();
		await host.page.locator('#input-passphrase').fill(words(m.newPassphrase));
		await host.page.getByLabel('Repeat the passphrase').fill(words(m.newPassphrase));
		await host.page.getByRole('button', { name: 'Save' }).click();
		await expect(host.page.getByText('Passphrase changed')).toBeVisible();
		await host.page.getByRole('button', { name: 'New recovery code' }).click();
		const newCode = (await host.page.getByTestId('recovery-code').innerText()).trim();
		await host.page.getByLabel('Type the last four').fill(newCode.slice(-4));
		await host.page.getByRole('button', { name: 'Use this code' }).click();
		await expect(host.page.getByText('The new code works')).toBeVisible();

		// Another device: a wrong passphrase, the code, and a third passphrase.
		const device = await openElsewhere(browser, server, host.id);
		watch(device);
		await device.getByLabel('Passphrase').fill(words(m.passphrase));
		await device.getByRole('button', { name: 'Open' }).click();
		await expect(device.getByText('does not open this event')).toBeVisible();
		await device.getByRole('button', { name: 'I forgot the passphrase' }).click();
		await device.getByLabel('Recovery code').fill(newCode);
		await device.getByRole('button', { name: 'Open' }).click();
		await device.getByRole('button', { name: 'Choose my own' }).click();
		await device.locator('#input-passphrase').fill(words(m.thirdPassphrase));
		await device.getByLabel('Repeat the passphrase').fill(words(m.thirdPassphrase));
		await device.getByRole('button', { name: 'Save' }).click();
		await expect(device.getByText(m.changedNote)).toBeVisible();

		// The keys count as private words too: all that is in a link or on the
		// recovery sheet, in the forms that a leak would have.
		const secrets = Object.fromEntries(
			[host.link, guest.own].flatMap((link, i) => link.split('#')[1].split('.').slice(1).map((part, j) => [`link ${i} part ${j}`, part] as const))
		);
		// The place of an answer is known to the server.
		delete secrets['link 1 part 0'];
		const all = { ...m, ...secrets, code: host.code, newCode, plainCode: host.code.replaceAll('-', ''), plainNewCode: newCode.replaceAll('-', '') };

		// While the server runs, and again after it has stopped and tidied its files.
		for (const when of ['running', 'stopped']) {
			if (when === 'stopped') await server.stop();
			const sources = server.sources();
			const hits = search(sources, all);
			const readable = search(sources, { title });
			console.log(`sealed event, ${when}:`, hits.length, 'hits for', Object.keys(all).length, 'private words in', sources.length, 'sources;', readable.length, 'for the readable title', summary(readable));
			expect(hits).toEqual([]);
			// The title is readable, which shows that the search looked at the right places.
			for (const kind of ['database', 'traffic']) expect(readable.some((h) => h.kind === kind), kind).toBe(true);
			if (when === 'running') expect(sources.some((s) => s.name.endsWith('-wal'))).toBe(true);
		}
		// Raw secrets, too, in case something stores the bytes and not the text.
		for (const text of Object.values(secrets)) {
			const raw = Buffer.from(text, 'base64url');
			for (const { name, data } of server.sources()) {
				expect(data.includes(raw) || data.includes(raw.toString('hex')), name).toBe(false);
			}
		}
		expect(elsewhere).toEqual([]);
		// The only mail is the one to sign in.
		expect(server.mail.filter((part) => part.length > 200).every((part) => part.includes('Sign'))).toBe(true);
		expect(server.sql('SELECT 1 FROM webhook_deliveries')).toEqual([]);
	} finally {
		await server.stop();
		server.remove();
	}
});
