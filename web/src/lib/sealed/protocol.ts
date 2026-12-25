// The locks of sealed events. docs/SEALED.md explains the design; change both
// together. Every stored text starts with the version of its format. A new
// format gets a new version, and the old one stays readable here.
import { concat, exportPublicKey, importPublicKey, open, publicKeyLength, seal, utf8, type Bytes } from './hpke.js';

export type { Bytes };

const protocol = 'openrsvp-sealed/1';

/** What OWASP recommends for PBKDF2 with SHA-256. Older locks keep their number. */
export const passphraseRounds = 600_000;

/** The length of each locked answer and of each guest's copy, before the lock. */
export const answerLength = 16_384;

/**
 * A record does not open. "wrong": this key does not fit the record, or the
 * record was changed, which looks the same. "damaged": it has no valid form.
 */
export class SealError extends Error {
	constructor(message: string, readonly kind: 'wrong' | 'damaged' = 'wrong') {
		super(message);
	}
}

export function toBase64(data: Uint8Array): string {
	let text = '';
	for (const byte of data) text += String.fromCharCode(byte);
	return btoa(text).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '');
}

export function fromBase64(text: string): Bytes {
	if (!/^[A-Za-z0-9_-]*$/.test(text)) throw new SealError('not base64url', 'damaged');
	const raw = atob(text.replaceAll('-', '+').replaceAll('_', '/'));
	return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

export const random = (length: number): Bytes => crypto.getRandomValues(new Uint8Array(length));

/**
 * Names what a key or a record is for. No part contains a slash, so two
 * different lists never give the same text.
 */
function context(purpose: string, ...parts: (string | number)[]): Bytes {
	return utf8([protocol, purpose, ...parts].join('/'));
}

async function sha256(data: Bytes): Promise<Bytes> {
	return new Uint8Array(await crypto.subtle.digest('SHA-256', data));
}

/** Derives 32 bytes from a random secret. */
async function derive(secret: Bytes, info: Bytes): Promise<Bytes> {
	const key = await crypto.subtle.importKey('raw', secret, 'HKDF', false, ['deriveBits']);
	return new Uint8Array(await crypto.subtle.deriveBits({ name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(0), info }, key, 256));
}

function split(text: string, parts: number): string[] {
	const [version, ...rest] = String(text).split('.');
	if (version !== '1') throw new SealError('This was made by a newer version of OpenRSVP.', 'damaged');
	if (rest.length !== parts) throw new SealError('damaged record', 'damaged');
	return rest;
}

/** Runs one step of opening a record. Any failure means the same for the caller. */
async function opening<T>(step: () => Promise<T>): Promise<T> {
	try {
		return await step();
	} catch (err) {
		if (err instanceof SealError) throw err;
		throw new SealError('This record was changed or belongs somewhere else.');
	}
}

// AES-256-GCM with a random nonce: "1.<nonce>.<ciphertext>".

async function encrypt(rawKey: Bytes, aad: Bytes, message: Bytes): Promise<string> {
	const key = await crypto.subtle.importKey('raw', rawKey, 'AES-GCM', false, ['encrypt']);
	const iv = random(12);
	const ciphertext = await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: aad }, key, message);
	return `1.${toBase64(iv)}.${toBase64(new Uint8Array(ciphertext))}`;
}

async function decrypt(rawKey: Bytes, aad: Bytes, text: string): Promise<Bytes> {
	const [iv, ciphertext] = split(text, 2).map(fromBase64);
	const key = await crypto.subtle.importKey('raw', rawKey, 'AES-GCM', false, ['decrypt']);
	return new Uint8Array(await crypto.subtle.decrypt({ name: 'AES-GCM', iv, additionalData: aad }, key, ciphertext));
}

/** JSON filled with spaces up to a multiple of a number of bytes. */
function pad(value: unknown, multiple = 2048): Bytes {
	const text = utf8(JSON.stringify(value));
	const out = new Uint8Array(Math.ceil(text.length / multiple) * multiple).fill(0x20);
	out.set(text);
	return out;
}

/** An answer is longer than all answers are made. */
export class TooLongError extends Error {}

