<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import type { Attendee, Event, EventQuestion, OpenReply, RepliesOverview } from '#lib/types/index.js';
	import Badge from '#lib/components/ui/Badge.svelte';
	import EmailReplyCard from '#lib/components/EmailReplyCard.svelte';

	interface Props {
		event: Event;
		overview: RepliesOverview;
		questions: EventQuestion[];
		/** An answer was entered for this guest. */
		onentered: (attendee: Attendee) => void;
		/** Loads the answers again. */
		onreload: () => Promise<void>;
	}

	let { event, overview = $bindable(), questions, onentered, onreload }: Props = $props();

	type Tab = 'clear' | 'look' | 'messages' | 'done';

	const isMessage = (r: OpenReply) => r.reasons.includes('message');
	const health = (r: OpenReply) => r.reasons.includes('health');

	// An allergy comes first, wherever it stands.
	const groups = $derived.by(() => {
		const first = (list: OpenReply[]) => [...list.filter(health), ...list.filter((r) => !health(r))];
		return {
			clear: overview.open.filter((r) => r.clear),
			look: first(overview.open.filter((r) => !r.clear && !isMessage(r))),
			messages: first(overview.open.filter((r) => !r.clear && isMessage(r)))
		};
	});
	const tabs = $derived<{ id: Tab; label: string; count: number; health: number }[]>([
		{ id: 'look', label: 'To check', count: groups.look.length, health: groups.look.filter(health).length },
		{ id: 'clear', label: 'Clear', count: groups.clear.length, health: 0 },
		{ id: 'messages', label: 'Messages', count: groups.messages.length, health: groups.messages.filter(health).length },
		{ id: 'done', label: 'Done', count: overview.done.length, health: 0 }
	]);

	const firstTab = () => tabs.find((t) => t.count > 0)?.id ?? 'done';
	let tab: Tab = $state(untrack(firstTab));
	let at = $state(0);
	// After an answer was dealt with, the next one takes its place and the focus.
	let moved = $state(false);

	const list = $derived(tab === 'done' ? [] : groups[tab]);
	const card = $derived(list[Math.min(at, list.length - 1)]);
	let section: HTMLElement;

	const intro: Record<Tab, string> = {
		clear: 'These say one plain thing. Accept them one after another.',
		look: 'Something is missing, or needs a closer look. An allergy is not always marked, so read the guest’s words.',
		messages: 'These answer something else than an invitation or a reminder. They change nothing by themselves.',
		done: ''
	};
	const doneLabels: Record<string, string> = { accepted: 'Entered', dismissed: 'Closed, nothing entered' };

	function choose(next: Tab) {
		tab = next;
		at = 0;
		moved = false;
	}

	async function finished(reply: OpenReply, attendee: Attendee | null) {
		const mail = reply.mails[reply.mails.length - 1];
		overview = {
			...overview,
			open: overview.open.filter((r) => r.id !== reply.id),
			done: [{ id: reply.id, name: reply.attendee.name, status: attendee ? 'accepted' : 'dismissed', mail, doneAt: new Date().toISOString() }, ...overview.done]
		};
		if (attendee) onentered(attendee);
		if (list.length === 0) {
			choose(firstTab());
		} else {
			at = Math.min(at, list.length - 1);
			moved = true;
		}
		await tick();
		// A long card before a short one can leave the page below the section.
		if (section.getBoundingClientRect().top < 0) section.scrollIntoView({ block: 'start' });
	}

	async function dismiss(reply: OpenReply) {
		try {
			await api.post(`/replies/event/${event.id}/${reply.id}/dismiss`, { mails: reply.mails.map((m) => m.id) });
			await finished(reply, null);
		} catch (err: unknown) {
			toast.error((err as { message?: string }).message || 'That did not work');
			await onreload();
		}
	}

	function firstWords(r: OpenReply): string {
		const mail = r.mails[r.mails.length - 1];
		return mail.text || mail.subject || 'No text';
	}
</script>

