<script lang="ts">
	import type { SeatingTable } from '#lib/seating/types.js';

	let { table }: { table: SeatingTable } = $props();

	const marks = $derived(
		[table.front && 'near the front', table.accessible && 'easy to reach', table.children && 'for children'].filter(Boolean).join(', ')
	);
</script>

{#if marks}<span class="text-xs text-neutral-500">{marks[0].toUpperCase() + marks.slice(1)}</span>{/if}