/**
 * Every answer gets the same length. The length of a ciphertext is that of its
 * message, and would tell a "no" from a party of ten.
 */
function padAnswer(value: unknown): Bytes {
	const out = pad(value, answerLength);
	if (out.length > answerLength) throw new TooLongError();
	return out;
}

const unpad = (data: Bytes) => JSON.parse(new TextDecoder().decode(data));

// --- The event ---

/** What a guest with the link may read. The host signs it. */
export interface Details {
	/** When the host signed this, in milliseconds, and later than every version before. */
	rev: number;
	title: string;
	eventDate: string;
	endDate: string;
	timezone: string;
	rsvpDeadline: string;
	location: string;
	description: string;
	/** Days after the event until everything is deleted. */
	retentionDays: number;
	cancelled: boolean;
}

/** The public keys of an event. */
export interface EventKeys {
	text: string;
	/** The hash of the keys. It names the event everywhere, also in the links. */
	id: string;
	kem: Bytes;
	verify: CryptoKey;
}

/** What the host holds while the event is open in the browser. */
export interface HostKeys extends EventKeys {
	/** The secret in the invitation link. */
	link: Bytes;
	kemPrivate: CryptoKey;
	sign: CryptoKey;
	/** Opens the vault. The passphrase and the recovery code each lock it. */
	vaultKey: Bytes;
}

/** Reads the public keys, and checks that they are those of the event with this ID. */
export async function readKeys(text: string, expected: string): Promise<EventKeys> {
	const event = await parseKeys(text);
	if (event.id !== expected) throw new SealError('This server showed other keys than the host of this event has.');
	return event;
}

function parseKeys(text: string): Promise<EventKeys> {
	return opening(async () => {
		const [kem, sign] = split(text, 2).map(fromBase64);
		await importPublicKey(kem);
		const verify = await crypto.subtle.importKey('raw', sign, { name: 'ECDSA', namedCurve: 'P-256' }, true, ['verify']);
		const id = toBase64((await sha256(concat(context('event'), new Uint8Array([0]), utf8(text)))).slice(0, 16));
		return { text, id, kem, verify };
	});
}

/** Makes the keys of a new event, and the vault that keeps the private ones. */
export async function newEvent(): Promise<{ keys: HostKeys; vault: string }> {
	const kem = await crypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, true, ['deriveBits']);
	const sign = await crypto.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign', 'verify']);
	const verify = new Uint8Array(await crypto.subtle.exportKey('raw', sign.publicKey));
	const event = await parseKeys(`1.${toBase64(await exportPublicKey(kem.publicKey))}.${toBase64(verify)}`);
	const link = random(32);
	const vaultKey = random(32);
	const secrets = {
		link: toBase64(link),
		kem: await crypto.subtle.exportKey('jwk', kem.privateKey),
		sign: await crypto.subtle.exportKey('jwk', sign.privateKey)
	};
	return {
		keys: { ...event, link, vaultKey, kemPrivate: kem.privateKey, sign: sign.privateKey },
		vault: await encrypt(vaultKey, context('vault', event.id), pad(secrets))
	};
}

async function openVault(event: EventKeys, vaultKey: Bytes, vault: string): Promise<HostKeys> {
	const secrets = await decrypt(vaultKey, context('vault', event.id), vault).then(unpad, () => {
		throw new VaultError();
	});
	return {
		...event,
		vaultKey,
		link: fromBase64(secrets.link),
		kemPrivate: await crypto.subtle.importKey('jwk', secrets.kem, { name: 'ECDH', namedCurve: 'P-256' }, false, ['deriveBits']),
		sign: await crypto.subtle.importKey('jwk', secrets.sign, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['sign'])
	};
}

/** The lock opened, but what it protects did not: the server's copy was changed. */
export class VaultError extends SealError {
	constructor() {
		super('The vault was changed.', 'damaged');
	}
}

const detailsKey = (link: Bytes, eventId: string) => derive(link, context('details-key', eventId));

/** Appends the text to the context, for the signature. */
const signed = (eventId: string, text: string) => concat(context('details-signature', eventId), new Uint8Array([0]), utf8(text));

/**
 * Signs and locks the details. Without the signature, any guest could change
 * them together with the server, because all guests have the same link.
 */
