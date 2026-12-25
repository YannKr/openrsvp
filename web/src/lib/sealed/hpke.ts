// HPKE (RFC 9180), only what sealed events need: one message for each setup, in
// mode_auth_psk, with DHKEM(P-256, HKDF-SHA256), HKDF-SHA256 and AES-256-GCM.
// The names follow the RFC. All arithmetic is done by the browser's WebCrypto;
// tests/sealed/crypto.spec.ts checks this file with the vectors of the RFC's
// authors.

export type Bytes = Uint8Array<ArrayBuffer>;

export function concat(...parts: Uint8Array[]): Bytes {
	const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
	let at = 0;
	for (const part of parts) {
		out.set(part, at);
		at += part.length;
	}
	return out;
}

export const utf8 = (text: string): Bytes => new TextEncoder().encode(text) as Bytes;

const none = new Uint8Array(0);
const version = utf8('HPKE-v1');
const kemSuite = concat(utf8('KEM'), new Uint8Array([0, 0x10]));
const suite = concat(utf8('HPKE'), new Uint8Array([0, 0x10, 0, 1, 0, 2]));
const modeAuthPsk = new Uint8Array([3]);

/** The length of an uncompressed P-256 point. */
export const publicKeyLength = 65;

async function hmac(key: Bytes, data: Bytes): Promise<Bytes> {
	// HMAC fills a short key with zeros, so this is the same as an empty key,
	// which WebCrypto refuses.
	const raw = key.length ? key : new Uint8Array(32);
	const k = await crypto.subtle.importKey('raw', raw, { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
	return new Uint8Array(await crypto.subtle.sign('HMAC', k, data));
}

function labeledExtract(suiteId: Bytes, salt: Bytes, label: string, ikm: Bytes): Promise<Bytes> {
	return hmac(salt, concat(version, suiteId, utf8(label), ikm));
}

/** HKDF-Expand for at most 32 bytes, which is one block. */
async function labeledExpand(suiteId: Bytes, prk: Bytes, label: string, info: Bytes, length: number): Promise<Bytes> {
	const labeled = concat(new Uint8Array([0, length]), version, suiteId, utf8(label), info);
	return (await hmac(prk, concat(labeled, new Uint8Array([1])))).slice(0, length);
}

export function importPublicKey(raw: Bytes): Promise<CryptoKey> {
	if (raw.length !== publicKeyLength) throw new Error('not a P-256 public key');
	return crypto.subtle.importKey('raw', raw, { name: 'ECDH', namedCurve: 'P-256' }, true, []);
}

export async function exportPublicKey(key: CryptoKey): Promise<Bytes> {
	return new Uint8Array(await crypto.subtle.exportKey('raw', key));
}

async function dh(privateKey: CryptoKey, publicKey: CryptoKey): Promise<Bytes> {
	return new Uint8Array(await crypto.subtle.deriveBits({ name: 'ECDH', public: publicKey }, privateKey, 256));
}

/** ExtractAndExpand and KeySchedule of the RFC, for one message. */
async function schedule(secrets: Bytes, kemContext: Bytes, info: Bytes, psk: Bytes, pskId: Bytes) {
	const eaePrk = await labeledExtract(kemSuite, none, 'eae_prk', secrets);
	const sharedSecret = await labeledExpand(kemSuite, eaePrk, 'shared_secret', kemContext, 32);

	const context = concat(
		modeAuthPsk,
		await labeledExtract(suite, none, 'psk_id_hash', pskId),
		await labeledExtract(suite, none, 'info_hash', info)
	);
	const secret = await labeledExtract(suite, sharedSecret, 'secret', psk);
	const key = await labeledExpand(suite, secret, 'key', context, 32);
	const nonce = await labeledExpand(suite, secret, 'base_nonce', context, 12);
	return { key: await crypto.subtle.importKey('raw', key, 'AES-GCM', false, ['encrypt', 'decrypt']), nonce };
}

export interface Channel {
	/** Binds the message to its purpose. */
	info: Bytes;
	/** A secret that sender and recipient share, with at least 32 random bytes. */
	psk: Bytes;
	pskId: Bytes;
	/** What else must be the same on both sides. */
	aad: Bytes;
}

/** Locks a message so that only the recipient can open it and knows who sent it. */
export async function seal(
	recipient: CryptoKey,
	sender: CryptoKeyPair,
	channel: Channel,
	message: Bytes,
	/** Only for tests with fixed vectors. */
	ephemeral?: CryptoKeyPair
): Promise<{ enc: Bytes; ciphertext: Bytes }> {
	const once = ephemeral ?? (await crypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, false, ['deriveBits']));
	const enc = await exportPublicKey(once.publicKey);
	const { key, nonce } = await schedule(
		concat(await dh(once.privateKey, recipient), await dh(sender.privateKey, recipient)),
		concat(enc, await exportPublicKey(recipient), await exportPublicKey(sender.publicKey)),
		channel.info, channel.psk, channel.pskId
	);
	const params = { name: 'AES-GCM', iv: nonce, additionalData: channel.aad };
	return { enc, ciphertext: new Uint8Array(await crypto.subtle.encrypt(params, key, message)) };
}

/** Opens a message, or fails if anything about it is not as it was sent. */
export async function open(
	recipient: { privateKey: CryptoKey; publicKey: Bytes },
	sender: Bytes,
	channel: Channel,
	enc: Bytes,
	ciphertext: Bytes
): Promise<Bytes> {
	const { key, nonce } = await schedule(
		concat(await dh(recipient.privateKey, await importPublicKey(enc)), await dh(recipient.privateKey, await importPublicKey(sender))),
		concat(enc, recipient.publicKey, sender),
		channel.info, channel.psk, channel.pskId
	);
	const params = { name: 'AES-GCM', iv: nonce, additionalData: channel.aad };
	return new Uint8Array(await crypto.subtle.decrypt(params, key, ciphertext));
}
