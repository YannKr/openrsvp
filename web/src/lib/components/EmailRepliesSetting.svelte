<script lang="ts">
	import { emailRepliesAvailable, replyModel } from '#lib/stores/config.js';
	import type { EmailReplies } from '#lib/types/index.js';

	interface Props {
		mode: EmailReplies;
		question: boolean;
	}

	let { mode = $bindable(), question = $bindable() }: Props = $props();

	const choices: { value: EmailReplies; label: string; help: string }[] = [
		{ value: 'off', label: 'Off', help: 'Guests use the link in the email.' },
		{ value: 'ask', label: 'I check each answer', help: 'You see what the guest wrote and a filled-in answer to accept or change.' },
		{
			value: 'auto',
			label: 'Enter clear answers by themselves',
			help: 'A plain “Yes, there will be 3 of us” is entered at once, and the guest gets a confirmation. You still check the rest: names, wishes, questions, and everything that may be about an allergy or an illness.'
		}
	];
</script>

<!-- An event can still have the setting after the owner of the server turned the feature off. -->
{#if $emailRepliesAvailable || mode !== 'off'}
	<fieldset class="pt-2">
		<legend class="text-sm font-medium text-neutral-700 mb-1">Answers by email</legend>
		<p class="text-xs text-neutral-500 mb-3">
			Let guests answer an email in their own words, instead of filling in the form.
			{#if $replyModel === 'local'}
				An AI language model on this site’s own server reads the answers. Each email tells the guests so.
			{:else if $replyModel}
				An AI language model at {$replyModel} reads the answers. Each email tells the guests so.
			{/if}
		</p>
		{#if !$emailRepliesAvailable}
			<p class="text-xs text-warning mb-3">This server does not receive answers by email at the moment, so this has no effect.</p>
		{/if}
		<div class="space-y-3">
			{#each choices as choice}
				<label class="flex items-start gap-3 cursor-pointer">
					<input type="radio" name="emailReplies" value={choice.value} bind:group={mode} class="mt-0.5 border-neutral-300 text-primary focus:ring-primary/40" />
					<span>
						<span class="block text-sm text-neutral-700">{choice.label}</span>
						<span class="block text-xs text-neutral-500">{choice.help}</span>
					</span>
				</label>
			{/each}
		</div>
		{#if mode !== 'off'}
			<label class="mt-4 flex items-start gap-3 cursor-pointer">
				<input type="checkbox" bind:checked={question} class="mt-0.5 rounded border-neutral-300 text-primary focus:ring-primary/40" />
				<span>
					<span class="block text-sm text-neutral-700">Ask back once</span>
					<span class="block text-xs text-neutral-500">When it is only unclear whether a guest comes or how many come, the guest gets one short question by email. Never a second one.</span>
				</span>
			</label>
		{/if}
	</fieldset>
{/if}
