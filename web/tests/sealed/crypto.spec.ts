import { test, expect } from '@playwright/test';
import { createDecipheriv, createHash, hkdfSync, pbkdf2Sync } from 'node:crypto';
import { open, seal, type Bytes } from '../../src/lib/sealed/hpke.js';
import {
	answerLength, formatCode, fromBase64, invitationPath, lockWithNewCode, lockWithPassphrase, newEvent, newGuest, openCopy,
	openDetails, openReply, openWithCode, openWithPassphrase, ownPath, parseCode, parseFragment, passphraseProblem,
	passphraseRounds, readKeys, sealDetails, sealReply, SealError, suggestPassphrase, toBase64, TooLongError, VaultError, type Details, type Reply
} from '../../src/lib/sealed/protocol.js';
import { openAll } from '../../src/lib/sealed/answers.js';
import fixture from './fixture.json' with { type: 'json' };

const hex = (text: string): Bytes => Uint8Array.from(text.match(/../g) ?? [], (b) => parseInt(b, 16));
const toHex = (data: Uint8Array) => Buffer.from(data).toString('hex');

const details: Details = {
	rev: 1, title: 'Party', eventDate: '2031-06-14T13:00:00Z', endDate: '', timezone: 'Europe/Brussels', rsvpDeadline: '',
	location: '12 Garden Lane', description: 'Bring a towel', retentionDays: 30, cancelled: false
};
const reply: Reply = {
	name: 'Zoë', status: 'attending', people: [{ name: '', child: false, dietaryNotes: 'nuts' }, { name: 'Max', child: true, dietaryNotes: '' }],
	contact: 'zoe@example.com', note: 'See you', sentAt: '2031-06-01T10:00:00.000Z'
};

/** What follows the # of a path. */
const fragment = (path: string) => parseFragment(path.split('#')[1]);

/** Changes one character in the middle of each part of a stored text, one at a time. */
function tampered(text: string): string[] {
	return text.split('.').map((part, i, all) => {
		const at = Math.floor(part.length / 2);
		const other = part[at] === 'A' ? 'B' : 'A';
		return all.with(i, part.slice(0, at) + other + part.slice(at + 1)).join('.');
	});
}

async function party() {
	const { keys, vault } = await newEvent();
	const guest = await newGuest(keys, keys.link);
	return { keys, vault, guest, sent: await sealReply(guest, reply) };
}

