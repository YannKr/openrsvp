<script lang="ts">
	import { untrack } from 'svelte';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import { isAnswered, newMember, partyLabel, partyMembers, type PartyMember } from '#lib/utils/party.js';
	import type { Event, EventQuestion, OpenReply } from '#lib/types/index.js';
	import Button from '#lib/components/ui/Button.svelte';
	import PartyEditor from '#lib/components/PartyEditor.svelte';
	import PartySizeInput from '#lib/components/PartySizeInput.svelte';
	import QuestionRenderer from '#lib/components/questions/QuestionRenderer.svelte';

	interface Props {
		event: Event;
		card: OpenReply;
		questions: EventQuestion[];
		onchange: () => Promise<void>;
		onclose: () => Promise<void>;
	}

	let { event, card, questions, onchange, onclose }: Props = $props();

	const attendee = $derived(card.attendee);
	const idPrefix = $derived(`reply-${card.id}`);

	// The form starts with what was understood. The card is made anew when the
	// guest writes again.
	const start = untrack(() => card.suggestion);
	let status = $state(start.rsvpStatus);
	let dietaryNotes = $state(start.dietaryNotes);
	let plusOnes = $state(start.plusOnes);
	let childCount = $state(start.children);
	let answers: Record<string, string> = $state({ ...start.answers });
	let members: PartyMember[] = $state(start.people?.length ? start.people.map((p) => newMember(p)) : [newMember()]);
	let nameMembers = $state(!!start.people?.length);
	let saving = $state(false);
	// A suggestion that says everything needs one look. Any other opens the form.
	let editing = $state(untrack(() => !card.status || card.reasons.some((r) => ['count', 'conflict', 'names'].includes(r))));

	const size = $derived(nameMembers ? members.length : plusOnes + 1);
	const children = $derived(nameMembers ? members.filter((m) => m.child).length : childCount);
	const summary = $derived.by(() => {
		const rows = [{ label: 'Answer', value: statuses.find((s) => s.value === status)?.label ?? '' }];
		if (!comes) return rows;
		rows.push({ label: 'People', value: event.childCountEnabled ? partyLabel(size - children, children) : String(size) });
		const others = members.slice(1).filter((m) => m.name || m.dietaryNotes);
		if (nameMembers && others.length) rows.push({ label: 'With', value: others.map((m) => (m.name || 'unnamed') + (m.dietaryNotes ? ` (${m.dietaryNotes})` : '')).join(', ') });
		if (dietaryNotes) rows.push({ label: 'Diet or allergies', value: dietaryNotes });
		for (const q of partyQuestions) if (isAnswered(answers[q.id])) rows.push({ label: q.label, value: answers[q.id] });
		return rows;
	});

	const comes = $derived(status !== 'declined');
	const personQuestions = $derived(event.namedGuestsEnabled ? questions.filter((q) => q.perPerson).map((q) => ({ ...q, required: false })) : []);
	const partyQuestions = $derived(event.namedGuestsEnabled ? questions.filter((q) => !q.perPerson) : questions);

	const statuses = [
		{ value: 'attending', label: 'Comes' },
		{ value: 'maybe', label: 'Maybe' },
		{ value: 'declined', label: "Can't come" }
	];

	const asked: Record<string, string> = {
		coming: 'We asked the guest by email: are you coming? If the answer is clear, it is entered by itself or shown here.',
		count: 'We asked the guest by email: how many are coming? If the answer is clear, it is entered by itself or shown here.'
	};

	const reasons: Record<string, string> = {
		status: 'It is not clear whether the guest comes.',
		count: 'It is not clear how many come.',
		conflict: 'The answer says two things.',
		names: 'It names people. Check that the names are right.',
		more: 'It says more than the form below.',
		question: 'It asks something.',
		spoofed: 'The mail server says that the sender may be false. Ask the guest before you enter this.',
		list: 'It came through a mailing list.',
		robot: 'It looks like an automatic reply.',
		forwarded: 'It was forwarded.',
		files: 'It has attachments. They were not opened. You find them in the mailbox of this site.',
		cut: 'It is very long or was sent to several guests. Look at the whole mail in the mailbox of this site.',
		empty: 'It has no text that could be read. Look at the mail in the mailbox of this site.',
		unread: 'It could not be read by the program.',
		event: 'The event takes no more answers: it is over, cancelled, or past the RSVP deadline.',
		earlier: 'An earlier answer of this guest is still open.',
		less: 'It would remove somebody whom the guest described before.',
		'no-mail': 'The guest unsubscribed, so no confirmation is sent.',
		many: 'This guest sent many answers in one day.'
	};
	const shown = $derived(card.reasons.filter((r) => reasons[r] && !(card.asked && (r === 'status' || r === 'count')) && !(card.health && r === 'more')));

	const mailto = $derived(
		attendee.email ? `mailto:${encodeURIComponent(attendee.email).replace('%40', '@')}?subject=${encodeURIComponent(`Re: ${event.title}`)}` : ''
	);

	function nameEveryone() {
		members = partyMembers({ plusOnes: Math.max(plusOnes, 0), children: childCount });
		nameMembers = true;
	}

	async function accept() {
		if (!status) {
			toast.error('Choose whether the guest is coming');
			return;
		}
		if (comes && !nameMembers && plusOnes < 0) {
			toast.error('Enter at least one adult or child');
			return;
		}
		saving = true;
		const given = Object.fromEntries(Object.entries(answers).filter(([, a]) => isAnswered(a)));
		try {
			await api.post(`/replies/event/${event.id}/${card.id}/accept`, {
				rsvpStatus: status,
				dietaryNotes: dietaryNotes.trim(),
				plusOnes: nameMembers ? members.length - 1 : plusOnes,
				children: nameMembers ? members.filter((m) => m.child).length : childCount,
				people: nameMembers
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
				attendeeUpdatedAt: attendee.updatedAt
			});
			toast.success(`Entered for ${attendee.name}`);
			await onchange();
		} catch (err: unknown) {
			toast.error((err as { message?: string }).message || 'The answer could not be entered');
		} finally {
			saving = false;
		}
	}
