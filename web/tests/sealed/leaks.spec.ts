import { test, expect } from '@playwright/test';
import { writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { Instance } from './instance.js';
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
