<script lang="ts">
	interface Props {
		/** People in the party besides the guest. It is -1 while both fields are 0. */
		plusOnes: number;
		childCount: number;
		idPrefix: string;
	}

	let { plusOnes = $bindable(), childCount = $bindable(), idPrefix }: Props = $props();

	const adults = $derived(1 + plusOnes - childCount);

	const inputClass =
		'w-20 rounded-md border border-neutral-300 px-3 py-2.5 text-neutral-900 text-center focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary transition-colors';

	function readCount(e: { currentTarget: HTMLInputElement }): number {
		const value = Math.trunc(e.currentTarget.valueAsNumber);
		return Number.isFinite(value) && value > 0 ? value : 0;
	}

	function setAdults(value: number) {
		plusOnes = value + childCount - 1;
	}

	function setChildCount(value: number) {
		plusOnes = adults + value - 1;
		childCount = value;
	}
</script>

<fieldset>
	<legend class="block text-sm font-medium text-neutral-700 mb-1.5">Who is coming?</legend>
	<div class="flex flex-wrap items-center gap-x-6 gap-y-3">
		<div class="flex items-center gap-3">
			<input
				id="{idPrefix}-adults"
				type="number"
				min="0"
				max="10"
				value={adults}
				oninput={(e) => setAdults(readCount(e))}
				class={inputClass}
			/>
			<label for="{idPrefix}-adults" class="text-sm text-neutral-500">Adults</label>
		</div>
		<div class="flex items-center gap-3">
			<input
				id="{idPrefix}-children"
				type="number"
				min="0"
				max="10"
				value={childCount}
				oninput={(e) => setChildCount(readCount(e))}
				class={inputClass}
			/>
			<label for="{idPrefix}-children" class="text-sm text-neutral-500">Children</label>
		</div>
	</div>
	<p class="mt-1.5 text-xs text-neutral-500">Count everyone in your group, including yourself if you attend.</p>
</fieldset>
