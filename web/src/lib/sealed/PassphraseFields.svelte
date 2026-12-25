<script lang="ts">
	import Input from '#lib/components/ui/Input.svelte';
	import { passphraseProblem, suggestPassphrase } from './protocol.js';

	interface Props {
		passphrase: string;
		title: string;
		/** Set after somebody tried to go on. */
		checked: boolean;
	}

	let { passphrase = $bindable(), title, checked }: Props = $props();

	let repeated = $state('');
	let visible = $state(false);

	const problem = $derived(passphraseProblem(passphrase, title));

	/** Returns whether the passphrase can be used. */
	export function valid(): boolean {
		return !problem && repeated === passphrase;
	}

	function suggest() {
		passphrase = repeated = suggestPassphrase();
		visible = true;
	}
</script>

<div class="space-y-4">
	<Input
		label="Passphrase"
		name="passphrase"
		type={visible ? 'text' : 'password'}
		bind:value={passphrase}
		error={checked ? problem : ''}
		helper="At least 12 characters. Somebody who steals the database can try out weak ones, so use several random words."
		required
	/>
	<Input
		label="Repeat the passphrase"
		name="passphrase-again"
		type={visible ? 'text' : 'password'}
		bind:value={repeated}
		error={checked && repeated !== passphrase ? 'The two are not the same' : ''}
		required
	/>
	<div class="flex flex-wrap items-center gap-x-6 gap-y-2">
		<button type="button" class="py-1 text-sm text-primary underline underline-offset-2 hover:text-primary-hover" onclick={suggest}>
			Suggest one
		</button>
		<label class="flex cursor-pointer items-center gap-2 py-1 text-sm text-neutral-700">
			<input type="checkbox" bind:checked={visible} class="rounded border-neutral-300 text-primary focus:ring-primary/40" />
			Show the passphrase
		</label>
	</div>
</div>
