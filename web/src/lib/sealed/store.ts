// What sealed events keep in the browser. Nothing here goes to the server.
import { ownFragment, parseFragment, type HostKeys, type OwnLink } from './protocol.js';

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

/** The events that the host has opened, until the page is closed or loaded again. */
export const opened = new Map<string, HostKeys>();

function read(key: string): string | null {
	try {
		return localStorage.getItem(key);
	} catch {
		return null; // Storage is off. Sealed events work without it.
	}
}

function write(key: string, value: string | null) {
	try {
		if (value === null) localStorage.removeItem(key);
		else localStorage.setItem(key, value);
	} catch {
		// As above.
	}
}

/** The guest's own link, so that the invitation shows the answer again. */
export const ownLinks = {
	get(eventId: string): OwnLink | undefined {
		const own = parseFragment(read(`sealed-own:${eventId}`) ?? '');
		return own?.kind === 'own' ? own : undefined;
	},
	set: (eventId: string, own: OwnLink) => write(`sealed-own:${eventId}`, ownFragment(own)),
	forget: (eventId: string) => write(`sealed-own:${eventId}`, null)
};

/** Remembers the newest details this browser saw, and reports older ones. */
export function isOlderThanSeen(eventId: string, rev: number): boolean {
	const seen = Number(read(`sealed-rev:${eventId}`) ?? 0);
	if (rev > seen) write(`sealed-rev:${eventId}`, String(rev));
	return rev < seen;
}

/** The answers this browser saw: for each place the number and a digest. */
export type Seen = Record<string, [seq: number, digest: string]>;

export const seenAnswers = {
	get(eventId: string): Seen {
		try {
			return JSON.parse(read(`sealed-seen:${eventId}`) ?? '{}') as Seen;
		} catch {
			return {};
		}
	},
	set: (eventId: string, seen: Seen) => write(`sealed-seen:${eventId}`, JSON.stringify(seen))
};
