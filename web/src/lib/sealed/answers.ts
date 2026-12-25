// The host's side: opens all answers and works out what the server cannot.
import { openReply, type HostKeys, type Reply } from './protocol.js';
import { digest, isOlder, type HostMemory } from './store.js';

/** An answer as the server gives it, which may be anything. */
export interface StoredReply {
	slot: string;
	seq: number;
	reply: string;
}

export interface Answer extends StoredReply {
	open: Reply;
	/** This browser saw a newer one before. */
	older: boolean;
}

export interface GuestList {
	answers: Answer[];
	/** The places of what cannot be opened. */
	unreadable: string[];
	/** Answers that the host deleted and that the server shows again. */
	returned: Answer[];
	/** How many answers this browser saw before and the server left out. */
	missing: number;
	/** What this browser has seen now. */
	seen: HostMemory['answers'];
}

/**
 * Opens the answers and compares them with what this browser saw before. The
 * server cannot change an answer, but it can show an older one, show one twice,
 * leave one out, or bring back one that the host deleted.
 */
export async function openAll(keys: HostKeys, stored: StoredReply[], { answers: before, deleted }: HostMemory): Promise<GuestList> {
	const all = await Promise.all(
		stored.map(async (r) => {
			// The number goes into comparisons, so it must be one.
			const open = Number.isSafeInteger(r.seq) ? await openReply(keys, r.slot, r.seq, r.reply).catch(() => undefined) : undefined;
			return { ...r, open };
		})
	);
	// Each place counts once, with its newest answer.
	const places = new Map<string, Omit<Answer, 'older'>>();
	for (const r of all) {
		if (r.open && r.seq > (places.get(r.slot)?.seq ?? 0)) places.set(r.slot, { ...r, open: r.open });
	}
	const list: GuestList = {
		answers: [],
		unreadable: [...new Set(all.filter((r) => !r.open && !places.has(r.slot)).map((r) => String(r.slot)))],
		returned: [],
		missing: Object.keys(before).filter((slot) => !all.some((r) => r.slot === slot)).length,
		seen: { ...before }
	};
	for (const r of places.values()) {
		const now: [number, string] = [r.seq, await digest(r.reply)];
		const older = isOlder(now, before[r.slot]);
		const answer = { ...r, older };
		if (r.seq <= (deleted[r.slot] ?? 0)) {
			list.returned.push(answer);
			continue;
		}
		if (!older) list.seen[r.slot] = now;
		list.answers.push(answer);
	}
	list.answers.sort((a, b) => a.open.name.localeCompare(b.open.name));
	return list;
}

export function totals(answers: Answer[]) {
	const of = (status: Reply['status']) => answers.flatMap((a) => (a.open.status === status ? a.open.people : []));
	const coming = of('attending');
	const children = coming.filter((p) => p.child).length;
	return {
		coming: coming.length,
		adults: coming.length - children,
		children,
		maybe: of('maybe').length,
		declined: answers.filter((a) => a.open.status === 'declined').length
	};
}

/** The name to show for one person of a party. */
export function personName(reply: Reply, index: number): string {
	return reply.people[index].name || (index === 0 ? reply.name : `Guest of ${reply.name}`);
}

const statusText = { attending: 'Coming', maybe: 'Maybe', declined: 'Not coming' };

/** One row for each person, made in the browser. */
export function toCSV(answers: Answer[]): string {
	const rows = [['Name', 'Answer', 'Adult or child', 'Diet or allergies', 'Answered by', 'Contact', 'Message']];
	for (const { open } of answers) {
		const more = [open.name, open.contact, open.note];
		if (open.people.length === 0) rows.push([open.name, statusText[open.status], '', '', ...more]);
		open.people.forEach((p, i) => rows.push([personName(open, i), statusText[open.status], p.child ? 'Child' : 'Adult', p.dietaryNotes, ...more]));
	}
	// A spreadsheet would run a text that starts like a formula.
	const cell = (text: string) => `"${(/^[\s]*[=+\-@\t\r]/.test(text) ? `'${text}` : text).replaceAll('"', '""')}"`;
	// The mark at the start tells Excel that this is UTF-8.
	return '\ufeff' + rows.map((r) => r.map(cell).join(',')).join('\r\n') + '\r\n';
}
