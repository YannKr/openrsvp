<script lang="ts">
	import type { SeatingTable, Shape } from '#lib/seating/types.js';
	import TableDrawing from './TableDrawing.svelte';

	let { table = $bindable() }: { table: Pick<SeatingTable, 'name' | 'shape' | 'seats' | 'front' | 'accessible' | 'children'> } = $props();

	const shapes: [Shape, string][] = [['round', 'Round'], ['long', 'Long'], ['square', 'Square']];
	const marks = [
		['front', 'Near the front', 'For guests who should see and hear well.'],
		['accessible', 'Easy to reach', 'Room for a wheelchair, no steps, close to the door.'],
		['children', "Children's table", 'Only children sit here. The planner fills it with them.']
	] as const;

	function setSeats(seats: number) {
		if (Number.isFinite(seats)) table.seats = Math.min(500, Math.max(1, Math.trunc(seats)));
	}
</script>

<div class="space-y-5">
	<div>
		<label for="table-name" class="mb-1.5 block text-sm font-medium text-neutral-700">Name</label>
		<input id="table-name" type="text" maxlength={60} bind:value={table.name} class="w-full rounded-md border border-neutral-300 bg-surface px-3 py-2.5 text-base text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary" />
	</div>
	<fieldset>
		<legend class="mb-1.5 text-sm font-medium text-neutral-700">Shape</legend>
		<div class="grid grid-cols-3 gap-2">
			{#each shapes as [shape, label]}
				<label class="flex cursor-pointer flex-col items-center rounded-md border p-2 text-sm font-medium focus-within:ring-2 focus-within:ring-primary/40 {table.shape === shape ? 'border-primary bg-primary-lighter text-primary' : 'border-neutral-300 text-neutral-600'}">
					<input type="radio" name="table-shape" value={shape} bind:group={table.shape} class="sr-only" />
					<TableDrawing {shape} seats={table.seats} class="h-14 w-14" />
					{label}
				</label>
			{/each}
		</div>
	</fieldset>
	<div>
		<label for="table-seats" class="mb-1.5 block text-sm font-medium text-neutral-700">Places</label>
		<div class="flex items-center gap-2">
			<button type="button" class="step" aria-label="One place less" onclick={() => setSeats(table.seats - 1)}>&minus;</button>
			<input id="table-seats" type="number" inputmode="numeric" min="1" max="500" value={table.seats} onchange={(e) => { setSeats(e.currentTarget.valueAsNumber); e.currentTarget.value = String(table.seats); }} class="w-20 rounded-md border border-neutral-300 bg-surface px-2 py-2.5 text-center text-base text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary" />
			<button type="button" class="step" aria-label="One place more" onclick={() => setSeats(table.seats + 1)}>+</button>
		</div>
	</div>
	<fieldset class="space-y-3">
		<legend class="sr-only">About this table</legend>
		{#each marks as [mark, label, help]}
			<label class="flex cursor-pointer items-start gap-3">
				<input type="checkbox" bind:checked={table[mark]} class="mt-0.5 h-5 w-5 rounded border-neutral-300 text-primary focus:ring-primary/40" />
				<span><span class="block text-sm text-neutral-900">{label}</span><span class="block text-xs text-neutral-500">{help}</span></span>
			</label>
		{/each}
	</fieldset>
</div>

<style>
	.step {
		height: 2.75rem;
		width: 2.75rem;
		border-radius: var(--radius-md);
		border: 1px solid var(--color-neutral-300);
		color: var(--color-neutral-700);
		font-size: 1.25rem;
	}
	.step:hover {
		background: var(--color-neutral-50);
	}
</style>
