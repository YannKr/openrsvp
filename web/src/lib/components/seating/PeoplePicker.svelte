<script lang="ts">
	import type { Guest } from '#lib/seating/types.js';

	interface Props {
		guests: Guest[];
		picked: string[];
		/** People who cannot be picked now. */
		without?: string[];
		/** How many can be picked. */
		limit?: number;
		id: string;
	}

	let { guests, picked = $bindable(), without = [], limit = 50, id }: Props = $props();

	let search = $state('');
	const most = 60;

	const plain = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
	const found = $derived.by(() => {
		const words = plain(search).split(/\s+/).filter(Boolean);
		return guests
			.filter((g) => !without.includes(g.id) && words.every((w) => plain(`${g.name} ${g.partyName}`).includes(w)))
			.sort((a, b) => a.name.localeCompare(b.name));
	});

	function toggle(person: string) {
		picked = picked.includes(person) ? picked.filter((p) => p !== person) : [...picked, person];
	}
</script>

<label for={id} class="sr-only">Find somebody</label>
<input
	{id}
	type="search"
	bind:value={search}
	placeholder="Find somebody"
	autocomplete="off"
	class="w-full rounded-md border border-neutral-300 bg-surface px-3 py-2.5 text-base text-neutral-900 placeholder:text-neutral-500 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary"
/>
<ul class="mt-2 max-h-64 overflow-y-auto divide-y divide-neutral-100">
	{#each found.slice(0, most) as guest (guest.id)}
		<li>
			<label class="flex min-h-11 cursor-pointer items-center gap-3 px-1 py-1.5">
				<input type="checkbox" checked={picked.includes(guest.id)} disabled={picked.length >= limit && !picked.includes(guest.id)} onchange={() => toggle(guest.id)} class="h-5 w-5 rounded border-neutral-300 text-primary focus:ring-primary/40" />
				<span class="min-w-0 text-sm text-neutral-900 break-words">
					{guest.name}{#if guest.name !== guest.partyName}<span class="text-neutral-500">&nbsp;with {guest.partyName}</span>{/if}
				</span>
			</label>
		</li>
	{:else}
		<li class="py-4 text-center text-sm text-neutral-500">Nobody found.</li>
	{/each}
	{#if picked.length >= limit}
		<li class="py-2 text-center text-xs text-neutral-600">{limit} people is the most for one wish.</li>
	{/if}
	{#if found.length > most}
		<li class="py-2 text-center text-xs text-neutral-500">{found.length - most} more. Type a name to find them.</li>
	{/if}
</ul>