test.describe('HPKE', () => {
	// mode_auth_psk, DHKEM(P-256, HKDF-SHA256), HKDF-SHA256, AES-256-GCM, first
	// message, from the test vectors that belong to RFC 9180:
	// https://github.com/cfrg/draft-irtf-cfrg-hpke/blob/master/test-vectors.json
	const v = {
		info: '4f6465206f6e2061204772656369616e2055726e',
		skR: '711abbbfd2c99aca70eb0f4f057c8bc1d32dfe09409a2d28a8d74da3b85e604d',
		skS: '81dd6b76fe0fdd5871f75ac19c5008f12d6e6963645c02dda572f402d036135c',
		skE: 'd593197688dc6d7b5c898368edaf017d625b2099ea76d685303a460a0409e793',
		psk: '0247fd33b913760fa1fa51e1892d9f307fbe65eb171e8132c2af18555a738b82',
		pskId: '456e6e796e20447572696e206172616e204d6f726961',
		pkR: '0436d96b06fc928e8ccebcaf62291265a2fab8c9a0bc27414fcf86ddd8fc47286caabe02a1fe4a9881984ab1abc8475cc5008fddec1eea72082d4854f190982f6f',
		pkS: '048387ea40e9944a81e20ae3b8efe7abb3f5b89b1560179f55a8ea40b56a0341c9ef414590f4f9bf1f33a21d6f860c4d428ec2e6309f8bf1ee1816bb5746391491',
		enc: '04060c9ead3a3787e8e84cfe055a5211c11fc228e661aee80dbe9b0daa76f3915e2a8084284618ff1c18b0cd4af90a6a2f901a09df7b1ba88957b4101c9391607c',
		aad: '436f756e742d30',
		ct: '9b575da82843bf4561f9ba910e533d6991705e4abda231f62b6a3659ce2cdce44fc1240271727a58edc27f4c8d',
		pt: '4265617574792069732074727574682c20747275746820626561757479'
	};
	const curve = { name: 'ECDH', namedCurve: 'P-256' };

	async function pair(secret: string, publicKey: string): Promise<CryptoKeyPair> {
		const [d, x, y] = [secret, publicKey.slice(2, 66), publicKey.slice(66)].map((h) => toBase64(hex(h)));
		return {
			privateKey: await crypto.subtle.importKey('jwk', { kty: 'EC', crv: 'P-256', d, x, y }, curve, false, ['deriveBits']),
			publicKey: await crypto.subtle.importKey('raw', hex(publicKey), curve, true, [])
		};
	}
	const channel = { info: hex(v.info), psk: hex(v.psk), pskId: hex(v.pskId), aad: hex(v.aad) };

	test('locks as the test vector says', async () => {
		const recipient = await pair(v.skR, v.pkR);
		const out = await seal(recipient.publicKey, await pair(v.skS, v.pkS), channel, hex(v.pt), await pair(v.skE, v.enc));
		expect(toHex(out.enc)).toBe(v.enc);
		expect(toHex(out.ciphertext)).toBe(v.ct);
	});

	test('opens the test vector, and nothing that differs from it', async () => {
		const recipient = { privateKey: (await pair(v.skR, v.pkR)).privateKey, publicKey: hex(v.pkR) };
		expect(toHex(await open(recipient, hex(v.pkS), channel, hex(v.enc), hex(v.ct)))).toBe(v.pt);
		for (const part of ['info', 'psk', 'pskId', 'aad'] as const) {
			const other = { ...channel, [part]: hex('00' + toHex(channel[part])) };
			await expect(open(recipient, hex(v.pkS), other, hex(v.enc), hex(v.ct)), part).rejects.toThrow();
		}
		await expect(open(recipient, hex(v.pkR), channel, hex(v.enc), hex(v.ct)), 'another sender').rejects.toThrow();
		await expect(open(recipient, hex(v.pkS), channel, hex(v.pkS), hex(v.ct)), 'another ephemeral key').rejects.toThrow();
		await expect(open(recipient, hex(v.pkS), channel, hex(v.enc.slice(0, -2) + '00'), hex(v.ct)), 'no point of the curve').rejects.toThrow();
	});
});

test.describe('records made by an earlier version', () => {
	// fixture.json was written once and must stay as it is: if this fails, hosts
	// can no longer open the events they have.
	test('still open', async () => {
		const event = await readKeys(fixture.keys, fixture.id);
		const host = await openWithPassphrase(event, fixture.passphrase, fixture.passphraseLock, fixture.vault);
		expect(await openWithCode(event, fixture.code, fixture.recoveryLock, fixture.vault)).toMatchObject({ id: host.id, vaultKey: host.vaultKey });

		const invitation = fragment(fixture.invitation)!;
		if (invitation.kind !== 'invitation') throw new Error('wrong link');
		expect(await openDetails(event, invitation.link, fixture.details)).toEqual(details);

		const own = fragment(fixture.own)!;
		if (own.kind !== 'own') throw new Error('wrong link');
		expect(await openReply(host, own.slot, 1, fixture.sent.reply)).toEqual(reply);
		expect((await openCopy(event, own, 1, fixture.sent.copy)).reply).toEqual(reply);
	});

	test('are what docs/SEALED.md says, checked with other code', async () => {
		const id = createHash('sha256').update(`openrsvp-sealed/1/event\0${fixture.keys}`).digest().subarray(0, 16).toString('base64url');
		expect(id).toBe(fixture.id);
		expect(fixture.invitation.startsWith(`/s/${id}#1i.`)).toBe(true);
		const [, rounds, salt, iv, box] = fixture.passphraseLock.split('.');
		const raw = (text: string) => Buffer.from(text, 'base64url');
		const decrypt = (key: Buffer, nonce: string, data: string, aad: string) => {
			const d = createDecipheriv('aes-256-gcm', key, raw(nonce)).setAAD(Buffer.from(aad)).setAuthTag(raw(data).subarray(-16));
			return Buffer.concat([d.update(raw(data).subarray(0, -16)), d.final()]);
		};
		const kek = pbkdf2Sync(fixture.passphrase, raw(salt), Number(rounds), 32, 'sha256');
		const vaultKey = decrypt(kek, iv, box, `openrsvp-sealed/1/passphrase-lock/${id}/600000`);
		const [, vaultIv, vault] = fixture.vault.split('.');
		const { link } = JSON.parse(decrypt(vaultKey, vaultIv, vault, `openrsvp-sealed/1/vault/${id}`).toString());
		expect(fixture.invitation).toContain(link);

		const key = Buffer.from(hkdfSync('sha256', raw(link), '', `openrsvp-sealed/1/details-key/${id}`, 32));
		const [, detailsIv, sealed] = fixture.details.split('.');
		expect(decrypt(key, detailsIv, sealed, `openrsvp-sealed/1/details/${id}`).toString()).toContain('12 Garden Lane');
	});
});

