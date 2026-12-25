<script lang="ts">
	/** A small number to change with a thumb. label says what it counts. */
	let { value = $bindable(), min = 1, max = 1000, label }: { value: number; min?: number; max?: number; label: string } = $props();

	function set(n: number) {
		if (Number.isFinite(n)) value = Math.min(max, Math.max(min, Math.trunc(n)));
	}
</script>

<div class="flex flex-none items-center" role="group" aria-label={label}>
	<button type="button" class="step rounded-l-md border-r-0" aria-label="{label}: one less" disabled={value <= min} onclick={() => set(value - 1)}>&minus;</button>
	<input
		type="number"
		inputmode="numeric"
		aria-label={label}
		{min}
		{max}
		{value}
		onchange={(e) => { set(e.currentTarget.valueAsNumber); e.currentTarget.value = String(value); }}
		class="h-11 w-11 border border-neutral-300 bg-surface text-center text-base text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary"
	/>
	<button type="button" class="step rounded-r-md border-l-0" aria-label="{label}: one more" disabled={value >= max} onclick={() => set(value + 1)}>+</button>
</div>

<style>
	.step {
		height: 2.75rem;
		width: 2.5rem;
		border-style: solid;
		border-color: var(--color-neutral-300);
		border-top-width: 1px;
		border-bottom-width: 1px;
		color: var(--color-neutral-700);
		font-size: 1.25rem;
	}
	.step:first-child {
		border-left-width: 1px;
	}
	.step:last-child {
		border-right-width: 1px;
	}
	.step:hover:not(:disabled) {
		background: var(--color-neutral-50);
	}
	.step:focus-visible {
		outline: 2px solid var(--color-primary);
		outline-offset: -2px;
	}
	.step:disabled {
		color: var(--color-neutral-300);
	}
	input::-webkit-inner-spin-button {
		appearance: none;
	}
	input {
		appearance: textfield;
	}
</style>
