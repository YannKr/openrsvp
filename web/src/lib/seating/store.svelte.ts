import { api } from '#lib/api/client.js';
import type { ApiError } from '#lib/types/index.js';
import { coming } from './plan.js';
import type { Guest, Issue, Plan, Question, SeatingTable, State, Suggestion } from './types.js';

interface Step {
	plan: Plan;
	/** What the change after it was, as in "Moved Anna to Table 3". */
	label: string;
}

const mostSteps = 100;

/**
 * The seating plan of one event on this page. It saves each change on its own
 * and can take back each of them.
 */
export class SeatingPlan {
	plan = $state.raw<Plan>({ tables: [], places: {}, rules: [], needs: {}, include: [] });
	guests = $state.raw<Guest[]>([]);
	questions = $state.raw<Question[]>([]);
	issues = $state.raw<Issue[]>([]);
	loading = $state(true);
	error = $state('');
	saving = $state<'saved' | 'saving' | 'failed'>('saved');
	/** Why the server does not accept the plan as it is. */
	refused = $state('');
	/** Something to tell once, such as that a co-host changed the plan. */
	notice = $state('');
	past = $state.raw<Step[]>([]);
	future = $state.raw<Step[]>([]);

	readonly coming = $derived(this.guests.filter((g) => coming(this.plan, g)));
	readonly guest = $derived(new Map(this.guests.map((g) => [g.id, g])));
	readonly table = $derived(new Map(this.plan.tables.map((t) => [t.id, t])));
	readonly unseated = $derived(this.coming.filter((g) => !this.plan.places[g.id]));
	/** The people at each table. */
	readonly at = $derived.by(() => {
		const at = new Map<string, Guest[]>(this.plan.tables.map((t) => [t.id, []]));
		for (const g of this.coming) at.get(this.plan.places[g.id]?.table)?.push(g);
		return at;
	});

	#path: string;
	#version = 0;
	/** The plan as the server has it. */
	#saved: Plan = this.plan;
	#timer: ReturnType<typeof setTimeout> | undefined;
	#busy = false;

	constructor(eventId: string) {
		this.#path = `/seating/event/${eventId}`;
	}

	get unsaved(): boolean {
		return this.plan !== this.#saved;
	}

	/** Gets the plan, and tells whether that worked. */
	async load(): Promise<boolean> {
		try {
			this.#take((await api.get<{ data: State }>(this.#path)).data);
			this.error = '';
			return true;
		} catch (err) {
			if (this.loading) this.error = (err as ApiError).message || 'The seating plan could not be loaded.';
			return false;
		} finally {
			this.loading = false;
		}
	}

	/** Gets the latest replies, unless there is something to save first. */
	async refresh() {
		if (this.loading || this.unsaved || this.#busy) return;
		const { data } = await api.get<{ data: State }>(this.#path).catch(() => ({ data: null }));
		if (!data || this.unsaved || this.#busy) return;
		if (data.version !== this.#version) {
			this.#forget();
			this.notice = 'Somebody else changed the seating plan. This is the latest one.';
		}
		this.#take(data);
	}

	/** Undo must not lead back to a plan from before somebody else's change. */
	#forget() {
		clearTimeout(this.#timer);
		this.past = this.future = [];
	}

	#take(state: State) {
		this.guests = state.guests;
		this.questions = state.questions;
		this.issues = state.issues;
		this.#version = state.version;
		this.plan = this.#saved = state.plan;
	}

	/** Makes a change that undo can take back. */
	change(label: string, change: (plan: Plan) => Plan) {
		const next = change(this.plan);
		if (next === this.plan) return;
		this.past = [...this.past.slice(-mostSteps), { plan: this.plan, label }];
		this.future = [];
		this.#set(next);
	}

	undo() {
		const step = this.past.at(-1);
		if (!step) return;
		this.past = this.past.slice(0, -1);
		this.future = [...this.future, { plan: this.plan, label: step.label }];
		this.#set(step.plan);
	}

	redo() {
		const step = this.future.at(-1);
		if (!step) return;
		this.future = this.future.slice(0, -1);
		this.past = [...this.past, { plan: this.plan, label: step.label }];
		this.#set(step.plan);
	}

	#set(plan: Plan) {
		this.plan = plan;
		this.notice = '';
		this.refused = '';
		clearTimeout(this.#timer);
		// Undo can lead back to what the server has.
		this.saving = this.unsaved || this.#busy ? 'saving' : 'saved';
		this.#timer = setTimeout(() => this.save(), 400);
	}

	/** Saves now what is not saved yet. One request at a time keeps the order. */
	async save() {
		clearTimeout(this.#timer);
		if (this.#busy || !this.unsaved) return;
		this.#busy = true;
		this.saving = 'saving';
		const plan = this.plan;
		try {
			const { data } = await api.put<{ data: { version: number; issues: Issue[] } }>(this.#path, { plan, version: this.#version });
			this.#version = data.version;
			this.#saved = plan;
			if (this.plan === plan) this.issues = data.issues;
			this.saving = 'saved';
		} catch (err) {
			const { status, message } = err as ApiError;
			if (status === 409 && (await this.load())) {
				// Only now: the host may have gone on while the plan was loading.
				this.#forget();
				this.saving = 'saved';
				this.notice = 'Somebody else changed the seating plan at the same time. This is their version, without your last change.';
			} else if (status === 400) {
				// It would refuse the same plan again. The next change is another try.
				this.saving = 'failed';
				this.refused = message;
			} else {
				this.saving = 'failed';
				this.#timer = setTimeout(() => this.save(), 10_000);
			}
		} finally {
			this.#busy = false;
		}
		if (this.unsaved && this.saving === 'saved') await this.save();
	}

	/** Asks the server for places. It changes nothing here. */
	async suggest(repair: boolean, plan = this.plan): Promise<Suggestion> {
		return (await api.post<{ data: Suggestion }>(`${this.#path}/suggest`, { plan, repair })).data;
	}

	/** The party of a person, as far as it comes. */
	party(id: string): Guest[] {
		const party = this.guest.get(id)?.party;
		return this.coming.filter((g) => g.party === party);
	}

	free(table: SeatingTable): number {
		return table.seats - (this.at.get(table.id)?.length ?? 0);
	}
}
