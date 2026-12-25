<script lang="ts">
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
		checkFingerprint, newGuest, openCopy, openDetails, ownFragment, parseFragment, readKeys, sealReply, SealError,
		type Details, type EventKeys, type GuestKeys, type OwnLink, type Reply
	} from '#lib/sealed/protocol.js';
	import { isOlderThanSeen, ownLinks, unavailable } from '#lib/sealed/store.js';

	const path = `/sealed/public/${page.params.token}`;

	let problem = $state('');
	let details: Details | undefined = $state.raw();
	let closed = $state(false);
	let older = $state(false);
	let guest: GuestKeys | undefined = $state.raw();
	/** The secret of the invitation link, which each new answer needs. */
	let invitation: Uint8Array<ArrayBuffer> | undefined;
	let remembered = $state(false);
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

	const ownUrl = $derived(guest && guest.seq > 0 ? `${window.location.origin}/s/${page.params.token}#${ownFragment(guest)}` : '');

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
	}

	/** Loads the guest's copy of their answer, or returns undefined if there is none. */
	async function loadOwn(event: EventKeys, own: OwnLink) {
		const answer = await api.get<{ data: { seq: number; copy: string } }>(`${path}/replies/${own.slot}`).catch((err) => {
			if (err.status === 404) return undefined;
			throw err;
		});
		return answer && openCopy(event, own, answer.data.seq, answer.data.copy);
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
			const event = await readKeys(data.keys);
			let own: OwnLink | undefined = fragment.kind === 'own' ? fragment : undefined;
			if (fragment.kind === 'invitation') {
				checkFingerprint(event, fragment.fingerprint);
				invitation = fragment.link;
				own = ownLinks.get(event.id);
				remembered = !!own;
			}
			const mine = own && (await loadOwn(event, own));
			if (!mine && fragment.kind === 'own') {
				problem = 'There is no answer for this link. The host may have deleted it.';
				return;
			}
			const link = mine?.guest.link ?? invitation!;
			const opened = await openDetails(event, link, data.details);
			older = isOlderThanSeen(event.id, opened.rev);
			invitation = link;
			guest = mine?.guest ?? (await newGuest(event, link));
			editing = !mine;
			fill(mine?.reply);
			details = opened;
			closed = data.closed || opened.cancelled;
		} catch (err) {
			problem = err instanceof SealError
				? `This invitation cannot be opened. The link is damaged, or this server showed something that the host did not write. (${err.message})`
				: (err as { message?: string }).message || 'This page could not be loaded. Please try again.';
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
		const { editToken, ...locked } = await sealReply(guest!, reply);
		await api.put(`${path}/replies/${guest!.slot}`, { ...locked, editToken });
		guest = { ...guest!, seq: locked.seq };
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		nameError = name.trim() ? '' : 'Please enter your name';
		if (nameError || !guest) return;
		busy = true;
		const people = status === 'declined' ? [] : partyPayload(members, false).people.map(({ name, child, dietaryNotes: diet }, i) => ({
			name, child, dietaryNotes: i === 0 ? dietaryNotes.trim() : diet
		}));
		const reply: Reply = { name: name.trim(), status, people, contact: contact.trim(), note: note.trim(), sentAt: new Date().toISOString() };
		try {
			try {
				await send(reply);
			} catch (err) {
				if ((err as { status?: number }).status !== 409) throw err;
				// Another tab was faster, or the server's last answer got lost. This
				// guest's newest answer counts.
				const newest = await loadOwn(guest.event, guest);
				if (!newest) throw err;
				guest = newest.guest;
				await send(reply);
			}
			ownLinks.set(guest.event.id, guest);
			remembered = true;
			editing = false;
			sent = true;
			window.scrollTo(0, 0);
		} catch (err) {
			toast.error((err as { message?: string }).message || 'Your answer could not be sent. Please try again.');
		} finally {
			busy = false;
		}
	}

	/** Lets somebody else answer on the same device. */
	async function another() {
		ownLinks.forget(guest!.event.id);
		guest = await newGuest(guest!.event, invitation!);
		remembered = sent = false;
		editing = true;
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
			{#if older}
				<p class="mt-4 rounded-md bg-warning-light px-4 py-3 text-sm text-neutral-900" role="alert">
					This server shows an older version of the invitation than you saw before. Please ask the host if the place and the time are still right.
				</p>
			{/if}
		</header>

		<EventDescription text={details.description} />

		{#if !editing}
			<section class={card}>
				<h2 class="font-display text-lg font-semibold text-neutral-900">{sent ? 'Your answer is on its way to the host' : 'Your answer'}</h2>
				<p class="mt-1 text-sm text-neutral-700">
					<span class="font-medium">{name}</span>: {options.find((o) => o.value === status)!.label}{#if status !== 'declined' && members.length > 1},
						{members.length} people{/if}
				</p>
				{#if !closed}<Button class="mt-4" variant="outline" onclick={() => { editing = true; sent = false; }}>Change my answer</Button>{/if}
				<div class="mt-5 border-t border-neutral-200 pt-4">
					<h3 class="text-sm font-semibold text-neutral-900">Keep your own link</h3>
					<p class="mt-1 text-sm text-neutral-600">
						It is the only way to change your answer on another device, and nobody can send it to you again. Do not pass it on: who has
						it can read and change your answer.
					</p>
					<textarea readonly rows="3" aria-label="Your own link" value={ownUrl} class="mt-3 block w-full resize-none break-all rounded-md border border-neutral-300 bg-neutral-50 px-3 py-2 font-mono text-xs text-neutral-700"></textarea>
					<Button class="mt-3" onclick={copyOwn}>Copy My Link</Button>
				</div>
				{#if remembered}
					<div class="mt-5 border-t border-neutral-200 pt-4 text-sm text-neutral-600">
						This browser remembers your link.
						<button type="button" class={textButton} onclick={another}>Forget it here and answer for somebody else</button>
					</div>
				{/if}
			</section>
		{:else if closed}
			<section class="{card} text-sm text-neutral-700">This event takes no more answers. Please contact the host.</section>
		{:else}
			<form onsubmit={submit} class="{card} space-y-5" novalidate>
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
					<PartyEditor bind:members guestName={name} bind:dietaryNotes countChildren idPrefix="sealed" />
				{/if}
				<Input label="How the host can reach you (optional)" name="contact" bind:value={contact} helper="For example a phone number. This event sends no email." />
				<Textarea label="Message to the host (optional)" name="note" bind:value={note} rows={3} />
				<Button type="submit" size="lg" class="w-full" loading={busy}>{guest.seq ? 'Send the change' : 'Send my answer'}</Button>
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
