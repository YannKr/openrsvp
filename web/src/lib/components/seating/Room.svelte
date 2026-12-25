<script lang="ts">
	import { seatSpots, tableSize } from '#lib/seating/plan.js';
	import type { SeatingTable } from '#lib/seating/types.js';

	interface Props {
		tables: SeatingTable[];
		count: (table: SeatingTable) => number;
		/** For the printed chart: nothing to press. */
		still?: boolean;
		/** Somebody is selected and can sit down here. */
		placing?: boolean;
		onpick?: (table: SeatingTable) => void;
		onmove?: (table: SeatingTable, x: number, y: number) => void;
	}

	let { tables, count, still = false, placing = false, onpick, onmove }: Props = $props();

	let room: HTMLElement;
	let moving = $state<{ id: string; x: number; y: number } | null>(null);

	const clamp = (value: number) => Math.min(97, Math.max(3, value));
	const at = (t: SeatingTable) => (moving?.id === t.id ? moving : t);

	function grab(e: PointerEvent, table: SeatingTable) {
		if (still || placing || e.button !== 0) return;
		const box = room.getBoundingClientRect();
		const from = { x: e.clientX, y: e.clientY };
		const target = e.currentTarget as HTMLElement;
		target.setPointerCapture(e.pointerId);
		const move = (e: PointerEvent) => {
			const [dx, dy] = [e.clientX - from.x, e.clientY - from.y];
			if (!moving && Math.hypot(dx, dy) < 5) return;
			moving = { id: table.id, x: clamp(table.x + (dx / box.width) * 100), y: clamp(table.y + (dy / box.height) * 100) };
		};
		const up = (e: PointerEvent) => {
			target.removeEventListener('pointermove', move);
			target.removeEventListener('pointerup', up);
			target.removeEventListener('pointercancel', up);
			if (!moving) return;
			if (e.type === 'pointerup') onmove?.(table, moving.x, moving.y);
			moving = null;
			dragged = true;
			setTimeout(() => (dragged = false), 50);
		};
		target.addEventListener('pointermove', move);
		target.addEventListener('pointerup', up);
		target.addEventListener('pointercancel', up);
	}
	let dragged = false;

	function press(e: KeyboardEvent, table: SeatingTable) {
		const step = { ArrowLeft: [-2, 0], ArrowRight: [2, 0], ArrowUp: [0, -2], ArrowDown: [0, 2] }[e.key];
		if (still || !step) return;
		e.preventDefault();
		onmove?.(table, clamp(table.x + step[0]), clamp(table.y + step[1]));
	}
</script>

<div bind:this={room} class="room relative w-full overflow-hidden rounded-lg border border-neutral-300 bg-surface">
	{#each tables as table (table.id)}
		{@const size = tableSize(table, tables.length)}
		{@const taken = count(table)}
		{@const spots = seatSpots(table.shape, Math.min(table.seats, 40), size.w, size.h, size.w > 14 ? 1.3 : 0.9)}
		{@const dot = size.w > 14 ? 1.5 : 1.05}
		<div class="absolute" style:left="{at(table).x}%" style:top="{at(table).y}%">
			{#each spots as spot, i}
				<span
					class="absolute rounded-full border {i < taken ? 'border-primary bg-primary' : 'border-neutral-300 bg-surface'}"
					style:width="{dot}cqw"
					style:height="{dot}cqw"
					style:left="calc({spot.x}cqw - {dot / 2}cqw)"
					style:top="calc({spot.y}cqw - {dot / 2}cqw)"
				></span>
			{/each}
			<svelte:element
				this={still ? 'div' : 'button'}
				type={still ? undefined : 'button'}
				role={still ? undefined : 'button'}
				data-drop={still ? undefined : table.id}
				aria-label={still ? undefined : `${table.name}, ${taken} of ${table.seats} places taken`}
				onpointerdown={(e: PointerEvent) => grab(e, table)}
				onkeydown={(e: KeyboardEvent) => press(e, table)}
				onclick={() => !dragged && onpick?.(table)}
				class="spot absolute flex flex-col items-center justify-center border-2 text-center leading-tight focus:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-1 {placing && !still
					? 'border-primary bg-primary-lighter'
					: taken > table.seats
						? 'border-warning bg-warning-light'
						: 'border-neutral-300 bg-neutral-50'}"
				style="width: {size.w}cqw; height: {size.h}cqw; left: {-size.w / 2}cqw; top: {-size.h / 2}cqw; border-radius: {table.shape === 'round' ? '50%' : '1cqw'}; font-size: clamp(9px, {Math.min(size.w * 0.13, 1.7)}cqw, 16px)"
			>
				<span class="max-w-full overflow-hidden px-0.5 font-semibold text-neutral-900 {size.h > size.w / 2 ? 'line-clamp-2' : 'truncate'}">{table.name}</span>
				<span class="text-neutral-600">{taken}/{table.seats}</span>
			</svelte:element>
		</div>
	{/each}
</div>

<style>
	.room {
		aspect-ratio: 4 / 3;
		container-type: inline-size;
	}
	button.spot {
		cursor: grab;
		touch-action: none;
	}
	.spot:global([data-over]) {
		background: var(--color-primary-light);
		border-color: var(--color-primary);
	}
</style>
