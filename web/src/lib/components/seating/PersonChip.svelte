<script lang="ts">
	import { draggable } from '#lib/seating/drag.js';
	import type { Guest } from '#lib/seating/types.js';

	interface Props {
		guest: Guest;
		selected: boolean;
		/** Selected together with somebody of the same party. */
		along?: boolean;
		fixed?: boolean;
		/** Somebody whose wish is not met. */
		flagged?: boolean;
		dragLabel: string;
		onselect: () => void;
		ondragstart: () => void;
		ondrop: (table: string) => void;
	}

	let { guest, selected, along = false, fixed = false, flagged = false, dragLabel, onselect, ondragstart, ondrop }: Props = $props();

	const more = $derived(
		[guest.child && 'child', guest.dietaryNotes && `diet: ${guest.dietaryNotes}`, fixed && 'you chose this place', flagged && 'has a wish that is not met']
			.filter(Boolean)
			.join(', ')
	);
</script>

<button
	type="button"
	aria-pressed={selected}
	title={more || undefined}
	onclick={onselect}
	use:draggable={{ drop: ondrop, start: ondragstart, label: () => dragLabel }}
	class="chip inline-flex max-w-full min-h-9 items-center gap-1.5 rounded-full border px-3 py-1 text-sm transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-1 {selected
		? 'border-primary bg-primary text-white'
		: along
			? 'border-primary bg-primary-lighter text-neutral-900'
			: flagged
				? 'border-warning bg-warning-light text-neutral-900'
				: 'border-neutral-200 bg-surface text-neutral-800 hover:border-neutral-400'}"
>
	{#if fixed}
		<svg class="h-3 w-3 flex-shrink-0 opacity-60" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
			<path d="M16 3l5 5-4 1-4 4-1 5-3-3-5 5-1-1 5-5-3-3 5-1 4-4z" />
		</svg>
	{/if}
	<span class="truncate">{guest.name}</span>
	{#if guest.child}<span class="text-xs opacity-70" aria-hidden="true">child</span>{/if}
	{#if guest.dietaryNotes}<span class="h-1.5 w-1.5 flex-shrink-0 rounded-full {selected ? 'bg-white' : 'bg-info'}" aria-hidden="true"></span>{/if}
	{#if more}<span class="sr-only">, {more}</span>{/if}
</button>

<style>
	.chip {
		-webkit-touch-callout: none;
		user-select: none;
	}
</style>
