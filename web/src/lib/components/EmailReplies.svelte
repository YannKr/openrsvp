<script lang="ts">
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import type { Event, EventQuestion, RepliesOverview } from '#lib/types/index.js';
	import Badge from '#lib/components/ui/Badge.svelte';
	import EmailReplyCard from '#lib/components/EmailReplyCard.svelte';

	interface Props {
		event: Event;
		overview: RepliesOverview;
		questions: EventQuestion[];
		/** Loads the replies and the guest list again. */
		onchange: () => Promise<void>;
	}

	let { event, overview, questions, onchange }: Props = $props();

	let showDone = $state(false);

	const doneLabels: Record<string, string> = { settled: 'Entered by itself', accepted: 'You entered it', dismissed: 'Nothing entered' };

	async function close(id: string) {
		try {
			await api.post(`/replies/event/${event.id}/${id}/dismiss`);
			toast.success('Done');
		} catch (err: unknown) {
			toast.error((err as { message?: string }).message || 'That did not work');
		}
		await onchange();
	}
</script>

<section id="replies" class="mb-6 scroll-mt-4 rounded-lg border border-neutral-200 bg-surface shadow-sm" aria-labelledby="replies-title">
	<div class="flex flex-wrap items-center justify-between gap-2 border-b border-neutral-200 px-4 py-4 sm:px-6">
		<h2 id="replies-title" class="text-lg font-semibold font-display text-neutral-900">Answers by email</h2>
		{#if overview.open.length > 0}
			<Badge variant="warning">{overview.open.length === 1 ? '1 waits for you' : `${overview.open.length} wait for you`}</Badge>
		{/if}
	</div>

	{#if overview.enabled && overview.mailbox.failing}
		<p class="border-b border-neutral-200 bg-error-light px-4 py-3 text-sm text-error sm:px-6" role="alert">
			The mailbox cannot be read at the moment, so new answers do not arrive here. The owner of this site finds the reason in the log.
		</p>
	{:else if !overview.enabled}
		<p class="border-b border-neutral-200 px-4 py-3 text-sm text-neutral-600 sm:px-6">This server no longer receives answers by email.</p>
	{/if}

	{#if overview.open.length === 0}
		<p class="px-4 py-6 text-center text-sm text-neutral-500 sm:px-6">
			{overview.done.length === 0 ? 'No answers yet. Guests can answer every email about this event in their own words.' : 'Nothing waits for you.'}
		</p>
	{:else}
		<ul class="divide-y divide-neutral-200">
			{#each overview.open as card (card.id + card.attendee.updatedAt)}
				<li class="px-4 py-5 sm:px-6"><EmailReplyCard {event} {card} {questions} {onchange} onclose={() => close(card.id)} /></li>
			{/each}
		</ul>
	{/if}

	{#if overview.done.length > 0}
		<div class="border-t border-neutral-200 px-4 py-3 sm:px-6">
			<button
				type="button"
				aria-expanded={showDone}
				onclick={() => (showDone = !showDone)}
				class="py-1 text-sm text-primary hover:text-primary-hover underline underline-offset-2"
			>
				{showDone ? 'Hide' : 'Show'} the {overview.done.length} that {overview.done.length === 1 ? 'is' : 'are'} done
			</button>
			{#if showDone}
				<ul class="mt-2 divide-y divide-neutral-200">
					{#each overview.done as item (item.id)}
						<li class="py-3">
							<div class="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
								<p class="text-sm font-medium text-neutral-900 break-words">{item.name}{#if item.entered}<span class="font-normal text-neutral-600">: {item.entered}</span>{/if}</p>
								<p class="text-xs text-neutral-500">{doneLabels[item.status] ?? item.status}, {formatDateTime(item.receivedAt)}</p>
							</div>
							{#if item.text}
								<blockquote class="mt-1.5 border-l-2 border-neutral-200 pl-3 text-sm text-neutral-700 whitespace-pre-wrap break-words">{item.text}</blockquote>
							{/if}
						</li>
					{/each}
				</ul>
				<p class="mt-2 text-xs text-neutral-500">The words of the guests are erased {overview.keepDays} days after an answer is done. To correct an answer, edit the guest in the list below.</p>
			{/if}
		</div>
	{/if}
</section>
