// What the server keeps and says about a seating plan. See internal/seating.

export type Shape = 'round' | 'long' | 'square';

export interface SeatingTable {
	id: string;
	name: string;
	shape: Shape;
	seats: number;
	/** The middle of the table in the room, in percent of its size. */
	x: number;
	y: number;
	turned: boolean;
	front: boolean;
	accessible: boolean;
	children: boolean;
}

export interface Place {
	table: string;
	/** The host chose it, so the planner leaves it. */
	fixed?: boolean;
}

export interface Rule {
	id: string;
	kind: 'together' | 'apart';
	people: string[];
}

export interface Need {
	front?: boolean;
	accessible?: boolean;
	/** The child does not want to sit at the children's table. */
	withFamily?: boolean;
}

export interface Plan {
	tables: SeatingTable[];
	places: Record<string, Place>;
	rules: Rule[];
	needs: Record<string, Need>;
	/** Replies besides "attending" that get a place too. */
	include: ('maybe' | 'pending')[];
}

export interface Guest {
	id: string;
	name: string;
	party: string;
	partyName: string;
	/** The first of the party, who speaks for all. */
	replied: boolean;
	child: boolean;
	dietaryNotes: string;
	status: string;
	answers?: Record<string, string>;
}

export interface Question {
	id: string;
	label: string;
	/** Otherwise there is one answer for the party, from the guest who replied. */
	perPerson: boolean;
}

export interface Issue {
	kind: 'unseated' | 'crowded' | 'apart' | 'split' | 'accessible' | 'together' | 'front' | 'grownups' | 'children';
	text: string;
	reason?: string;
	people: string[];
	table?: string;
	rule?: string;
}

export interface Move {
	person: string;
	from?: string;
	to?: string;
}

export interface Suggestion {
	places: Record<string, Place>;
	moves: Move[];
	issues: Issue[];
}

export interface State {
	plan: Plan;
	version: number;
	guests: Guest[];
	questions: Question[];
	issues: Issue[];
}