</script>

<article aria-label="Answer of {attendee.name}">
	<div class="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
		<h3 class="text-base font-semibold text-neutral-900 break-words min-w-0">{attendee.name}</h3>
		<p class="text-xs text-neutral-500">{formatDateTime(card.mails[card.mails.length - 1].receivedAt)}</p>
	</div>

	{#if card.health}
		<p class="mt-3 rounded-md border border-warning bg-warning-light px-3 py-2 text-sm font-medium text-neutral-900" role="note">
			This may be about an allergy, an illness or a medicine. Read the guest’s own words in full.
		</p>
	{/if}

	{#each card.mails as mail}
		{#if mail.sender}
			<p class="mt-3 rounded-md border border-warning bg-warning-light px-3 py-2 text-sm font-medium text-neutral-900 break-words">From {mail.sender}, which is not the address on your guest list.</p>
		{/if}
		{#if mail.text}
			<blockquote class="mt-3 rounded-md border-l-4 border-primary bg-neutral-50 px-4 py-3 text-base leading-relaxed text-neutral-900 whitespace-pre-wrap break-words">{mail.text}</blockquote>
		{/if}
		{#if mail.quoted}
			<details class="mt-1.5 text-sm" open={!mail.text}>
				<summary class="cursor-pointer py-1 text-neutral-500 hover:text-neutral-700">Text below the answer</summary>
				<p class="mt-1 max-h-60 overflow-y-auto whitespace-pre-wrap break-words border-l-2 border-neutral-200 pl-3 text-xs text-neutral-600">{mail.quoted}</p>
			</details>
		{/if}
	{/each}

	{#if card.asked || shown.length > 0 || card.problem}
		<ul class="mt-3 space-y-1 text-sm text-neutral-600">
			{#if card.asked}<li>{asked[card.asked]}</li>{/if}
			{#each shown as reason}<li>{reasons[reason]}</li>{/each}
			{#if card.problem}<li>The RSVP form does not take it as it is: {card.problem}.</li>{/if}
		</ul>
	{/if}

	<div class="mt-4 rounded-lg border border-neutral-200 p-4 space-y-4">
		<p class="text-sm text-neutral-500">
			{card.status ? 'Suggested answer. Nothing is entered until you accept it.' : 'No suggestion. Choose the answer yourself, or close this if there is nothing to enter.'}
		</p>
		{#if !editing}
			<dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
				{#each summary as row}
					<dt class="text-neutral-500">{row.label}</dt>
					<dd class="font-medium text-neutral-900 break-words min-w-0">{row.value}</dd>
				{/each}
			</dl>
		{:else}
			<fieldset>
				<legend class="sr-only">Is {attendee.name} coming?</legend>
				<div class="flex gap-2">
					{#each statuses as option}
						<label
							class="flex-1 cursor-pointer rounded-md border px-2 py-2.5 text-center text-sm font-medium transition-colors focus-within:ring-2 focus-within:ring-primary/40 {status === option.value
								? 'border-primary bg-primary-lighter text-primary'
								: 'border-neutral-300 text-neutral-600 hover:bg-neutral-50'}"
						>
							<input type="radio" name="{idPrefix}-status" value={option.value} bind:group={status} class="sr-only" />
							{option.label}
						</label>
					{/each}
				</div>
			</fieldset>

			{#if comes}
				{#if nameMembers}
					<PartyEditor bind:members guestName={attendee.name} bind:dietaryNotes bind:answers questions={personQuestions} countChildren={event.childCountEnabled} host {idPrefix} />
				{:else}
					{#if event.childCountEnabled}
						<PartySizeInput bind:plusOnes bind:childCount {idPrefix} />
					{:else}
						<div class="flex items-center gap-3">
							<input
								id="{idPrefix}-size"
								type="number"
								min="1"
								max="21"
								value={plusOnes + 1}
								oninput={(e) => (plusOnes = Math.max(Math.trunc(e.currentTarget.valueAsNumber) || 1, 1) - 1)}
								class="w-20 rounded-md border border-neutral-300 px-3 py-2.5 text-center text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary"
							/>
							<label for="{idPrefix}-size" class="text-sm text-neutral-600">people in all, {attendee.name} included</label>
						</div>
					{/if}
					<div>
						<label for="{idPrefix}-diet" class="block text-sm font-medium text-neutral-700 mb-1.5">Diet or allergies</label>
						<textarea
							id="{idPrefix}-diet"
							rows={2}
							maxlength={500}
							bind:value={dietaryNotes}
							class="block w-full rounded-md border border-neutral-300 px-3 py-2 text-sm text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary"
						></textarea>
					</div>
					<button type="button" onclick={nameEveryone} class="text-sm text-primary hover:text-primary-hover underline underline-offset-2 py-1">Name each person</button>
				{/if}
				{#if partyQuestions.length > 0}
					<QuestionRenderer questions={partyQuestions} bind:answers {idPrefix} optional />
				{/if}
			{/if}
		{/if}

		<div class="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center">
			<Button onclick={accept} loading={saving}>Enter this answer</Button>
			{#if !editing}<Button variant="outline" onclick={() => (editing = true)}>Change it first</Button>{/if}
			<Button variant="outline" onclick={onclose} disabled={saving}>Close without entering</Button>
			{#if mailto}
				<Button variant="ghost" href={mailto}>Write to {attendee.name.split(' ')[0]}</Button>
			{/if}
		</div>
		{#if attendee.email && !card.reasons.includes('no-mail')}
			<p class="text-xs text-neutral-500 break-words">When you enter it, a confirmation goes to {attendee.email}.</p>
		{/if}
	</div>
	{#if card.model}
		<p class="mt-2 text-xs text-neutral-500">The suggestion comes from an AI language model{card.model === 'local' ? ' on this site’s own server' : ` at ${card.model}`}. It can be wrong. The guest’s words above count.</p>
	{/if}
</article>