test.describe('the host', () => {
	test('opens the event with the passphrase or the recovery code, and with nothing else', async () => {
		const { keys, vault, guest, sent } = await party();
		const event = await readKeys(keys.text, keys.id);
		const lock = await lockWithPassphrase(keys, 'violet kettle seven stairs');
		const { code, lock: recovery } = await lockWithNewCode(keys);
		expect(lock).toMatch(new RegExp(`^1\\.${passphraseRounds}\\.`));

		for (const host of [
			await openWithPassphrase(event, '  violet kettle seven stairs ', lock, vault),
			await openWithCode(event, code.toLowerCase().replaceAll('-', ' ').replaceAll('0', 'o'), recovery, vault)
		]) {
			expect(await openReply(host, guest.slot, 1, sent.reply)).toEqual(reply);
			expect(await openDetails(event, host.link, await sealDetails(host, details))).toEqual(details);
			expect(host.link).toEqual(keys.link);
		}

		await expect(openWithPassphrase(event, 'violet kettle seven Stairs', lock, vault)).rejects.toThrow(SealError);
		await expect(openWithCode(event, await formatCode(new Uint8Array(16)), recovery, vault)).rejects.toThrow(SealError);
		// The locks of another event, a weaker number of rounds, and a changed vault.
		const other = await party();
		await expect(openWithPassphrase(other.keys, 'violet kettle seven stairs', lock, vault)).rejects.toThrow(SealError);
		await expect(openWithPassphrase(event, 'violet kettle seven stairs', lock, other.vault)).rejects.toThrow(VaultError);
		await expect(openWithPassphrase(event, 'violet kettle seven stairs', lock.replace('600000', '1'), vault)).rejects.toThrow('damaged');
		for (const bad of tampered(vault)) await expect(openWithCode(event, code, recovery, bad)).rejects.toThrow(SealError);
		for (const bad of tampered(recovery)) await expect(openWithCode(event, code, bad, vault)).rejects.toThrow(SealError);
	});

	test('gets a new recovery code, and the old one stops working', async () => {
		const { keys, vault } = await party();
		const [first, second] = [await lockWithNewCode(keys), await lockWithNewCode(keys)];
		await openWithCode(keys, second.code, second.lock, vault);
		await expect(openWithCode(keys, first.code, second.lock, vault)).rejects.toThrow(SealError);
	});

	test('hears about a typing mistake in the recovery code', async () => {
		const code = await formatCode(hex('000102030405060708090a0b0c0d0e0f'));
		expect(code).toMatch(/^([0-9A-HJKMNP-TV-Z]{4}-){6}[0-9A-HJKMNP-TV-Z]{4}$/);
		expect(toHex(await parseCode(code))).toBe('000102030405060708090a0b0c0d0e0f');
		await expect(parseCode(code.slice(0, -1))).rejects.toThrow('typing');
		await expect(parseCode(code.replace('1', '2'))).rejects.toThrow('typing');
	});

	test('cannot use a common passphrase', () => {
		for (const bad of [
			'', 'short', 'password1234', 'summer2026!!', 'geburtstag2026', 'aaaaaaaaaaaaaaaa', 'password password password password', 'iloveyou iloveyou 12345678',
			'the cat and dog', 'violet kettle seven', 'one two three four', 'happy birthday dear anna', 'qwerty password letmein dragon', 'correct horse battery staple',
			'Password1234!Password', 'Summer2026!!Summer', 'abcdefghijklmnop1234', 'Qwertyuiop1234567890!', 'ああああああああああああああ', 'violet violet violet violet', "Mia's birthday party with friends"
		]) {
			expect(passphraseProblem(bad, "Mia's birthday party"), bad).not.toBe('');
		}
		for (const good of ['violet kettle under stairs', 'Lampe-Wolke-Gabel-Ufer', 'чайник облако вилка берег', 'x7$Kq9!vR2mZ-4tB&nW8', '私の秘密の合言葉は紫の猫です二十三', 'stone phone wonder ladder']) expect(passphraseProblem(good, 'Party'), good).toBe('');
		const [a, b] = [suggestPassphrase(), suggestPassphrase()];
		expect(a).toMatch(/^([bdfghjklmnprstvz][aeiou]){2}(-([bdfghjklmnprstvz][aeiou]){2}){4}$/);
		expect(a).not.toBe(b);
	});
});

