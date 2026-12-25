<script lang="ts" module>
	import { passphraseProblem, suggestPassphrase } from './protocol.js';

	/**
	 * What the host has chosen. The page keeps it, not this component: the fields
	 * come and go, and a passphrase that somebody wrote down must stay the same.
	 */
	export interface PassphraseChoice {
		own: boolean;
		random: string;
		typed: string;
		repeated: string;
	}

	export const newChoice = (): PassphraseChoice => ({ own: false, random: suggestPassphrase(), typed: '', repeated: '' });

	export const chosen = (c: PassphraseChoice) => (c.own ? c.typed : c.random);

	export const isValid = (c: PassphraseChoice, title: string) => !c.own || (!passphraseProblem(c.typed, title) && c.typed === c.repeated);
</script>

<script lang="ts">
	import Input from '#lib/components/ui/Input.svelte';
	import { toast } from '#lib/stores/toast.js';
	import { copyText } from '#lib/utils/clipboard.js';

	interface Props {
		choice: PassphraseChoice;
		title: string;
		/** Set after somebody tried to go on. */
		checked: boolean;
	}

	let { choice = $bindable(), title, checked }: Props = $props();

	async function copy() {
		try {
			await copyText(choice.random);
			toast.success('Passphrase copied');
		} catch {
			toast.error('Could not copy. Please write it down.');
		}
	}

	const textButton = 'py-1 text-sm text-primary underline underline-offset-2 hover:text-primary-hover';
</script>

<div class="space-y-4">
	{#if choice.own}
		<Input
			label="Passphrase"
			name="passphrase"
			type="password"
			bind:value={choice.typed}
			error={checked ? passphraseProblem(choice.typed, title) : ''}
			helper="At least four words chosen at random. Somebody who steals the database can try out very many guesses."
			required
		/>
		<Input
			label="Repeat the passphrase"
			name="passphrase-again"
			type="password"
			bind:value={choice.repeated}
			error={checked && choice.repeated !== choice.typed ? 'The two are not the same' : ''}
			required
		/>
		<button type="button" class={textButton} onclick={() => (choice.own = false)}>Use the random passphrase instead</button>
	{:else}
		<div>
			<p class="text-sm font-medium text-neutral-700">Your passphrase</p>
			<p class="mt-1 break-words rounded-md bg-neutral-50 px-3 py-2 font-mono text-neutral-900" data-testid="passphrase">{choice.random}</p>
			<p class="mt-1 text-sm text-neutral-500">Made at random on this device. Write it down or keep it in a password manager now.</p>
		</div>
		<div class="flex flex-wrap gap-x-6">
			<button type="button" class={textButton} onclick={copy}>Copy</button>
			<button type="button" class={textButton} onclick={() => (choice.own = true)}>Choose my own</button>
		</div>
	{/if}
</div>
