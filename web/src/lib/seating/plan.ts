import type { Guest, Need, Plan, Question, Rule, SeatingTable, Shape } from './types.js';

// Changes to a plan. Each returns a new plan and leaves the old one alone, so
// that undo only has to go back to it.

let counter = 0;

/** An ID that no other table or wish of the plan has. */
export function newId(): string {
	// crypto.randomUUID is missing on a page without HTTPS.
	return `${Date.now().toString(36)}-${(counter++).toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}

export function coming(plan: Plan, guest: Guest): boolean {
	return guest.status === 'attending' || (plan.include as string[]).includes(guest.status);
}

/** Seats people at a table, where the planner then leaves them. */
export function seat(plan: Plan, people: string[], table: string): Plan {
	const places = { ...plan.places };
	for (const id of people) places[id] = { table, fixed: true };
	return { ...plan, places };
}

export function unseat(plan: Plan, people: string[]): Plan {
	const places = { ...plan.places };
	for (const id of people) delete places[id];
	return { ...plan, places };
}

export function fix(plan: Plan, people: string[], fixed: boolean): Plan {
	const places = { ...plan.places };
	for (const id of people) if (places[id]) places[id] = { table: places[id].table, fixed };
	return { ...plan, places };
}

export function setNeed(plan: Plan, people: string[], need: Partial<Need>): Plan {
	const needs = { ...plan.needs };
	for (const id of people) needs[id] = { ...needs[id], ...need };
	return { ...plan, needs };
}

export function addRule(plan: Plan, kind: Rule['kind'], people: string[]): Plan {
	return { ...plan, rules: [...plan.rules, { id: newId(), kind, people }] };
}

export function removeRule(plan: Plan, id: string): Plan {
	return { ...plan, rules: plan.rules.filter((r) => r.id !== id) };
}

export function updateTable(plan: Plan, table: SeatingTable): Plan {
	return { ...plan, tables: plan.tables.map((t) => (t.id === table.id ? table : t)) };
}

/** Removes a table. Its people have no place then. */
export function removeTable(plan: Plan, id: string): Plan {
	const at = Object.keys(plan.places).filter((person) => plan.places[person].table === id);
	return { ...unseat(plan, at), tables: plan.tables.filter((t) => t.id !== id) };
}

/** Adds tables that are alike, each where the room has the most space. */
export function addTables(plan: Plan, count: number, like: Partial<SeatingTable> & { shape: Shape; seats: number }): Plan {
	const tables = [...plan.tables];
	const spots = tables.length ? grid(108) : [];
	for (let i = 0; i < count; i++) {
		if (!plan.tables.length) {
			tables.push(newTable(grid(count)[i]));
			continue;
		}
		const free = spots.map((s) => Math.min(...tables.map((t) => Math.hypot(t.x - s.x, t.y - s.y)), 1000));
		tables.push(newTable(spots[free.indexOf(Math.max(...free))]));
	}
	return { ...plan, tables };

	function newTable(spot: { x: number; y: number }): SeatingTable {
		return {
			name: like.children ? "Children's table" : nextName(tables),
			turned: false,
			front: false,
			accessible: false,
			children: false,
			...like,
			id: newId(),
			...spot
		};
	}
}

/** Puts all tables in rows, in their order. */
export function tidyRoom(plan: Plan): Plan {
	const spots = grid(plan.tables.length);
	return { ...plan, tables: plan.tables.map((t, i) => ({ ...t, ...spots[i] })) };
}

function nextName(tables: SeatingTable[]): string {
	const names = new Set(tables.map((t) => t.name));
	for (let n = 1; ; n++) if (!names.has(`Table ${n}`)) return `Table ${n}`;
}

function grid(count: number): { x: number; y: number }[] {
	const columns = Math.max(1, Math.ceil(Math.sqrt((count * 4) / 3)));
	const rows = Math.ceil(count / columns);
	return Array.from({ length: count }, (_, i) => {
		const row = Math.floor(i / columns);
		const inRow = row === rows - 1 ? count - row * columns : columns;
		return {
			x: ((i % columns) + 0.5 + (columns - inRow) / 2) * (100 / columns),
			y: (row + 0.5) * (100 / rows)
		};
	});
}

/**
 * How wide a table is in the room, in percent of the room's width, and how high
 * in the same measure. The room is 4 wide and 3 high.
 */
export function tableSize(table: SeatingTable, count: number): { w: number; h: number } {
	const cell = 100 / Math.max(3, Math.ceil(Math.sqrt((count * 4) / 3)));
	const unit = cell * 0.62;
	const seats = Math.min(Math.max(table.seats, 2), 24);
	if (table.shape === 'long') {
		const long = unit * Math.min(1.5, 0.75 + seats / 30);
		return table.turned ? { w: unit * 0.5, h: long } : { w: long, h: unit * 0.5 };
	}
	const side = unit * Math.min(1.1, 0.6 + seats / 28);
	return { w: side, h: side };
}

/** The seats around a table of the given size, from its middle. */
export function seatSpots(shape: Shape, seats: number, w: number, h: number, gap: number): { x: number; y: number }[] {
	if (shape === 'round') {
		return Array.from({ length: seats }, (_, i) => {
			const angle = (2 * Math.PI * i) / seats - Math.PI / 2;
			return { x: Math.cos(angle) * (w / 2 + gap), y: Math.sin(angle) * (h / 2 + gap) };
		});
	}
	// Along the sides, more on the longer ones. The ends of a long table have one
	// seat each when it has enough of them.
	const across = w >= h;
	const [length, depth] = across ? [w, h] : [h, w];
	const ends = shape === 'square' ? 2 * Math.floor(seats / 4) : seats >= 6 ? 2 : 0;
	const sides = seats - ends;
	const first = Math.ceil(sides / 2);
	const line = (n: number, size: number, off: number, side: boolean) =>
		Array.from({ length: n }, (_, i) => {
			const along = ((i + 0.5) / n - 0.5) * size;
			return side ? { along, off } : { along: off, off: along };
		});
	return [
		...line(first, length, -depth / 2 - gap, true),
		...line(Math.ceil(ends / 2), depth, length / 2 + gap, false),
		...line(sides - first, length, depth / 2 + gap, true),
		...line(Math.floor(ends / 2), depth, -length / 2 - gap, false)
	].map(({ along, off }) => (across ? { x: along, y: off } : { x: off, y: along }));
}

/** Names as in "Anna, Ben and 3 others". */
export function listNames(names: string[], most = 3): string {
	const shown = names.length > most + 1 ? [...names.slice(0, most), `${names.length - most} others`] : names;
	return shown.length < 2 ? shown.join('') : `${shown.slice(0, -1).join(', ')} and ${shown.at(-1)}`;
}

/** A question for a list: whose answer it is must be plain to the caterer. */
export function questionLabel(question: Question): string {
	return question.perPerson ? question.label : `${question.label} (for the party)`;
}

/** Guests in groups of one party each, in the order of the list. */
export function byParty(guests: Guest[]): Guest[][] {
	const parties = new Map<string, Guest[]>();
	for (const g of guests) {
		const party = parties.get(g.party);
		if (party) party.push(g);
		else parties.set(g.party, [g]);
	}
	return [...parties.values()];
}
