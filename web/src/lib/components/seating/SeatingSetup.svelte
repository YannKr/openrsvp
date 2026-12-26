<script lang="ts">
	import { addTables, coming, tidyRoom } from '#lib/seating/plan.js';
	import type { SeatingPlan } from '#lib/seating/store.svelte.js';
	import type { Shape } from '#lib/seating/types.js';
	import Button from '#lib/components/ui/Button.svelte';
	import TableDrawing from './TableDrawing.svelte';
	import IncludeReplies from './IncludeReplies.svelte';

	/** The first questions: which tables there are. Everything can be changed later. */
	let { seating, onready }: { seating: SeatingPlan; onready: (planNow: boolean) => void } = $props();

	let shape = $state<Shape>('round');
	let seats = $state(8);
	let chosen = $state<number | null>(null);
	let childrensTable = $state(false);

	const people = $derived(seating.guests.filter((g) => coming(seating.plan, g)));
	const children = $derived(people.filter((g) => g.child).length);
	const rest = $derived(people.length - (childrensTable ? children : 0));
	// One free place in ten, so that nobody has to be squeezed in later.
	const enough = $derived(Math.max(1, Math.ceil((rest * 1.1) / seats)));
	const count = $derived(chosen ?? enough);
	const places = $derived(count * seats + (childrensTable ? children : 0));

	function start(planNow: boolean) {
		seating.change('Set up the tables', (plan) => {
			let next = addTables(plan, count, { shape, seats });
			if (childrensTable && children > 0) next = addTables(next, 1, { shape: 'long', seats: children, children: true });
			return tidyRoom(next);
		});
		onready(planNow);
	}

	const stepClass = 'h-11 w-11 rounded-md border border-neutral-300 text-xl text-neutral-700 hover:bg-neutral-50 focus:outline-none focus:ring-2 focus:ring-primary/40 disabled:opacity-40';
</script>

<div class="mx-auto max-w-lg rounded-xl border border-neutral-200 bg-surface p-5 sm:p-8">
	<h2 class="font-display text-xl font-bold text-neutral-900">Which tables do you have?</h2>
	<p class="mt-1 text-sm text-neutral-600">A guess is fine. You can change every table later, and take back every step.</p>

	<div class="mt-6 space-y-6">
		<IncludeReplies {seating} />

		<fieldset>
			<legend class="mb-1.5 text-sm font-medium text-neutral-700">Shape</legend>
			<div class="grid grid-cols-3 gap-2">
				{#each [['round', 'Round'], ['long', 'Long'], ['square', 'Square']] as [value, label]}
					<label class="flex cursor-pointer flex-col items-center rounded-md border p-2 text-sm font-medium focus-within:ring-2 focus-within:ring-primary/40 {shape === value ? 'border-primary bg-primary-lighter text-primary' : 'border-neutral-300 text-neutral-600'}">
						<input type="radio" name="shape" {value} bind:group={shape} class="sr-only" />
						<TableDrawing shape={value as Shape} {seats} class="h-16 w-16" />
						{label}
					</label>
				{/each}
			</div>
		</fieldset>

		<div class="grid grid-cols-2 gap-4">
			<div role="group" aria-labelledby="setup-seats">
				<p id="setup-seats" class="mb-1.5 text-sm font-medium text-neutral-700">Places at each</p>
				<div class="flex items-center gap-2">
					<button type="button" class={stepClass} aria-label="Fewer places" disabled={seats <= 2} onclick={() => seats--}>&minus;</button>
					<output class="w-8 text-center text-lg font-semibold text-neutral-900">{seats}</output>
					<button type="button" class={stepClass} aria-label="More places" disabled={seats >= 40} onclick={() => seats++}>+</button>
				</div>
			</div>
			<div role="group" aria-labelledby="setup-tables">
				<p id="setup-tables" class="mb-1.5 text-sm font-medium text-neutral-700">Tables</p>
				<div class="flex items-center gap-2">
					<button type="button" class={stepClass} aria-label="Fewer tables" disabled={count <= 1} onclick={() => (chosen = count - 1)}>&minus;</button>
					<output class="w-8 text-center text-lg font-semibold text-neutral-900">{count}</output>
					<button type="button" class={stepClass} aria-label="More tables" disabled={count >= 200} onclick={() => (chosen = count + 1)}>+</button>
				</div>
			</div>
		</div>

		{#if children > 1}
			<label class="flex cursor-pointer items-start gap-3">
				<input type="checkbox" bind:checked={childrensTable} class="mt-0.5 h-5 w-5 rounded border-neutral-300 text-primary focus:ring-primary/40" />
				<span class="text-sm text-neutral-900">A table of their own for the {children} children</span>
			</label>
		{/if}

		<p class="text-sm {places < people.length ? 'text-warning' : 'text-neutral-600'}" aria-live="polite">
			{places} places for {people.length} {people.length === 1 ? 'person' : 'people'}{places < people.length ? '. That is too few.' : '.'}
		</p>
	</div>

	<div class="mt-6 space-y-3">
		<Button size="lg" class="w-full" disabled={people.length === 0} onclick={() => start(true)}>Seat everybody</Button>
		<Button variant="ghost" class="w-full" onclick={() => start(false)}>Only set up the tables</Button>
	</div>
</div>