export async function sealDetails(keys: HostKeys, details: Details): Promise<string> {
	const text = JSON.stringify(details);
	const signature = await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, keys.sign, signed(keys.id, text));
	const box = pad({ text, signature: toBase64(new Uint8Array(signature)) });
	return encrypt(await detailsKey(keys.link, keys.id), context('details', keys.id), box);
}

export function openDetails(event: EventKeys, link: Bytes, box: string): Promise<Details> {
	return opening(async () => {
		const { text, signature } = unpad(await decrypt(await detailsKey(link, event.id), context('details', event.id), box));
		const good = await crypto.subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, event.verify, fromBase64(signature), signed(event.id, text));
		if (!good) throw new SealError('These details are not from the host.');
		return JSON.parse(text) as Details;
	});
}

// --- The host's two ways in ---

async function passphraseKey(passphrase: string, salt: Bytes, rounds: number): Promise<Bytes> {
	// The same words typed on another keyboard must give the same bytes.
	const text = utf8(passphrase.normalize('NFKC').trim());
	const key = await crypto.subtle.importKey('raw', text, 'PBKDF2', false, ['deriveBits']);
	return new Uint8Array(await crypto.subtle.deriveBits({ name: 'PBKDF2', hash: 'SHA-256', salt, iterations: rounds }, key, 256));
}

/** "1.<rounds>.<salt>.<nonce>.<ciphertext>" */
export async function lockWithPassphrase(keys: HostKeys, passphrase: string): Promise<string> {
	const salt = random(16);
	const kek = await passphraseKey(passphrase, salt, passphraseRounds);
	const box = await encrypt(kek, context('passphrase-lock', keys.id, passphraseRounds), keys.vaultKey);
	return `1.${passphraseRounds}.${toBase64(salt)}.${box.slice(2)}`;
}

export function openWithPassphrase(event: EventKeys, passphrase: string, lock: string, vault: string): Promise<HostKeys> {
	return opening(async () => {
		const [rounds, salt, iv, ciphertext] = split(lock, 4);
		const n = Number(rounds);
		if (!Number.isInteger(n) || n < 600_000 || n > 20_000_000) throw new SealError('damaged record', 'damaged');
		const kek = await passphraseKey(passphrase, fromBase64(salt), n);
		return openVault(event, await decrypt(kek, context('passphrase-lock', event.id, n), `1.${iv}.${ciphertext}`), vault);
	});
}

const recoveryKey = (code: Bytes, eventId: string) => derive(code, context('recovery-key', eventId));

/** Makes a new recovery code. The code before it no longer opens the event. */
export async function lockWithNewCode(keys: HostKeys): Promise<{ code: string; lock: string }> {
	const code = random(16);
	const lock = await encrypt(await recoveryKey(code, keys.id), context('recovery-lock', keys.id), keys.vaultKey);
	return { code: await formatCode(code), lock };
}

export async function openWithCode(event: EventKeys, code: string, lock: string, vault: string): Promise<HostKeys> {
	const secret = await parseCode(code);
	return opening(async () =>
		openVault(event, await decrypt(await recoveryKey(secret, event.id), context('recovery-lock', event.id), lock), vault)
	);
}

// The digits and letters of Crockford's base 32, without I, L, O and U.
const digits = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';

/** 128 bits as 26 characters, and two more that show a typing mistake. */
export async function formatCode(code: Bytes): Promise<string> {
	const check = await sha256(concat(context('recovery-code'), code));
	const bits = [...code].map((b) => b.toString(2).padStart(8, '0')).join('') + '00';
	const all = bits + (check[0] * 256 + check[1]).toString(2).padStart(16, '0').slice(0, 10);
	return all.replace(/.{5}/g, (five) => digits[parseInt(five, 2)]).replace(/.{4}(?=.)/g, '$&-');
}

