<script lang="ts">
	import Input from '#lib/components/ui/Input.svelte';
	import { toast } from '#lib/stores/toast.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { passphraseProblem, suggestPassphrase } from './protocol.js';

	interface Props {
		passphrase: string;
		title: string;
		/** Set after somebody tried to go on. */
		checked: boolean;
	}

	let { passphrase = $bindable(), title, checked }: Props = $props();

	let own = $state(false);
	let repeated = $state('');

	const problem = $derived(own ? passphraseProblem(passphrase, title) : '');

	passphrase = suggestPassphrase();

	/** Returns whether the passphrase can be used. */
	export function valid(): boolean {
		return !problem && (!own || repeated === passphrase);
	}

	function toggle() {
		own = !own;
		repeated = '';
		passphrase = own ? '' : suggestPassphrase();
	}

	async function copy() {
		try {
			await copyText(passphrase);
			toast.success('Passphrase copied');
		} catch {
			toast.error('Could not copy. Please write it down.');
		}
	}

	const textButton = 'py-1 text-sm text-primary underline underline-offset-2 hover:text-primary-hover';
</script>

<div class="space-y-4">
	{#if own}
		<Input
			label="Passphrase"
			name="passphrase"
			type="password"
			bind:value={passphrase}
			error={checked ? problem : ''}
			helper="At least four words chosen at random. Somebody who steals the database can try out very many guesses."
			required
		/>
		<Input
			label="Repeat the passphrase"
			name="passphrase-again"
			type="password"
			bind:value={repeated}
			error={checked && repeated !== passphrase ? 'The two are not the same' : ''}
			required
		/>
		<button type="button" class={textButton} onclick={toggle}>Use a random passphrase instead</button>
	{:else}
		<div>
			<p class="text-sm font-medium text-neutral-700">Your passphrase</p>
			<p class="mt-1 break-words rounded-md bg-neutral-50 px-3 py-2 font-mono text-neutral-900" data-testid="passphrase">{passphrase}</p>
			<p class="mt-1 text-sm text-neutral-500">Made at random on this device. Write it down or keep it in a password manager now.</p>
		</div>
		<div class="flex flex-wrap gap-x-6">
			<button type="button" class={textButton} onclick={copy}>Copy</button>
			<button type="button" class={textButton} onclick={toggle}>Choose my own</button>
		</div>
	{/if}
</div>
