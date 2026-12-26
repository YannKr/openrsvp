<script lang="ts">
	import type { SeatingPlan } from '#lib/seating/store.svelte.js';

	let { seating }: { seating: SeatingPlan } = $props();

	const count = (status: string) => seating.guests.filter((g) => g.status === status).length;
	const options = $derived(
		([['maybe', 'who said maybe'], ['pending', 'who have not answered yet']] as const).filter(
			([status]) => count(status) > 0 || seating.plan.include.includes(status)
		)
	);

	function toggle(status: 'maybe' | 'pending', on: boolean) {
		seating.change(on ? 'Planned for more people' : 'Planned for fewer people', (plan) => ({
			...plan,
			include: on ? [...plan.include, status] : plan.include.filter((s) => s !== status)
		}));
	}
</script>

{#if options.length > 0}
	<fieldset class="space-y-2">
		<legend class="mb-1 text-sm font-medium text-neutral-700">{count('attending')} {count('attending') === 1 ? 'person is' : 'people are'} coming. Plan also for those</legend>
		{#each options as [status, label]}
			<label class="flex cursor-pointer items-center gap-3">
				<input type="checkbox" checked={seating.plan.include.includes(status)} onchange={(e) => toggle(status, e.currentTarget.checked)} class="h-5 w-5 rounded border-neutral-300 text-primary focus:ring-primary/40" />
				<span class="text-sm text-neutral-900">{label} ({count(status)})</span>
			</label>
		{/each}
	</fieldset>
{/if}
