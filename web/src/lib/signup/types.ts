import type { Event } from '#lib/types/index.js';
import { utcToDatetimeLocal } from '#lib/utils/dates.js';

/** What one guest signed up for, as the host sees it. */
export interface SignUp {
	attendeeId: string;
	name: string;
	quantity: number;
	note: string;
	/** Other things of this guest at an overlapping time. */
	sameTimeAs?: string[];
}

export interface SignupItem {
	id: string;
	name: string;
	note: string;
	/** "HH:MM" on the day of the event, or empty. */
	startsAt: string;
	endsAt: string;
	/** Both for people to read. */
	time: string;
	needed: number;
	taken: number;
	signUps: SignUp[];
}

export interface SignupList {
	id: string;
	title: string;
	version: number;
	items: SignupItem[];
}

/** A list as one guest sees it. */
export interface GuestSignupList {
	id: string;
	title: string;
	items: GuestSignupItem[];
}

export interface GuestSignupItem {
	id: string;
	name: string;
	note: string;
	time: string;
	needed: number;
	left: number;
	mine?: { quantity: number; note: string; sameTimeAs?: string[] };
	/** Only when the host shows the guest list. */
	others?: { name: string; quantity: number }[];
}

/** What somebody typed into a sign-up form. It stays while other forms are open. */
export interface Entry {
	quantity: number;
	note: string;
	/** What the form started with. */
	was: { quantity: number; note: string };
	/** The form changes a sign-up. If that is gone, the server does not bring it back. */
	change: boolean;
}

/** Makes the entry for a form that opens, and keeps one that somebody typed into. */
export function openEntry(entries: Record<string, Entry>, key: string, current?: { quantity: number; note: string }) {
	const kept = entries[key];
	if (kept && (kept.quantity !== kept.was.quantity || kept.note !== kept.was.note)) return;
	const was = { quantity: current?.quantity ?? 1, note: current?.note ?? '' };
	entries[key] = { ...was, was, change: !!current };
}

/** A list in the editor. */
export interface Draft {
	id?: string;
	version: number;
	title: string;
	items: DraftItem[];
}

export interface DraftItem {
	/** Tells the rows apart while they move. */
	key: number;
	id?: string;
	name: string;
	note: string;
	startsAt: string;
	endsAt: string;
	needed: number;
	taken: number;
}

let keys = 0;
export function draftItem(more: Partial<DraftItem> = {}): DraftItem {
	return { key: ++keys, name: '', note: '', startsAt: '', endsAt: '', needed: 1, taken: 0, ...more };
}

export function editList(list: SignupList): Draft {
	return {
		id: list.id,
		version: list.version,
		title: list.title,
		items: list.items.map(({ id, name, note, startsAt, endsAt, needed, taken }) => draftItem({ id, name, note, startsAt, endsAt, needed, taken }))
	};
}

export const listNames = (names: string[]) => names.join(', ').replace(/, ([^,]*)$/, ' and $1');

/** "Ana, Ben (2)" */
export const people = (signUps: { name: string; quantity: number }[]) =>
	signUps.map((s) => (s.quantity > 1 ? `${s.name} (${s.quantity})` : s.name)).join(', ');

export interface ReadyMade {
	name: string;
	about: string;
	draft: (event: Event | null) => Draft;
}

/** "HH:MM" some minutes before or after a moment of the event, or empty. */
function clock(event: Event | null, at: 'eventDate' | 'endDate', minutes: number): string {
	const moment = event?.[at];
	if (!event || !moment) return '';
	return utcToDatetimeLocal(new Date(new Date(moment).getTime() + minutes * 60_000).toISOString(), event.timezone).slice(11, 16);
}

const list = (title: string, ...items: [string, number, Partial<DraftItem>?][]): Draft => ({
	version: 0,
	title,
	items: items.map(([name, needed, more]) => draftItem({ name, needed, ...more }))
});

export const readyMade: ReadyMade[] = [
	{
		name: 'Potluck',
		about: 'Main dishes, salads, desserts, drinks',
		draft: () => list('What to bring', ['Main dish', 3], ['Salad', 2], ['Side dish', 2], ['Dessert', 2], ['Drinks', 3], ['Plates, cups and napkins', 1])
	},
	{
		name: 'School party',
		about: 'Set up, snacks, games, clean up',
		draft: (event) =>
			list(
				'Helping hands',
				['Set up', 3, { startsAt: clock(event, 'eventDate', -60), endsAt: clock(event, 'eventDate', 0) }],
				['Snacks and drinks', 2],
				['Games and crafts', 2],
				['Clean up', 3, { startsAt: clock(event, 'endDate', 0), endsAt: clock(event, 'endDate', 60) }]
			)
	},
	{
		name: 'Bake sale',
		about: 'Things to sell, and people to sell them',
		draft: () => list('Bake sale', ['Cookies or brownies', 6], ['Cake', 3], ['Something without nuts', 2], ['Price tags and change', 1], ['Sell at the table', 4])
	},
	{ name: 'Empty list', about: 'Start from nothing', draft: () => ({ version: 0, title: '', items: [draftItem()] }) }
];
