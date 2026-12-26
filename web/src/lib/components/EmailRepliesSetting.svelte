<script lang="ts">
	import { emailRepliesAvailable, replyModel } from '#lib/stores/config.js';

	interface Props {
		on: boolean;
	}

	let { on = $bindable() }: Props = $props();
</script>

<!-- An event can still have the setting after the owner of the server turned the feature off. -->
{#if $emailRepliesAvailable || on}
	<label class="flex items-start gap-3 cursor-pointer">
		<input type="checkbox" bind:checked={on} class="mt-0.5 rounded border-neutral-300 text-primary focus:ring-primary/40" />
		<div>
			<span class="text-sm text-neutral-700">Let guests answer by email in their own words</span>
			<p class="text-xs text-neutral-500">
				You see what each guest wrote next to a filled-in answer, and accept or correct it. Nothing is entered without you.
				{#if $replyModel === 'local'}
					An AI language model on this site’s own server fills in the answers. Each invitation tells the guests so.
				{:else if $replyModel}
					An AI language model at {$replyModel} fills in the answers. Each invitation tells the guests so.
				{/if}
			</p>
			{#if !$emailRepliesAvailable}
				<p class="text-xs text-neutral-700 mt-1">This server does not receive answers by email at the moment, so this has no effect.</p>
			{/if}
		</div>
	</label>
{/if}
