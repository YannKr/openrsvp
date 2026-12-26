<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import { isAnswered, newMember, partyLabel, partyMembers, type PartyMember } from '#lib/utils/party.js';
	import type { Attendee, Event, EventQuestion, OpenReply } from '#lib/types/index.js';
	import Button from '#lib/components/ui/Button.svelte';
	import PartyEditor from '#lib/components/PartyEditor.svelte';
	import QuestionRenderer from '#lib/components/questions/QuestionRenderer.svelte';

	interface Props {
		event: Event;
		card: OpenReply;
		questions: EventQuestion[];
		/** The card took the place of one that is done, so the focus stays on the button. */
		focus: boolean;
		/** Keeps the buttons in the same place from one card to the next. */
		steady: boolean;
		onaccepted: (attendee: Attendee) => void;
		onfailed: () => Promise<void>;
		onclose: () => void;
	}

	let { event, card, questions, focus, steady, onaccepted, onfailed, onclose }: Props = $props();

	const attendee = $derived(card.attendee);
	const idPrefix = $derived(`reply-${card.id}`);
	const answered = $derived(attendee.rsvpStatus !== 'pending');

	// What is not said stays empty. The card is made anew when the guest writes
	// again.
	const start = untrack(() => card.suggestion);
	let status = $state(start?.rsvpStatus ?? '');
	let size: number | null = $state(start && start.plusOnes !== null ? start.plusOnes + 1 : null);
	let children: number | null = $state(start?.children ?? null);
	let members: PartyMember[] = $state(start?.people?.length ? start.people.map((p) => newMember(p)) : [newMember()]);
	let nameMembers = $state(!!start?.people?.length);
	let dietaryNotes = $state(start?.dietaryNotes ?? '');
	let answers: Record<string, string> = $state({ ...start?.answers });
	// Without a suggestion, the form opens only when the host asks for it.
	let open = $state(!!start);
	let editing = $state(false);
	let saving = $state(false);

	const comes = $derived(status === 'attending' || status === 'maybe');
	const people = $derived(nameMembers ? members.length : size);
	const kids = $derived(nameMembers ? members.filter((m) => m.child).length : children);
	const missing = $derived(
		!status ? 'Choose whether the guest comes' : comes && !people ? 'Choose how many come' : comes && event.childCountEnabled && kids === null && people !== 1 ? 'Choose how many are children' : ''
	);

	const personQuestions = $derived(event.namedGuestsEnabled ? questions.filter((q) => q.perPerson).map((q) => ({ ...q, required: false })) : []);
	const partyQuestions = $derived(event.namedGuestsEnabled ? questions.filter((q) => !q.perPerson) : questions);

	const labels: Record<string, string> = { attending: 'Comes', maybe: 'Maybe', declined: "Can't come", waitlisted: 'On the waitlist', pending: 'No answer yet' };
	const choices = ['attending', 'maybe', 'declined'];

	function peopleLabel(size: number, children: number | null): string {
		if (event.childCountEnabled && children !== null) return partyLabel(size - children, children);
		return size === 1 ? '1 person' : `${size} people`;
	}
	const before = $derived(
		labels[attendee.rsvpStatus] + (attendee.rsvpStatus === 'declined' || !answered ? '' : `, ${peopleLabel(attendee.plusOnes + 1, attendee.children)}`)
	);
	// What the answer turns around has to be seen before it is entered.
	const changes = $derived.by(() => {
		if (!answered || !open || !status) return [];
		const out: string[] = [];
		if (status !== attendee.rsvpStatus) out.push(`changes the answer from “${labels[attendee.rsvpStatus]}” to “${labels[status]}”`);
		if (comes && attendee.rsvpStatus !== 'declined' && people && people !== attendee.plusOnes + 1) out.push(`changes the number of people from ${attendee.plusOnes + 1} to ${people}`);
		if (comes && event.childCountEnabled && attendee.rsvpStatus !== 'declined' && kids !== null && kids !== attendee.children) out.push(`changes the number of children from ${attendee.children} to ${kids}`);
		return out;
	});
	const health = $derived(card.reasons.includes('health'));

	const reasons: Record<string, string> = {
		stale: 'The RSVP was changed after this email was sent, so nothing is suggested.',
		earlier: 'The guest wrote more than once. Only the last email counts for the suggestion.',
		names: 'It names people. Check that the names are right.',
		more: 'It says more than the suggestion.',
		question: 'It asks something.',
		spoofed: 'The mail server says that the sender may be false. Ask the guest before you enter anything.',
		list: 'It came through a mailing list, so nothing is suggested.',
		robot: 'It looks like an automatic reply, so nothing is suggested.',
		forwarded: 'It was forwarded, so nothing is suggested.',
		shared: 'It was sent to several guests, so nothing is suggested.',
		event: 'The event takes no more answers: it is over, cancelled, or past the RSVP deadline.',
		waitlist: 'The guest says yes, but is on the waitlist. They move up when a place is free.',
		less: 'It would remove somebody whom the guest described before.',
		'no-mail': 'The guest wants no email, so no confirmation is sent.'
	};
	const elsewhere: Record<string, string> = {
		cut: 'A part of the email is missing here. Read the whole email in the mailbox of this site.',
		files: 'The email has pictures or files. They were not opened. You find them in the mailbox of this site.',
		unread: 'The email has no text that could be read. Look for it in the mailbox of this site.',
		many: 'This guest sent more than 20 emails in a day. The others are only in the mailbox of this site.'
	};
	const notes = $derived(card.reasons.filter((r) => reasons[r] && !(health && r === 'more')));
	const missingParts = $derived(card.reasons.filter((r) => elsewhere[r]));

	const mailto = $derived(attendee.email ? `mailto:${encodeURIComponent(attendee.email).replace('%40', '@')}?subject=${encodeURIComponent(`Re: ${event.title}`)}` : '');

	let acceptButton: HTMLButtonElement | undefined = $state();
	let since = 0;
	onMount(() => {
		since = Date.now();
		if (focus) acceptButton?.focus({ preventScroll: true });
	});

	const chip = (on: boolean) =>
		`min-w-11 rounded-md border px-3 py-2 text-sm font-medium transition-colors focus:outline-none focus:ring-2 focus:ring-primary/40 ${on ? 'border-primary bg-primary-lighter text-primary' : 'border-neutral-300 text-neutral-700 hover:bg-neutral-50'}`;

	function setSize(value: number) {
		size = value;
		if (children !== null && children >= value) children = null;
		if (value === 1) children = 0;
	}

	function nameEveryone() {
		members = partyMembers({ plusOnes: (size ?? 1) - 1, children: children ?? 0 });
		nameMembers = true;
	}

	/** Opens the form of a card without a suggestion with what is stored. */
	function openForm() {
		status = answered && attendee.rsvpStatus !== 'waitlisted' ? attendee.rsvpStatus : '';
		if (answered && attendee.rsvpStatus !== 'declined') {
			size = attendee.plusOnes + 1;
			children = attendee.children;
		}
		if (attendee.people?.length) {
			members = attendee.people.map((p) => newMember(p));
			nameMembers = true;
		}
		dietaryNotes = attendee.dietaryNotes;
		open = editing = true;
	}

	async function accept() {
		// The second half of a double click must not enter the next answer.
		if (saving || (focus && Date.now() - since < 500)) return;
		if (missing) {
			toast.error(missing);
			return;
		}
		saving = true;
		const given = Object.fromEntries(Object.entries(answers).filter(([, a]) => isAnswered(a)));
		try {
			const result = await api.post<{ data: Attendee }>(`/replies/event/${event.id}/${card.id}/accept`, {
				rsvpStatus: status,
				dietaryNotes: dietaryNotes.trim(),
				plusOnes: comes ? (people ?? 1) - 1 : 0,
				children: comes ? (kids ?? 0) : 0,
				people:
					comes && nameMembers
						? members.map(({ id, name, child, dietaryNotes, answers }, i) => ({
								id,
								name: name.trim(),
								child,
								dietaryNotes: i === 0 ? '' : dietaryNotes.trim(),
								// Answers that nobody gave are not sent, so that the stored ones stay.
								answers: i > 0 && Object.values(answers).some(isAnswered) ? answers : undefined
							}))
						: undefined,
				answers: comes ? given : undefined,
				attendeeUpdatedAt: attendee.updatedAt,
				mails: card.mails.map((m) => m.id)
			});
			onaccepted(result.data);
		} catch (err: unknown) {
			toast.error((err as { message?: string }).message || 'The answer could not be entered');
			// The form stays as the host filled it in, unless the RSVP changed.
			await onfailed();
		} finally {
			saving = false;
		}
	}
