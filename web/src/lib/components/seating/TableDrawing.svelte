<script lang="ts">
	import { seatSpots } from '#lib/seating/plan.js';
	import type { Shape } from '#lib/seating/types.js';

	interface Props {
		shape: Shape;
		seats: number;
		/** Filled seats. */
		taken?: number;
		class?: string;
	}

	let { shape, seats, taken = 0, class: className = '' }: Props = $props();

	const size = $derived(shape === 'long' ? { w: 62, h: 28 } : { w: 50, h: 50 });
	const spots = $derived(seatSpots(shape, Math.min(seats, 30), size.w, size.h, 11));
	const filled = $derived(Math.round((taken / seats) * spots.length));
</script>

<svg viewBox="-50 -50 100 100" class={className} aria-hidden="true">
	{#if shape === 'round'}
		<circle r={size.w / 2} class="fill-neutral-100 stroke-neutral-300" stroke-width="2.5" />
	{:else}
		<rect x={-size.w / 2} y={-size.h / 2} width={size.w} height={size.h} rx="5" class="fill-neutral-100 stroke-neutral-300" stroke-width="2.5" />
	{/if}
	{#each spots as spot, i}
		<circle
			cx={spot.x}
			cy={spot.y}
			r={spots.length > 16 ? 3.5 : 5}
			class={i < filled ? 'fill-primary stroke-primary' : 'fill-surface stroke-neutral-300'}
			stroke-width="2"
		/>
	{/each}
</svg>