<section bind:this={section} id="replies" class="mb-6 scroll-mt-2 rounded-lg border border-neutral-200 bg-surface shadow-sm" aria-labelledby="replies-title">
	<div class="flex flex-wrap items-center justify-between gap-2 px-4 pt-4 sm:px-6">
		<h2 id="replies-title" class="text-lg font-semibold font-display text-neutral-900">Answers by email</h2>
		{#if overview.open.length > 0}
			<Badge variant="warning">{overview.open.length === 1 ? '1 waits for you' : `${overview.open.length} wait for you`}</Badge>
		{/if}
	</div>

	{#if overview.enabled && overview.mailbox.failing}
		<p class="mx-4 mt-3 rounded-md bg-error-light px-3 py-2 text-sm text-error sm:mx-6" role="alert">
			The mailbox cannot be read at the moment, so new answers do not arrive here. The owner of this site finds the reason in the log.
		</p>
	{:else if !overview.enabled}
		<p class="mt-2 px-4 text-sm text-neutral-600 sm:px-6">This server no longer receives answers by email. These came before.</p>
	{/if}

	{#if overview.open.length + overview.done.length === 0}
		<p class="px-4 py-6 text-center text-sm text-neutral-500 sm:px-6">No answers yet. Guests can answer the invitation and each reminder in their own words.</p>
	{:else}
		<div class="mt-3 flex gap-0.5 overflow-x-auto border-b border-neutral-200 px-2.5 sm:gap-1 sm:px-4" role="tablist" aria-label="Answers by email">
			{#each tabs as t (t.id)}
				<button
					type="button"
					role="tab"
					id="replies-tab-{t.id}"
					aria-selected={tab === t.id}
					aria-controls="replies-panel"
					onclick={() => choose(t.id)}
					class="whitespace-nowrap border-b-2 px-1.5 py-2.5 text-sm sm:px-2.5 font-medium transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary/40 {tab === t.id
						? 'border-primary text-primary'
						: 'border-transparent text-neutral-600 hover:text-neutral-900'}"
				>
					{t.label} <span class="font-mono">{t.count}</span>{#if t.health > 0}<span class="ml-1 rounded-full bg-warning-light px-1.5 py-0.5 text-xs text-neutral-900" title="May be about an allergy or an illness">! {t.health}</span>{/if}
				</button>
			{/each}
		</div>

		<div id="replies-panel" role="tabpanel" aria-labelledby="replies-tab-{tab}" class="px-4 py-4 sm:px-6">
			{#if tab === 'done'}
				{#if overview.done.length === 0}
					<p class="py-4 text-center text-sm text-neutral-500">Nothing yet.</p>
				{:else}
					<ul class="max-h-96 divide-y divide-neutral-200 overflow-y-auto">
						{#each overview.done as item (item.id)}
							<li class="py-3">
								<div class="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
									<p class="text-sm font-medium text-neutral-900 break-words">{item.name}{#if item.entered}<span class="font-normal text-neutral-600">: {item.entered}</span>{/if}</p>
									<p class="text-xs text-neutral-500">{doneLabels[item.status] ?? item.status}, {formatDateTime(item.doneAt)}</p>
								</div>
								{#if item.mail.text}
									<blockquote class="mt-1.5 border-l-2 border-neutral-200 pl-3 text-sm text-neutral-700 whitespace-pre-wrap break-words">{item.mail.text}</blockquote>
								{/if}
							</li>
						{/each}
					</ul>
					<p class="mt-3 text-xs text-neutral-500">The words of the guests are erased {overview.keepDays} days after an answer is done. To correct an answer, edit the guest in the list of attendees.</p>
				{/if}
			{:else if card}
				<div class="mb-3 flex items-center justify-between gap-3">
					<p class="text-sm text-neutral-600">{intro[tab]}</p>
					{#if list.length > 1}
						<div class="flex flex-shrink-0 items-center gap-1">
							<button type="button" onclick={() => { at = (Math.min(at, list.length - 1) + list.length - 1) % list.length; moved = false; }} aria-label="Previous answer" class="h-9 w-9 rounded-md border border-neutral-300 text-neutral-700 hover:bg-neutral-50 focus:outline-none focus:ring-2 focus:ring-primary/40">&larr;</button>
							<span class="min-w-12 text-center text-sm font-mono text-neutral-600" aria-live="polite">{Math.min(at, list.length - 1) + 1}/{list.length}</span>
							<button type="button" onclick={() => { at = (Math.min(at, list.length - 1) + 1) % list.length; moved = false; }} aria-label="Next answer" class="h-9 w-9 rounded-md border border-neutral-300 text-neutral-700 hover:bg-neutral-50 focus:outline-none focus:ring-2 focus:ring-primary/40">&rarr;</button>
						</div>
					{/if}
				</div>
				{#key card.attendee.updatedAt + card.mails.map((m) => m.id).join()}
					<EmailReplyCard {event} {card} {questions} focus={moved} steady={tab === 'clear'} onaccepted={(a) => finished(card, a)} onfailed={onreload} onclose={() => dismiss(card)} />
				{/key}
				{#if list.length > 1}
					<details class="mt-4 border-t border-neutral-200 pt-3">
						<summary class="cursor-pointer text-sm text-primary hover:text-primary-hover">All {list.length} in this list</summary>
						<ul class="mt-2 max-h-80 divide-y divide-neutral-200 overflow-y-auto">
							{#each list as r, i (r.id)}
								<li>
									<button
										type="button"
										onclick={() => { at = i; moved = false; section.scrollIntoView({ block: 'start' }); }}
										aria-current={r === card}
										class="block w-full px-2 py-2 text-left hover:bg-neutral-50 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-primary/40 {r === card ? 'bg-primary-lighter' : ''}"
									>
										<span class="flex items-baseline gap-2 text-sm font-medium text-neutral-900">{r.attendee.name}{#if health(r)}<span class="rounded-full bg-warning-light px-1.5 text-xs font-normal">allergy or illness</span>{/if}</span>
										<span class="block truncate text-xs text-neutral-600">{firstWords(r)}</span>
									</button>
								</li>
							{/each}
						</ul>
					</details>
				{/if}
			{:else}
				<p class="py-4 text-center text-sm text-neutral-500">Nothing waits here.</p>
			{/if}
		</div>
	{/if}
</section>