</script>

{#snippet warning(text: string)}
	<p class="mt-2 rounded-md border border-warning bg-warning-light px-3 py-2 text-sm font-medium text-neutral-900 break-words" role="note">{text}</p>
{/snippet}

<article aria-label="Answer of {attendee.name}">
	<div class="flex flex-wrap items-baseline justify-between gap-x-4">
		<h3 class="text-base font-semibold text-neutral-900 break-words min-w-0">{attendee.name}</h3>
		<p class="text-xs text-neutral-500">{formatDateTime(card.mails[card.mails.length - 1].sentAt)}</p>
	</div>
	{#if answered}<p class="text-sm text-neutral-600">So far: {before}</p>{/if}

	{#if health}{@render warning('This may be about an allergy, an illness or a medicine. Read the guest’s own words in full.')}{/if}
	{#each missingParts as r}{@render warning(elsewhere[r])}{/each}

	{#each card.mails as mail}
		{#if mail.sender}{@render warning(`From ${mail.sender}, which is not the address on your guest list.`)}{/if}
		{#if mail.text || mail.subject}
			<blockquote class="mt-2 rounded-md border-l-4 border-primary bg-neutral-50 px-4 py-3 text-base leading-relaxed text-neutral-900 whitespace-pre-wrap break-words {steady ? 'h-24 overflow-y-auto' : ''}">{#if mail.subject}<span class="block text-sm text-neutral-600">Subject: {mail.subject}</span>{/if}{mail.text}</blockquote>
		{/if}
	{/each}

	{#if changes.length > 0}{@render warning(`This ${changes.join(', and ')}.`)}{/if}

	{#if notes.length > 0}
		<ul class="mt-2 space-y-1 text-sm text-neutral-600">
			{#each notes as r}<li>{r === 'earlier' && !card.suggestion ? 'The guest wrote more than once, so nothing is suggested. Read all of it.' : reasons[r]}</li>{/each}
		</ul>
	{/if}

	{#if open && !editing}
		<dl class="mt-3 grid grid-cols-[auto_1fr] items-center gap-x-4 gap-y-2 text-sm {steady ? 'min-h-14 content-start' : ''}">
			<dt class="text-neutral-500">Answer</dt>
			<dd class="min-w-0">
				{#if start?.rsvpStatus}
					<span class="font-medium text-neutral-900">{labels[status]}</span>
				{:else}
					<span class="flex flex-wrap gap-2" role="group" aria-label="Is {attendee.name} coming?">
						{#each choices as c}<button type="button" class={chip(status === c)} aria-pressed={status === c} onclick={() => (status = c)}>{labels[c]}</button>{/each}
					</span>
				{/if}
			</dd>
			{#if comes}
				<dt class="text-neutral-500">People</dt>
				<dd class="min-w-0">
					{#if nameMembers || (start && start.plusOnes !== null && (!event.childCountEnabled || start.children !== null))}
						<span class="font-medium text-neutral-900">{peopleLabel(people ?? 1, kids)}</span>
					{:else}
						<span class="flex flex-wrap items-center gap-2" role="group" aria-label="How many people come in all?">
							{#each [1, 2, 3, 4, 5, 6] as n}<button type="button" class={chip(size === n)} aria-pressed={size === n} onclick={() => setSize(n)}>{n}</button>{/each}
							<label class="flex items-center gap-2 text-sm text-neutral-600">
								or
								<input type="number" min="1" max="21" value={size !== null && size > 6 ? size : ''} oninput={(e) => { const n = Math.trunc(e.currentTarget.valueAsNumber); if (n >= 1 && n <= 21) setSize(n); }} aria-label="Another number of people" class="w-16 rounded-md border border-neutral-300 px-2 py-2 text-center text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40" />
							</label>
						</span>
					{/if}
				</dd>
				{#if event.childCountEnabled && !nameMembers && start?.children === null && size !== null && size > 1}
					<dt class="text-neutral-500">Children</dt>
					<dd class="flex min-w-0 flex-wrap gap-2" role="group" aria-label="How many of them are children?">
						{#each Array.from({ length: Math.min(size, 8) }, (_, n) => n) as n}<button type="button" class={chip(children === n)} aria-pressed={children === n} onclick={() => (children = n)}>{n}</button>{/each}
					</dd>
				{/if}
				{#each nameMembers ? members.slice(members[0].name ? 0 : 1).filter((m) => m.name || m.dietaryNotes) : [] as m (m.key)}
					<dt class="text-neutral-500">With</dt>
					<dd class="min-w-0 font-medium text-neutral-900 break-words">{m.name || 'unnamed'}{#if m.dietaryNotes}: {m.dietaryNotes}{/if}</dd>
				{/each}
				{#if dietaryNotes}
					<dt class="text-neutral-500">Diet or allergies</dt>
					<dd class="min-w-0 font-medium text-neutral-900 break-words">{dietaryNotes}</dd>
				{/if}
				{#each partyQuestions.filter((q) => isAnswered(answers[q.id])) as q (q.id)}
					<dt class="text-neutral-500 break-words">{q.label}</dt>
					<dd class="min-w-0 font-medium text-neutral-900 break-words">{answers[q.id]}</dd>
				{/each}
			{/if}
		</dl>
	{/if}

	{#if editing}
		<div class="mt-3 rounded-lg border border-neutral-200 p-4 space-y-4">
			<div class="flex gap-2" role="group" aria-label="Is {attendee.name} coming?">
				{#each choices as c}<button type="button" class="flex-1 {chip(status === c)}" aria-pressed={status === c} onclick={() => (status = c)}>{labels[c]}</button>{/each}
			</div>
			{#if comes}
				{#if nameMembers}
					<PartyEditor bind:members guestName={attendee.name} bind:dietaryNotes bind:answers questions={personQuestions} countChildren={event.childCountEnabled} host {idPrefix} />
				{:else}
					<div class="flex flex-wrap items-center gap-x-6 gap-y-3">
						<label class="flex items-center gap-3 text-sm text-neutral-600">
							<input type="number" min="1" max="21" value={size ?? ''} oninput={(e) => { const n = Math.trunc(e.currentTarget.valueAsNumber); size = n >= 1 ? n : null; }} class="w-20 rounded-md border border-neutral-300 px-3 py-2.5 text-center text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40" />
							people in all
						</label>
						{#if event.childCountEnabled}
							<label class="flex items-center gap-3 text-sm text-neutral-600">
								<input type="number" min="0" max="20" value={children ?? ''} oninput={(e) => { const n = Math.trunc(e.currentTarget.valueAsNumber); children = n >= 0 ? n : null; }} class="w-20 rounded-md border border-neutral-300 px-3 py-2.5 text-center text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40" />
								of them children
							</label>
						{/if}
						<button type="button" onclick={nameEveryone} class="py-1 text-sm text-primary hover:text-primary-hover underline underline-offset-2">Name each person</button>
					</div>
					<div>
						<label for="{idPrefix}-diet" class="block text-sm font-medium text-neutral-700 mb-1.5">Diet or allergies</label>
						<textarea id="{idPrefix}-diet" rows={2} maxlength={500} bind:value={dietaryNotes} class="block w-full rounded-md border border-neutral-300 px-3 py-2 text-sm text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40"></textarea>
					</div>
				{/if}
				{#if partyQuestions.length > 0}
					<QuestionRenderer questions={partyQuestions} bind:answers {idPrefix} optional />
				{/if}
			{/if}
		</div>
	{/if}

	<div class="mt-4 flex flex-wrap items-center gap-2">
		{#if open}
			<button
				bind:this={acceptButton}
				type="button"
				onclick={accept}
				aria-disabled={saving || !!missing}
				class="min-h-11 flex-1 rounded-md bg-primary px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-primary-hover focus:outline-none focus:ring-2 focus:ring-primary focus:ring-offset-2 aria-disabled:opacity-50 sm:flex-none"
			>
				{missing || (saving ? 'Entering…' : 'Enter this answer')}
			</button>
			{#if !editing}<Button variant="outline" class="min-h-11" onclick={() => (editing = true)}>Correct it</Button>{/if}
			<Button variant="ghost" class="min-h-11" onclick={onclose} disabled={saving}>Close without entering</Button>
		{:else}
			<Button class="min-h-11" onclick={onclose}>Done, I have read it</Button>
			<Button variant="outline" class="min-h-11" onclick={openForm}>{answered ? 'Change the RSVP' : 'Enter an answer'}</Button>
		{/if}
		{#if mailto}<Button variant="ghost" class="min-h-11" href={mailto}>Write to {attendee.name.split(' ')[0]}</Button>{/if}
	</div>

	{#each card.mails.filter((m) => m.quoted) as mail}
		<details class="mt-3 text-sm" open={!mail.text}>
			<summary class="cursor-pointer py-1 text-neutral-500 hover:text-neutral-700">Text below the answer</summary>
			<p class="mt-1 max-h-60 overflow-y-auto whitespace-pre-wrap break-words border-l-2 border-neutral-200 pl-3 text-xs text-neutral-600">{mail.quoted}</p>
		</details>
	{/each}
	{#if card.model}
		<p class="mt-2 text-xs text-neutral-500">The suggestion comes from an AI language model{card.model === 'local' ? ' on this site’s own server' : ` at ${card.model}`}. It can be wrong. The guest’s words count.</p>
	{/if}
</article>