test.describe('the details', () => {
	test('refuse changes, other events, and guests who sign as the host', async () => {
		const [a, b] = [await party(), await party()];
		const box = await sealDetails(a.keys, details);
		for (const bad of tampered(box)) await expect(openDetails(a.keys, a.keys.link, bad)).rejects.toThrow(SealError);
		await expect(openDetails(b.keys, a.keys.link, box)).rejects.toThrow(SealError);
		await expect(openDetails(a.keys, b.keys.link, box)).rejects.toThrow(SealError);
		// A guest knows the link, but has no key of the host.
		const forged = await sealDetails({ ...a.keys, sign: b.keys.sign }, { ...details, location: 'elsewhere' });
		await expect(openDetails(a.keys, a.keys.link, forged)).rejects.toThrow('not from the host');
	});

	test('need the keys that the address names', async () => {
		const [a, b] = [await party(), await party()];
		expect((await readKeys(a.keys.text, a.keys.id)).id).toBe(a.keys.id);
		await expect(readKeys(b.keys.text, a.keys.id)).rejects.toThrow('other keys');
		expect(invitationPath(a.keys.id, a.keys.link)).toMatch(/^\/s\/[\w-]{22}#1i\.[\w-]{43}$/);
	});
});

test.describe('an answer', () => {
	test('opens for the host and for the guest, who can change it', async () => {
		const { keys, guest, sent } = await party();
		expect(await openReply(keys, guest.slot, sent.seq, sent.reply)).toEqual(reply);

		const own = fragment(ownPath(keys.id, guest))!;
		if (own.kind !== 'own') throw new Error('wrong link');
		const again = await openCopy(await readKeys(keys.text, keys.id), own, sent.seq, sent.copy);
		expect(again.reply).toEqual(reply);
		const second = await sealReply(again.guest, { ...reply, status: 'declined', people: [] });
		expect(second).toMatchObject({ seq: 2, editToken: sent.editToken });
		expect(await openReply(keys, guest.slot, 2, second.reply)).toMatchObject({ name: 'Zoë', status: 'declined', people: [] });
	});

	test('refuses changes, another number, another place and another event', async () => {
		const [a, b] = [await party(), await party()];
		const { slot } = a.guest;
		for (const bad of tampered(a.sent.reply)) await expect(openReply(a.keys, slot, 1, bad)).rejects.toThrow(SealError);
		for (const bad of tampered(a.sent.copy)) await expect(openCopy(a.keys, a.guest, 1, bad)).rejects.toThrow(SealError);
		await expect(openReply(a.keys, slot, 2, a.sent.reply), 'replayed as newer').rejects.toThrow(SealError);
		await expect(openReply(b.keys, slot, 1, a.sent.reply), 'in another event').rejects.toThrow(SealError);
		const second = await newGuest(a.keys, a.keys.link);
		const theirs = await sealReply(second, reply);
		await expect(openReply(a.keys, slot, 1, theirs.reply), 'swapped with another guest').rejects.toThrow('wrong place');
		await expect(openCopy(a.keys, a.guest, 1, theirs.copy), 'the copy of another guest').rejects.toThrow(SealError);
		await expect(openReply(a.keys, slot, 1, a.sent.copy), 'the copy in place of the answer').rejects.toThrow(SealError);
	});

	test('cannot come from a server that lacks the link, or from one guest for another', async () => {
		const { keys, guest } = await party();
		// The server knows the public keys, but not the secret in the link.
		const invented = await newGuest(keys, new Uint8Array(32));
		await expect(openReply(keys, invented.slot, 1, (await sealReply(invented, reply)).reply)).rejects.toThrow(SealError);
		// Another guest has the link, and still no key for this place.
		const other = await newGuest(keys, keys.link);
		const forged = await sealReply({ ...other, slot: guest.slot }, reply);
		await expect(openReply(keys, guest.slot, 1, forged.reply)).rejects.toThrow('wrong place');
		const [version, enc, , ciphertext] = forged.reply.split('.');
		const [, , sender] = (await sealReply(guest, reply)).reply.split('.');
		await expect(openReply(keys, guest.slot, 1, [version, enc, sender, ciphertext].join('.'))).rejects.toThrow(SealError);
	});

	test('has one length, whatever it says', async () => {
		const { guest, sent } = await party();
		const bytes = (text: string) => fromBase64(text.split('.').at(-1)!).length;
		const diet = 'Allergic to peanuts and tree nuts, carries an EpiPen; no dairy, no eggs. Vegetarian, may have fish.';
		for (const size of [0, 1, 6, 10, 21]) {
			const people = Array.from({ length: size }, () => ({ name: 'अनन्या शर्मा', child: false, dietaryNotes: diet }));
			const one = await sealReply(guest, { ...reply, status: size ? 'attending' : 'declined', people, note: size ? 'x'.repeat(1000) : '' });
			expect([bytes(one.reply), bytes(one.copy)], `${size} people`).toEqual([answerLength + 16, answerLength + 16]);
			expect(one.reply.length).toBe(sent.reply.length);
		}
		const people = Array.from({ length: 21 }, () => ({ name: 'x'.repeat(200), child: false, dietaryNotes: 'x'.repeat(500) }));
		await expect(sealReply(guest, { ...reply, people, note: 'x'.repeat(3000) })).rejects.toThrow(TooLongError);
	});

	test('is refused as a whole when its form is wrong, and never cut', async () => {
		const { keys, guest } = await party();
		const read = async (r: Reply) => openReply(keys, guest.slot, 1, (await sealReply(guest, r)).reply);
		const long = { ...reply, name: 'n'.repeat(900), note: 'x'.repeat(5000) + ' nuts', contact: 'c'.repeat(900) };
		expect(await read(long)).toEqual(long);
		for (const odd of [
			null, 'text', { ...reply, name: { a: 1 } }, { ...reply, status: 'king' }, { ...reply, people: [null] }, { ...reply, people: [] },
			{ ...reply, people: 5 }, { ...reply, note: undefined }, { ...reply, people: [{ name: 'x', child: false, dietaryNotes: 7 }] }
		]) {
			await expect(read(odd as unknown as Reply), JSON.stringify(odd)).rejects.toThrow(SealError);
		}
	});
});

test('the host sees each answer once, and hears what is older, gone or back', async () => {
	const { keys, guest, sent } = await party();
	const stored = (r: typeof sent) => ({ slot: guest.slot, seq: r.seq, reply: r.reply });
	const [one, two, fork] = [sent, await sealReply({ ...guest, seq: 1 }, { ...reply, name: 'Two' }), await sealReply({ ...guest, seq: 1 }, { ...reply, name: 'Fork' })].map(stored);
	const none = { answers: {}, deleted: {} };
	const first = await openAll(keys, [one, two, one, { ...one, seq: '1' as unknown as number }, { slot: 'x', seq: 1, reply: 'x' }], none);
	expect(first.answers.map((a) => [a.open.name, a.older])).toEqual([['Two', false]]);
	expect(first).toMatchObject({ unreadable: ['x'], missing: 0, returned: [] });

	const before = { answers: first.seen, deleted: {} };
	expect((await openAll(keys, [two], before)).answers[0].older).toBe(false);
	expect((await openAll(keys, [one], before)).answers[0].older).toBe(true);
	expect((await openAll(keys, [fork], before)).answers[0].older, 'another answer with the same number').toBe(true);
	expect((await openAll(keys, [one], before)).seen).toEqual(first.seen);
	expect(await openAll(keys, [], before)).toMatchObject({ missing: 1, answers: [] });

	const deleted = { answers: {}, deleted: { [guest.slot]: 1 } };
	expect(await openAll(keys, [one], deleted)).toMatchObject({ answers: [], returned: [{ slot: guest.slot }] });
	expect((await openAll(keys, [two], deleted)).answers, 'the guest answered again').toHaveLength(1);
});

test('a link with a missing part is no link', () => {
	const good = `1i.${'A'.repeat(43)}`;
	expect(parseFragment('#' + good)).toMatchObject({ kind: 'invitation' });
	for (const bad of ['', '#', good.slice(0, -1), good + '.x', '2i' + good.slice(2), good.replace('A', '*'), '1r.a.b']) {
		expect(parseFragment(bad), bad).toBeUndefined();
	}
	expect(() => fromBase64('a+b')).toThrow(SealError);
});
