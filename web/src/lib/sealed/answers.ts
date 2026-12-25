// The host's side: opens all answers and works out what the server cannot.
import { openReply, toBase64, type HostKeys, type Reply } from './protocol.js';
import { utf8 } from './hpke.js';
import type { Seen } from './store.js';

/** An answer as the server stores it. */
export interface StoredReply {
	slot: string;
	seq: number;
	reply: string;
}

export interface Answer extends StoredReply {
	/** Missing if the answer cannot be opened. */
	open?: Reply;
}

export async function openAll(keys: HostKeys, replies: StoredReply[]): Promise<Answer[]> {
	const answers = await Promise.all(
		replies.map(async (r) => ({ ...r, open: await openReply(keys, r.slot, r.seq, r.reply).catch(() => undefined) }))
	);
	return answers.sort((a, b) => (a.open?.name ?? '\uffff').localeCompare(b.open?.name ?? '\uffff'));
}

export function totals(answers: Answer[]) {
	const of = (status: Reply['status']) => answers.flatMap((a) => (a.open?.status === status ? a.open.people : []));
	const coming = of('attending');
	const children = coming.filter((p) => p.child).length;
	return {
		coming: coming.length,
		adults: coming.length - children,
		children,
		maybe: of('maybe').length,
		declined: answers.filter((a) => a.open?.status === 'declined').length
	};
}

/** The name to show for one person of a party. */
export function personName(reply: Reply, index: number): string {
	return reply.people[index].name || (index === 0 ? reply.name : `Guest of ${reply.name}`);
}

/**
 * Compares the answers with those this browser saw before. The server cannot
 * change an answer, but it can show an older one or leave one out.
 */
export async function compare(before: Seen, answers: Answer[]): Promise<{ seen: Seen; missing: number; older: number }> {
	const seen: Seen = { ...before };
	let older = 0;
	for (const { slot, seq, reply, open } of answers) {
		if (!open) continue;
		const digest = toBase64(new Uint8Array(await crypto.subtle.digest('SHA-256', utf8(reply))).slice(0, 12));
		const known = before[slot];
		if (known && (seq < known[0] || (seq === known[0] && digest !== known[1]))) older++;
		else seen[slot] = [seq, digest];
	}
	const here = new Set(answers.map((a) => a.slot));
	return { seen, missing: Object.keys(before).filter((slot) => !here.has(slot)).length, older };
}

const statusText = { attending: 'Coming', maybe: 'Maybe', declined: 'Not coming' };

/** One row for each person, made in the browser. */
export function toCSV(answers: Answer[]): string {
	const rows = [['Name', 'Answer', 'Adult or child', 'Diet or allergies', 'Answered by', 'Contact', 'Message']];
	for (const { open } of answers) {
		if (!open) continue;
		const more = [open.name, open.contact, open.note];
		if (open.people.length === 0) rows.push([open.name, statusText[open.status], '', '', ...more]);
		open.people.forEach((p, i) => rows.push([personName(open, i), statusText[open.status], p.child ? 'Child' : 'Adult', p.dietaryNotes, ...more]));
	}
	// A spreadsheet would run a text that starts like a formula.
	const cell = (text: string) => `"${(/^[\s]*[=+\-@\t\r]/.test(text) ? `'${text}` : text).replaceAll('"', '""')}"`;
	// The mark at the start tells Excel that this is UTF-8.
	return '\ufeff' + rows.map((r) => r.map(cell).join(',')).join('\r\n') + '\r\n';
}
