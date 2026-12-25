// What sealed events keep in the browser. Nothing here goes to the server.
import { concat, utf8 } from './hpke.js';
import { SealError, toBase64, TooLongError, type HostKeys } from './protocol.js';

/**
 * Says why this browser cannot lock anything here, or nothing. Browsers offer
 * WebCrypto only where nobody on the way can change the page.
 */
export function unavailable(): string {
	if (typeof window === 'undefined' || (window.isSecureContext && globalThis.crypto?.subtle)) return '';
	return window.isSecureContext
		? 'This browser is too old for sealed events. Please use a current one.'
		: 'Sealed events need a secure address that starts with https://. Over plain http://, browsers switch off the functions that lock the guest list, and anybody on the way could change this page. The person who runs this server can set up https.';
}

const errorTexts: Record<string, string> = {
	unauthorized: 'You are no longer signed in. Please sign in again in another tab, then try again here.',
	not_found: 'This event or answer does not exist on this server. It may have been deleted.',
	conflict: 'This was changed in another window meanwhile. Please load the page again.',
	closed: 'This event takes no more answers.',
	full: 'This event has as many answers as a sealed event can have. Please tell the host.',
	rate_limited: 'Too many requests at once. Nothing is lost: please wait a minute and try again.'
};

/**
 * Says in our own words what went wrong. The text that came from the server is
 * never shown: a dishonest one could use it to ask for the passphrase.
 */
export function explain(err: unknown, otherwise: string): string {
	if (err instanceof TooLongError) return 'This answer is too long to send as a whole. Please shorten the notes or the message. Nothing was sent.';
	if (err instanceof SealError) return err.message;
	const { error } = (err ?? {}) as { error?: unknown };
	return (typeof error === 'string' && Object.hasOwn(errorTexts, error) && errorTexts[error]) || otherwise;
}

/**
 * Whether the server has certainly done nothing. After any other error, such as
 * a broken connection, it may have done what it was asked to.
 */
export function wasRefused(err: unknown): boolean {
	const { status } = (err ?? {}) as { status?: number };
	return err instanceof TooLongError || err instanceof SealError || (!!status && status >= 400 && status < 500);
}

/** The events that the host has opened, until the page is closed or loaded again. */
export const opened = new Map<string, HostKeys>();

/** Something that this browser saw: its number, and a digest of the record. */
export type Seen = [number: number, digest: string];

export async function digest(...records: string[]): Promise<string> {
	const data = concat(...records.map((r) => utf8(JSON.stringify(r))));
	return toBase64(new Uint8Array(await crypto.subtle.digest('SHA-256', data)).slice(0, 16));
}

/** Whether the server shows less than this browser saw: an older record, or another one with the same number. */
export const isOlder = (now: Seen, before?: Seen) => !!before && (now[0] < before[0] || (now[0] === before[0] && now[1] !== before[1]));

export interface LockTexts {
	passphraseLock: string;
	recoveryLock: string;
	vault: string;
}

export async function lockDigests({ passphraseLock, recoveryLock, vault }: LockTexts): Promise<LockTexts> {
	return { passphraseLock: await digest(passphraseLock), recoveryLock: await digest(recoveryLock), vault: await digest(vault) };
}

/** What the host's browser saw of an event, to notice when the server goes back. */
export interface HostMemory {
	details?: Seen;
	/** Whether the host had cancelled the event then. */
	cancelled?: boolean;
	title?: string;
	/** The digest of each lock and of the vault. */
	locks?: LockTexts;
	answers: Record<string, Seen>;
	/** The number that an answer had when the host deleted it. */
	deleted: Record<string, number>;
}

/** What a guest's browser keeps: the own link, and what it saw. */
export interface GuestMemory {
	details?: Seen;
	own?: {
		slot: string;
		secret: string;
		/** The highest number this guest has used, also if sending failed. */
		used: number;
		/** The newest answer that this browser sent or saw. */
		sent?: Seen;
	};
}

function memory<T>(prefix: string, empty: () => T) {
	return {
		get(eventId: string): T {
			try {
				return { ...empty(), ...(JSON.parse(localStorage.getItem(prefix + eventId) ?? '{}') as Partial<T>) };
			} catch {
				return empty(); // Storage is off. Sealed events work without it.
			}
		},
		/** Returns whether the browser has really kept it. */
		update(eventId: string, change: Partial<T>): boolean {
			const text = JSON.stringify({ ...this.get(eventId), ...change });
			try {
				localStorage.setItem(prefix + eventId, text);
				return localStorage.getItem(prefix + eventId) === text;
			} catch {
				return false;
			}
		}
	};
}

export const hostMemory = memory<HostMemory>('sealed-host:', () => ({ answers: {}, deleted: {} }));
export const guestMemory = memory<GuestMemory>('sealed-guest:', () => ({}));
