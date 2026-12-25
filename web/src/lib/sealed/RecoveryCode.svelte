<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import { copyText } from '#lib/utils/clipboard.js';
	import { toast } from '#lib/stores/toast.js';

	interface Props {
		code: string;
		/** When it was made, to tell several sheets apart. */
		madeAt: Date;
		title: string;
		confirmLabel: string;
		busy: boolean;
		onconfirm: () => void;
		/** Without it, there is no way back. */
		oncancel?: () => void;
	}

	let { code, madeAt, title, confirmLabel, busy, onconfirm, oncancel }: Props = $props();

	let typed = $state('');
	let wrong = $state(false);

	function confirm(e: SubmitEvent) {
		e.preventDefault();
		wrong = typed.trim().toUpperCase() !== code.slice(-4);
		if (!wrong) onconfirm();
	}

	async function copy() {
		try {
			await copyText(code);
			toast.success('Code copied');
		} catch {
			toast.error('Could not copy. Please write the code down.');
		}
	}
</script>

<div class="space-y-6">
	<div class="recovery-sheet rounded-lg border border-neutral-300 p-5">
		<h2 class="font-display text-lg font-semibold text-neutral-900">Recovery code{title ? ` for “${title}”` : ''}</h2>
		<p class="mt-3 break-words font-mono text-xl font-semibold leading-relaxed tracking-wide text-neutral-900" data-testid="recovery-code">
			{#each code.split('-') as group, i}{i ? '-' : ''}<span class="whitespace-nowrap">{group}</span><wbr />{/each}
		</p>
		<p class="mt-3 text-sm text-neutral-600">
			If you forget the passphrase, this code opens the guest list. Whoever finds it can open the list too, if they can also
			sign in to your account or get at the server's database. Made on {madeAt.toLocaleString()} for {window.location.host}. A newer code replaces
			this one.
		</p>
	</div>
	<div class="flex flex-wrap gap-3">
		<Button variant="outline" onclick={() => window.print()}>Print</Button>
		<Button variant="outline" onclick={copy}>Copy</Button>
	</div>
	<form onsubmit={confirm} class="space-y-6">
		<Input
			label="Type the last four characters of the code"
			name="code-check"
			bind:value={typed}
			error={wrong ? 'These are not the last four characters' : ''}
			helper="This page shows the code only now. Print it or keep it in a password manager first."
			required
		/>
		<div class="flex items-center justify-between border-t border-neutral-200 pt-6">
			{#if oncancel}<Button variant="outline" onclick={oncancel}>Back</Button>{:else}<span></span>{/if}
			<Button type="submit" loading={busy}>{confirmLabel}</Button>
		</div>
	</form>
</div>

<style>
	@media print {
		:global(body *) {
			visibility: hidden;
		}
		.recovery-sheet,
		.recovery-sheet :global(*) {
			visibility: visible;
		}
		.recovery-sheet {
			position: fixed;
			top: 0;
			left: 0;
			right: 0;
		}
	}
</style>
