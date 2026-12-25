<script lang="ts">
	import { replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import { newMember, partyPayload, type PartyMember } from '#lib/utils/party.js';
	import EventDescription from '#lib/components/EventDescription.svelte';
	import PartyEditor from '#lib/components/PartyEditor.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import Textarea from '#lib/components/ui/Textarea.svelte';
	import {
		fromBase64, invitationPath, limits, newGuest, openCopy, openDetails, ownPath, parseFragment, readKeys, sealReply, SealError, toBase64,
		type Details, type EventKeys, type GuestKeys, type OwnLink, type Reply
	} from '#lib/sealed/protocol.js';
	import { digest, explain, guestMemory, isOlder, unavailable } from '#lib/sealed/store.js';

	const eventId = page.params.eventId!;
	const path = `/sealed/public/${eventId}`;

	let problem = $state('');
	let details: Details | undefined = $state.raw();
	let closed = $state(false);
	/** What the server shows less of than this browser saw before. */
	let older = $state({ invitation: false, answer: false, gone: false });
	let guest: GuestKeys | undefined = $state.raw();
	/** The secret of the invitation link, which each new answer needs. */
	let invitation: Uint8Array<ArrayBuffer> | undefined;
	let remembered = $state(false);
	let forgotten = $state(false);
	let editing = $state(true);
	let sent = $state(false);
	let busy = $state(false);

	let name = $state('');
	let nameError = $state('');
	let status = $state<Reply['status']>('attending');
	let members: PartyMember[] = $state([newMember()]);
	let dietaryNotes = $state('');
	let contact = $state('');
	let note = $state('');
	let sentAt = $state('');
	/** What is too long, for the field below the message and for the people. */
	let errors = $state({ contact: '', note: '', people: '' });
	/** An answer that this browser or this guest gave meanwhile somewhere else. */
	let rival: { guest: GuestKeys; reply: Reply; same: boolean } | undefined = $state.raw();

	const ownUrl = $derived(guest ? window.location.origin + ownPath(eventId, guest) : '');

	const options: { value: Reply['status']; label: string }[] = [
		{ value: 'attending', label: "I'll be there" },
		{ value: 'maybe', label: 'Maybe' },
		{ value: 'declined', label: "Can't make it" }
	];

	function fill(reply?: Reply) {
		name = reply?.name ?? '';
		status = reply?.status ?? 'attending';
		members = reply?.people.length ? reply.people.map((p, i) => newMember(i === 0 ? { ...p, dietaryNotes: '' } : p)) : [newMember()];
		dietaryNotes = reply?.people[0]?.dietaryNotes ?? '';
		contact = reply?.contact ?? '';
		note = reply?.note ?? '';
		sentAt = reply?.sentAt ?? '';
	}

	const closedByHost = (d: Details) => d.cancelled || (!!d.rsvpDeadline && Date.parse(d.rsvpDeadline) < Date.now());

	/** Loads the guest's copy of their answer, or returns undefined if there is none. */
	async function loadOwn(event: EventKeys, own: OwnLink) {
		const answer = await api.get<{ data: { seq: number; copy: string } }>(`${path}/replies/${own.slot}`).catch((err) => {
			if (err.status === 404) return undefined;
			throw err;
		});
		if (!answer) return undefined;
		const { seq, copy } = answer.data;
		if (!Number.isSafeInteger(seq)) throw new SealError('damaged record', 'damaged');
		return { ...(await openCopy(event, own, seq, copy)), seen: [seq, await digest(copy)] as [number, string] };
	}

	async function load() {
		problem = unavailable();
		if (problem) return;
		const fragment = parseFragment(window.location.hash);
		if (!fragment) {
			problem = 'This link is not complete. The part after the # is missing or was cut off, and nothing can be opened without it. Please ask the host to send you the whole link.';
			return;
		}
		try {
			const { data } = await api.get<{ data: { keys: string; details: string; closed: boolean } }>(path);
			// The ID in the address is the hash of the keys, so the server cannot
			// show others.
			const event = await readKeys(data.keys, eventId);
			const memory = guestMemory.get(eventId);
			const known = memory.own;
			let own: OwnLink | undefined;
			if (fragment.kind === 'own') own = fragment;
			else {
				invitation = fragment.link;
				own = known && { slot: known.slot, secret: fromBase64(known.secret) };
			}
			const mine = own && (await loadOwn(event, own));
			if (!mine && fragment.kind === 'own') {
				problem = 'This server has no answer for this link. The host may have deleted it. Please ask the host.';
				return;
			}
			const link = mine?.guest.link ?? invitation!;
			const opened = await openDetails(event, link, data.details);
			const seen: [number, string] = [opened.rev, await digest(data.details)];
			const same = known && known.slot === own?.slot ? known : undefined;
			older = {
				invitation: isOlder(seen, memory.details),
				answer: !!mine && isOlder(mine.seen, same?.sent),
				gone: !mine && !!same?.sent
			};
			if (!older.invitation) guestMemory.update(eventId, { details: seen });

			invitation = link;
			guest = mine ? { ...mine.guest, seq: Math.max(mine.guest.seq, same?.used ?? 0) } : await newGuest(event, link);
			// Remembers an answer that this guest sent from another device, too.
			if (mine && same && !older.answer) guestMemory.update(eventId, { own: { ...same, used: guest.seq, sent: mine.seen } });
			remembered = !!mine && guestMemory.get(eventId).own?.slot === guest.slot;
			editing = !mine;
			fill(mine?.reply);
			details = opened;
			closed = data.closed === true || closedByHost(opened);
		} catch (err) {
			problem = err instanceof SealError
				? `This invitation cannot be opened. The link is damaged, or this server showed something that the host did not write. (${err.message})`
				: explain(err, 'This page could not be loaded. Please try again.');
		}
	}

	onMount(() => {
		load();
		// Another link in the same tab changes only what follows the #.
		const again = () => window.location.reload();
		window.addEventListener('hashchange', again);
		return () => window.removeEventListener('hashchange', again);
	});

	async function send(reply: Reply) {
		const locked = await sealReply(guest!, reply);
		// Each number is used once, also if sending fails: the server may have
		// kept the answer all the same.
		guest = { ...guest!, seq: locked.seq };
		// Another guest's link that is opened here does not replace the one of
		// the guest who uses this browser.
		const known = guestMemory.get(eventId).own;
		const mine = !known?.sent || known.slot === guest.slot;
		const own = { slot: guest.slot, secret: toBase64(guest.secret), used: locked.seq, sent: known?.slot === guest.slot ? known.sent : undefined };
		if (mine) guestMemory.update(eventId, { own });
		await api.put(`${path}/replies/${guest.slot}`, locked);
		remembered = mine && guestMemory.update(eventId, { own: { ...own, sent: [locked.seq, await digest(locked.copy)] } });
	}

	/** Looks for an answer that another tab of this browser has sent since this page was loaded. */
	async function findRival() {
		const known = guestMemory.get(eventId).own;
		if (!known || known.slot === guest!.slot) return undefined;
		const other = await loadOwn(guest!.event, { slot: known.slot, secret: fromBase64(known.secret) });
		return other && { guest: { ...other.guest, seq: Math.max(other.guest.seq, known.used) }, reply: other.reply, same: false };
	}

	const tooLong = (text: string, max: number) => (text.length > max ? `Please use at most ${max} characters. This has ${text.length}.` : '');

	/** Sends the answer. asAnother: the host's list shall have it beside the one from the other tab. */
	async function submit(asAnother = false) {
		nameError = name.trim() ? tooLong(name.trim(), limits.name) : 'Please enter your name';
		const people = status === 'declined' ? [] : partyPayload(members, false).people.map(({ name, child, dietaryNotes: diet }, i) => ({
			name, child, dietaryNotes: i === 0 ? dietaryNotes.trim() : diet
		}));
		const long = people.findIndex((p) => p.name.length > limits.name || p.dietaryNotes.length > limits.dietaryNotes);
		errors = {
			contact: tooLong(contact.trim(), limits.contact),
			note: note.trim().length > limits.note ? 'Please shorten the message, so that nothing of it gets lost.' : '',
			people: long < 0 ? '' : `Please shorten what you wrote for ${long === 0 ? 'the first person' : people[long].name.slice(0, 40) || `guest ${long + 1}`}: a name can have at most ${limits.name} characters, a diet note at most ${limits.dietaryNotes}.`
		};
		if (nameError || errors.contact || errors.note || errors.people || !guest) {
			toast.error('Please check the marked fields. Nothing was sent yet.');
			return;
		}
		busy = true;
		const reply: Reply = { name: name.trim(), status, people, contact: contact.trim(), note: note.trim(), sentAt: new Date().toISOString() };
		try {
			// Two tabs with an empty form would make two guests of one.
			rival = guest.seq === 0 && !asAnother ? await findRival() : undefined;
			if (rival) return;
			try {
				await send(reply);
			} catch (err) {
				if ((err as { status?: number }).status !== 409) throw err;
				const newest = await loadOwn(guest.event, guest);
				if (!newest) throw err;
				rival = { guest: { ...newest.guest, seq: Math.max(newest.guest.seq, guest.seq) }, reply: newest.reply, same: true };
				return;
			}
			older = { ...older, answer: false, gone: false };
			sentAt = reply.sentAt;
			editing = forgotten = false;
			sent = true;
			window.scrollTo(0, 0);
		} catch (err) {
			toast.error(explain(err, 'No answer from the server, so your answer may or may not have arrived. Please send it again: it counts only once.'));
		} finally {
			busy = false;
		}
	}

	function replaceRival() {
		guest = rival!.guest;
		rival = undefined;
		return submit();
	}

	/** Lets somebody else answer on the same device. */
	async function another() {
		if (!confirm(`Have you kept the link of ${name || 'this guest'}? Without it, nobody can change this answer any more.`)) return;
		if (remembered) guestMemory.update(eventId, { own: undefined });
		await replaceState(invitationPath(eventId, invitation!), {});
		guest = await newGuest(guest!.event, invitation!);
		remembered = sent = false;
		editing = forgotten = true;
		older = { ...older, answer: false, gone: false };
		fill();
	}

	async function copyOwn() {
		try {
			await copyText(ownUrl);
			toast.success('Link copied');
		} catch {
			toast.error('Could not copy');
		}
	}

	const card = 'rounded-xl border border-neutral-200 bg-surface p-5 shadow sm:p-6';
	const textButton = 'py-1 text-sm text-primary underline underline-offset-2 hover:text-primary-hover';
</script>

<svelte:head>
	<title>Invitation -- OpenRSVP</title>
</svelte:head>

<main class="mx-auto min-h-screen max-w-[640px] space-y-5 px-4 py-8 sm:py-12">
	{#if problem}
		<div class={card} role="alert">
			<h1 class="font-display text-xl font-bold text-neutral-900">This invitation does not open</h1>
			<p class="mt-2 text-sm text-neutral-700">{problem}</p>
		</div>
	{:else if !details || !guest}
		<div class="flex justify-center py-24"><Spinner size="lg" class="text-primary" /></div>
	{:else}
		<header class="{card} text-center">
			<p class="text-sm font-medium text-primary">You're invited</p>
			<h1 class="mt-1 break-words font-display text-3xl font-bold text-neutral-900">{details.title}</h1>
			<p class="mt-3 text-neutral-700">{formatDateTime(details.eventDate, details.timezone)}</p>
			{#if details.endDate}<p class="text-sm text-neutral-600">until {formatDateTime(details.endDate, details.timezone)}</p>{/if}
			{#if details.location}<p class="mt-2 break-words font-medium text-neutral-900">{details.location}</p>{/if}
			{#if details.cancelled}
				<p class="mt-4 rounded-md bg-error-light px-4 py-3 text-sm font-medium text-error" role="status">The host has cancelled this event.</p>
			{/if}
			{#if older.invitation}
				<p class="mt-4 rounded-md bg-warning-light px-4 py-3 text-sm text-neutral-900" role="alert">
					This server shows an older version of the invitation than you saw before. Please ask the host if the place and the time are still right.
				</p>
			{/if}
		</header>

		<EventDescription text={details.description} />

		{#if older.answer || older.gone}
			<p class="rounded-xl bg-warning-light px-5 py-4 text-sm text-neutral-900" role="alert">
				{#if older.gone}
					This server no longer has your answer. The host may have deleted it. Please ask the host before you answer again.
				{:else}
					This server shows an older answer than you sent. Please send it again, and ask the host what arrived.
				{/if}
			</p>
		{/if}
		{#if forgotten}
			<p class="rounded-xl bg-neutral-100 px-5 py-4 text-sm text-neutral-700" role="status">
				The answer from before is no longer on this page. The history of this browser may still have its link. On a shared device,
				delete the history too.
			</p>
		{/if}

		{#if !editing}
			<section class={card}>
				<h2 class="font-display text-lg font-semibold text-neutral-900">{sent ? 'Your answer is on its way to the host' : 'Your answer'}</h2>
				<p class="mt-1 text-sm text-neutral-700">
					<span class="font-medium">{name}</span>: {options.find((o) => o.value === status)!.label}{#if status !== 'declined' && members.length > 1},
						{members.length} people{/if}
				</p>
				{#if !Number.isNaN(Date.parse(sentAt))}<p class="mt-1 text-xs text-neutral-500">Sent {formatDateTime(sentAt)}</p>{/if}
				{#if !closed}<Button class="mt-4" variant="outline" onclick={() => { editing = true; sent = false; }}>Change my answer</Button>{/if}
				<div class="mt-5 border-t border-neutral-200 pt-4">
					<h3 class="text-sm font-semibold text-neutral-900">Keep your own link</h3>
					<p class="mt-1 text-sm text-neutral-600">
						It is the only way to change your answer on another device or when this browser forgets it, and nobody can send it to you again. Do not pass it on: who has
						it can read and change your answer.
					</p>
					<textarea readonly rows="3" aria-label="Your own link" value={ownUrl} class="mt-3 block w-full resize-none break-all rounded-md border border-neutral-300 bg-neutral-50 px-3 py-2 font-mono text-xs text-neutral-700"></textarea>
					<Button class="mt-3" onclick={copyOwn}>Copy My Link</Button>
					{#if !remembered}
						<p class="mt-3 rounded-md bg-warning-light px-4 py-3 text-sm text-neutral-900">
							This browser does not remember your link. Copy it now, or you cannot change your answer later.
						</p>
					{/if}
				</div>
				{#if !closed}
					<div class="mt-5 border-t border-neutral-200 pt-4 text-sm text-neutral-600">
						{#if remembered}This browser remembers your link.{/if}
						<button type="button" class={textButton} onclick={another}>Forget it here and answer for somebody else</button>
					</div>
				{/if}
			</section>
		{:else if closed}
			<section class="{card} text-sm text-neutral-700">
				{closedByHost(details) ? 'This event takes no more answers.' : 'This server says that the event takes no more answers.'} Please contact the host.
			</section>
		{:else}
			<form onsubmit={(e) => { e.preventDefault(); submit(); }} class="{card} space-y-5" novalidate>
				<h2 class="font-display text-lg font-semibold text-neutral-900">Will you come?</h2>
				<Input label="Your Name" name="name" bind:value={name} error={nameError} required />
				<fieldset>
					<legend class="sr-only">Will you come?</legend>
					<div class="grid grid-cols-3 gap-2 sm:gap-3">
						{#each options as option}
							<label
								class="flex min-h-12 cursor-pointer items-center justify-center rounded-md border px-2 py-3 text-center text-sm font-medium transition-colors focus-within:ring-2 focus-within:ring-primary/40 {status === option.value
									? 'border-primary bg-primary-lighter text-primary'
									: 'border-neutral-300 text-neutral-600 hover:bg-neutral-50'}"
							>
								<input type="radio" name="status" value={option.value} bind:group={status} class="sr-only" />
								{option.label}
							</label>
						{/each}
					</div>
				</fieldset>
				{#if status !== 'declined'}
					<PartyEditor bind:members guestName={name} bind:dietaryNotes countChildren idPrefix="sealed" limited={false} />
					{#if errors.people}<p class="text-sm text-error">{errors.people}</p>{/if}
				{/if}
				<Input label="How the host can reach you (optional)" name="contact" bind:value={contact} error={errors.contact} helper="For example a phone number. This event sends no email." />
				<Textarea label="Message to the host (optional)" name="note" bind:value={note} rows={3} error={errors.note} />
				<p class="!mt-1 text-xs {note.length > limits.note ? 'text-error' : 'text-neutral-500'}">{note.length} of {limits.note} characters</p>
				{#if rival}
					<div class="rounded-md bg-warning-light px-4 py-3 text-sm text-neutral-900" role="alert">
						<p>
							{#if rival.same}Your answer was changed in another tab or on another device:{:else}This browser has already sent an answer for {rival.reply.name}:{/if}
							“{options.find((o) => o.value === rival!.reply.status)!.label}”, {formatDateTime(rival.reply.sentAt)}.
						</p>
						<div class="mt-3 flex flex-wrap gap-2">
							<Button variant="outline" size="sm" loading={busy} onclick={replaceRival}>Replace it</Button>
							{#if rival.same}<Button variant="outline" size="sm" onclick={() => window.location.reload()}>Show it</Button>
							{:else}<Button variant="outline" size="sm" loading={busy} onclick={() => { rival = undefined; submit(true); }}>Send as another guest</Button>{/if}
						</div>
					</div>
				{/if}
				<Button type="submit" size="lg" class="w-full" loading={busy}>{sentAt ? 'Send the change' : 'Send my answer'}</Button>
			</form>
		{/if}

		<details class="px-1 text-sm text-neutral-600">
			<summary class="cursor-pointer">Your answer is locked for the host. What does that mean?</summary>
			<div class="mt-2 space-y-2">
				<p>
					Your browser locks your name, answer, guests, diets, contact and message before it sends them. Only the host has the key. This
					server stores the answer without being able to read it.
				</p>
				<p>
					The server does see that somebody answers, when, from which network address, and the title and date of the event. A dishonest
					server could also hold back your answer, or send your browser an altered page that passes on what you type. If it matters, ask
					the host whether your answer arrived.
				</p>
			</div>
		</details>
	{/if}
</main>
