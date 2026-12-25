<script lang="ts">
	import { untrack } from 'svelte';
	import type { ApiError } from '#lib/types/index.js';
	import Stepper from './Stepper.svelte';

	interface Props {
		name: string;
		/** The most that can be taken. */
		max: number;
		quantity?: number;
		note?: string;
		/** Who reads the note. */
		noteHelp?: string;
		submit: string;
		save: (quantity: number, note: string) => Promise<void>;
		cancel: () => void;
	}
	let { name, max, quantity = 1, note = '', noteHelp = '', submit, save, cancel }: Props = $props();

	let count = $state(untrack(() => quantity));
	let text = $state(untrack(() => note));
	let saving = $state(false);
	let error = $state('');

	// Others take places while this is open.
	$effect(() => {
		if (count > max && max > 0) count = max;
	});

	async function go(e: SubmitEvent) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			await save(count, text);
		} catch (err) {
			error = (err as ApiError).message || 'That did not work. Please try again.';
		} finally {
			saving = false;
		}
	}
</script>

<form onsubmit={go} class="mt-3 space-y-3">
	{#if max > 1}
		<div class="flex items-center gap-3">
			<Stepper bind:value={count} {max} label="How many of {name}" />
			<span class="text-sm text-neutral-600">of {max}</span>
		</div>
	{/if}
	<label class="block">
		<span class="mb-1 block text-sm text-neutral-700">Note (optional){#if noteHelp}<span class="text-neutral-500">, {noteHelp}</span>{/if}</span>
		<input
			type="text"
			maxlength={500}
			bind:value={text}
			placeholder="For example: potato salad, no nuts"
			class="block w-full rounded-md border border-neutral-300 bg-surface px-3 py-2.5 text-base text-neutral-900 placeholder:text-neutral-400 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary"
		/>
	</label>
	{#if error}<p role="alert" class="text-sm text-error">{error}</p>{/if}
	<div class="flex gap-2">
		<button type="submit" disabled={saving} class="min-h-11 rounded-md bg-primary px-4 text-sm font-semibold text-white transition-colors hover:bg-primary-hover focus:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 disabled:opacity-50">{saving ? 'Saving...' : submit}</button>
		<button type="button" onclick={cancel} class="min-h-11 rounded-md border border-neutral-300 px-4 text-sm font-medium text-neutral-700 hover:bg-neutral-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary">Cancel</button>
	</div>
</form>
