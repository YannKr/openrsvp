<script lang="ts">
	import { tick, untrack } from 'svelte';
	import type { ApiError } from '#lib/types/index.js';
	import { draftItem, type Draft, type DraftItem } from '#lib/signup/types.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Stepper from './Stepper.svelte';

	interface Props {
		draft: Draft;
		save: (draft: Draft) => Promise<void>;
		cancel: () => void;
	}
	let { draft, save, cancel }: Props = $props();

	let title = $state(untrack(() => draft.title));
	let items = $state(untrack(() => draft.items));
	let details = $state<number[]>(untrack(() => draft.items.filter((i) => i.startsAt || i.note).map((i) => i.key)));
	let saving = $state(false);
	let error = $state('');
	let form: HTMLFormElement;

	const input = 'block w-full rounded-md border border-neutral-300 bg-surface px-3 py-2.5 text-base text-neutral-900 placeholder:text-neutral-400 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary';
	const small = 'min-h-11 min-w-11 rounded-md px-2 text-sm font-medium text-neutral-700 hover:bg-neutral-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:text-neutral-300 disabled:hover:bg-transparent';

	async function add() {
		items.push(draftItem());
		await tick();
		form.querySelector<HTMLInputElement>(`#item-${items.at(-1)!.key}`)?.focus();
	}

	function move(n: number, by: number) {
		const [item] = items.splice(n, 1);
		items.splice(n + by, 0, item);
	}

	const called = (item: DraftItem, n: number) => item.name.trim() || `row ${n + 1}`;

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		// An empty row at the end is no mistake.
		const kept = items.filter((i) => i.id || i.name.trim() || i.note.trim() || i.startsAt);
		saving = true;
		error = '';
		try {
			await save({ ...draft, title, items: $state.snapshot(kept) });
		} catch (err) {
			error = (err as ApiError).message || 'The list could not be saved. Please try again.';
		} finally {
			saving = false;
		}
	}
</script>

<form bind:this={form} onsubmit={submit} class="rounded-lg border border-neutral-200 bg-surface p-4 shadow-sm sm:p-6">
	<label for="list-title" class="mb-1.5 block text-sm font-medium text-neutral-700">Name of the list</label>
	<input id="list-title" type="text" maxlength={200} placeholder="What to bring" bind:value={title} class={input} />

	<div class="mt-5 flex justify-between text-sm font-medium text-neutral-700" aria-hidden="true"><span>What is needed</span><span>How many</span></div>
	<ul class="divide-y divide-neutral-200">
		{#each items as item, n (item.key)}
			<li class="py-3">
				<div class="flex gap-2">
					<input id="item-{item.key}" type="text" maxlength={200} aria-label="Name of row {n + 1}" placeholder="Salad, drinks, set up..." bind:value={item.name} class="{input} min-w-0 flex-1" />
					<Stepper bind:value={item.needed} min={Math.max(1, item.taken)} label="How many of {called(item, n)}" />
				</div>
				{#if details.includes(item.key)}
					<div class="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-4">
						<label class="text-sm text-neutral-700">From<input type="time" bind:value={item.startsAt} class={input} /></label>
						<label class="text-sm text-neutral-700">To<input type="time" bind:value={item.endsAt} class={input} /></label>
						<label class="col-span-2 text-sm text-neutral-700">Note<input type="text" maxlength={500} placeholder="For guests, such as: bring gloves" bind:value={item.note} class={input} /></label>
					</div>
				{/if}
				<div class="-mx-2 flex flex-wrap items-center">
					{#if !details.includes(item.key)}
						<button type="button" class={small} aria-label="Add a time or note to {called(item, n)}" onclick={() => details.push(item.key)}>+ Time or note</button>
					{/if}
					<span class="flex-1"></span>
					<button type="button" class={small} aria-label="Move {called(item, n)} up" disabled={n === 0} onclick={() => move(n, -1)}>&uarr;</button>
					<button type="button" class={small} aria-label="Move {called(item, n)} down" disabled={n === items.length - 1} onclick={() => move(n, 1)}>&darr;</button>
					{#if item.taken}
						<span class="px-2 text-sm text-neutral-600">{item.taken} taken</span>
					{:else}
						<button type="button" class={small} aria-label="Remove {called(item, n)}" disabled={items.length === 1} onclick={() => items.splice(n, 1)}>Remove</button>
					{/if}
				</div>
			</li>
		{/each}
	</ul>
	<Button variant="outline" class="min-h-11 w-full sm:w-auto" onclick={add}>Add another</Button>
	{#if items.some((i) => details.includes(i.key))}
		<p class="mt-3 text-sm text-neutral-600">Times are on the day of the event.</p>
	{/if}

	{#if error}<p role="alert" class="mt-4 rounded-md border border-error/20 bg-error-light px-4 py-3 text-sm text-error">{error}</p>{/if}
	<div class="mt-5 flex gap-3">
		<Button type="submit" class="min-h-11 flex-1 sm:flex-none" loading={saving}>Save list</Button>
		<Button variant="outline" class="min-h-11" onclick={cancel}>Cancel</Button>
	</div>
</form>