export async function parseCode(text: string): Promise<Bytes> {
	const plain = text.toUpperCase().replace(/[^0-9A-Z]/g, '').replaceAll('O', '0').replace(/[IL]/g, '1');
	const wrong = new SealError('This is not a complete recovery code. Please check it for typing mistakes.', 'damaged');
	if (plain.length !== 28 || [...plain].some((c) => !digits.includes(c))) throw wrong;
	const bits = [...plain].map((c) => digits.indexOf(c).toString(2).padStart(5, '0')).join('');
	const code = Uint8Array.from({ length: 16 }, (_, i) => parseInt(bits.slice(i * 8, i * 8 + 8), 2));
	if ((await formatCode(code)).replaceAll('-', '') !== plain) throw wrong;
	return code;
}

/** Ten random syllables, 63 bits: short enough to write down and to type. */
export function suggestPassphrase(): string {
	const consonants = 'bdfghjklmnprstvz';
	const vowels = 'aeiou';
	let out = '';
	while (out.length < 24) {
		const [byte] = random(1);
		// 240 bytes for 80 syllables, so that all are equally likely.
		if (byte >= 240) continue;
		if (out.length % 5 === 4) out += '-';
		out += consonants[byte % 16] + vowels[Math.floor(byte / 16) % 5];
	}
	return out;
}

/** Says what is wrong with a passphrase, or nothing. */
export function passphraseProblem(passphrase: string, title: string): string {
	const text = passphrase.normalize('NFKC').trim();
	const words = (s: string) => new Set(s.normalize('NFKC').toLowerCase().match(/\p{L}{3,}/gu) ?? []);
	const own = words(text);
	// Everybody can read the title, so its words do not count.
	for (const word of words(title)) own.delete(word);
	if (own.size < 4) return 'Please use at least four different words, chosen at random and not from the title.';
	if (text.length < 16) return 'Please use longer words.';
	return '';
}

// --- The links ---

// The event's ID in the path is the hash of its keys, so that a link needs
// nothing from the server and names the keys that belong to it.

/** The invitation: "/s/<event>#1i.<link secret>". */
export function invitationPath(eventId: string, link: Bytes): string {
	return `/s/${eventId}#1i.${toBase64(link)}`;
}

/** The link of one guest to their own answer: "/s/<event>#1r.<place>.<guest secret>". */
export function ownPath(eventId: string, own: OwnLink): string {
	return `/s/${eventId}#1r.${own.slot}.${toBase64(own.secret)}`;
}

export interface OwnLink {
	slot: string;
	secret: Bytes;
}

export type Fragment = { kind: 'invitation'; link: Bytes } | ({ kind: 'own' } & OwnLink);

/** Reads what follows the # of a link, or returns undefined if part of it is missing. */
export function parseFragment(hash: string): Fragment | undefined {
	const [kind, ...parts] = hash.replace(/^#/, '').split('.');
	try {
		const [first, second] = parts.map(fromBase64);
		if (kind === '1i' && parts.length === 1 && first.length === 32) return { kind: 'invitation', link: first };
		if (kind === '1r' && parts.length === 2 && first.length === 16 && second.length === 32) return { kind: 'own', slot: parts[0], secret: second };
	} catch {
		// Not base64url.
	}
	return undefined;
}

// --- The answers ---

export interface Person {
	name: string;
	child: boolean;
	dietaryNotes: string;
}

export interface Reply {
	name: string;
	status: 'attending' | 'maybe' | 'declined';
	/** Everybody who comes. The first is the guest, unless a name says otherwise. */
	people: Person[];
	contact: string;
	note: string;
	/** When the guest's device sent it. */
	sentAt: string;
}

/** What a guest's browser holds to answer and to change the answer. */
export interface GuestKeys extends OwnLink {
	event: EventKeys;
	/** The secret of the invitation link. */
	link: Bytes;
	pair: CryptoKeyPair;
	/** The highest number that this guest has given to an answer. */
	seq: number;
}

/** What goes to the server. It can read the numbers and the token only. */
export interface SealedReply {
	seq: number;
	reply: string;
	copy: string;
	editToken: string;
}

const importPair = async (jwk: JsonWebKey): Promise<CryptoKeyPair> => ({
	privateKey: await crypto.subtle.importKey('jwk', jwk, { name: 'ECDH', namedCurve: 'P-256' }, true, ['deriveBits']),
	publicKey: await crypto.subtle.importKey('jwk', { kty: jwk.kty, crv: jwk.crv, x: jwk.x, y: jwk.y }, { name: 'ECDH', namedCurve: 'P-256' }, true, [])
});

/** The place of an answer is the hash of the guest's key, so nobody else can take it over. */
async function slotOf(eventId: string, publicKey: Bytes): Promise<string> {
	return toBase64((await sha256(concat(context('slot', eventId), new Uint8Array([0]), publicKey))).slice(0, 16));
}

const channel = async (event: EventKeys, link: Bytes, slot: string, seq: number) => ({
	info: context('reply', event.id),
	// Who does not have the link, such as the server, cannot make up an answer.
	psk: await derive(link, context('reply-psk', event.id)),
	pskId: context('link', event.id),
	aad: context('reply', event.id, slot, seq)
});

export async function newGuest(event: EventKeys, link: Bytes): Promise<GuestKeys> {
	const pair = await crypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, true, ['deriveBits']);
	return { event, link, pair, secret: random(32), slot: await slotOf(event.id, await exportPublicKey(pair.publicKey)), seq: 0 };
}

/**
 * Locks an answer twice: "1.<ephemeral key>.<guest's key>.<ciphertext>" for the
 * host, and a copy that only the guest's own link opens, to change it later.
 */
export async function sealReply(guest: GuestKeys, reply: Reply): Promise<SealedReply> {
	const { event, link, pair, slot, secret } = guest;
	const seq = guest.seq + 1;
	const { enc, ciphertext } = await seal(await importPublicKey(event.kem), pair, await channel(event, link, slot, seq), padAnswer(reply));
	const copy = { link: toBase64(link), key: await crypto.subtle.exportKey('jwk', pair.privateKey), reply };
	return {
		seq,
		reply: `1.${toBase64(enc)}.${toBase64(await exportPublicKey(pair.publicKey))}.${toBase64(ciphertext)}`,
		copy: await encrypt(await derive(secret, context('copy-key', event.id, slot)), context('copy', event.id, slot, seq), padAnswer(copy)),
		editToken: toBase64(await derive(secret, context('edit-token', event.id, slot)))
	};
}

/** Opens a guest's own copy with their own link. */
export function openCopy(event: EventKeys, own: OwnLink, seq: number, copy: string): Promise<{ guest: GuestKeys; reply: Reply }> {
	return opening(async () => {
		const key = await derive(own.secret, context('copy-key', event.id, own.slot));
		const data = unpad(await decrypt(key, context('copy', event.id, own.slot, seq), copy));
		const guest = { event, link: fromBase64(data.link), pair: await importPair(data.key), slot: own.slot, secret: own.secret, seq };
		return { guest, reply: cleanReply(data.reply) };
	});
}

/** Opens an answer for the host. */
export function openReply(keys: HostKeys, slot: string, seq: number, text: string): Promise<Reply> {
	return opening(async () => {
		const [enc, sender, ciphertext] = split(text, 3).map(fromBase64);
		if (sender.length !== publicKeyLength || (await slotOf(keys.id, sender)) !== slot) throw new SealError('This answer is in the wrong place.');
		const recipient = { privateKey: keys.kemPrivate, publicKey: keys.kem };
		return cleanReply(unpad(await open(recipient, sender, await channel(keys, keys.link, slot, seq), enc, ciphertext)));
	});
}

/** Anybody with the link can send anything as an answer, so nothing is taken for granted. */
function cleanReply(value: unknown): Reply {
	const text = (v: unknown, max: number) => (typeof v === 'string' ? v.slice(0, max) : '');
	const raw = (value ?? {}) as Record<string, unknown>;
	const status = raw.status === 'attending' || raw.status === 'maybe' ? raw.status : 'declined';
	const people = Array.isArray(raw.people) ? raw.people : [];
	return {
		name: text(raw.name, 200),
		status,
		people: status === 'declined' ? [] : (people.length ? people : [{}]).slice(0, 21).map((p) => ({
			name: text(p?.name, 200),
			child: p?.child === true,
			dietaryNotes: text(p?.dietaryNotes, 500)
		})),
		contact: text(raw.contact, 200),
		note: text(raw.note, 1000),
		sentAt: text(raw.sentAt, 40)
	};
}
