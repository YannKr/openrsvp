<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import QRCode from 'qrcode';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { formatDate, formatDateTime } from '#lib/utils/dates.js';
	import AppShell from '#lib/components/layout/AppShell.svelte';
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import EventFields, { formErrors, toDetails, toForm, toPublic, type EventForm } from '#lib/sealed/EventFields.svelte';
	import PassphraseFields from '#lib/sealed/PassphraseFields.svelte';
	import RecoveryCode from '#lib/sealed/RecoveryCode.svelte';
	import SealedFacts from '#lib/sealed/SealedFacts.svelte';
	import { compare, openAll, personName, toCSV, totals, type Answer, type StoredReply } from '#lib/sealed/answers.js';
	import {
		invitationFragment, lockWithNewCode, lockWithPassphrase, openDetails, openWithCode, openWithPassphrase, readKeys, sealDetails,
		type Details, type HostKeys
	} from '#lib/sealed/protocol.js';
	import { isOlderThanSeen, opened, seenAnswers, unavailable } from '#lib/sealed/store.js';

	/** What the server has. It can read the title, the dates and the numbers. */
	interface Stored {
		event: {
			id: string; shareToken: string; title: string; eventDate: string; timezone: string; retentionDays: number; cancelled: boolean;
			keys: string; details: string; rev: number; vault: string; passphraseLock: string; recoveryLock: string;
		};
		deletedAt: string;
		replies: StoredReply[];
	}

	const eventId = page.params.eventId!;
	const reason = unavailable();

	let stored: Stored | undefined = $state.raw();
	let problem = $state('');
	let keys: HostKeys | undefined = $state.raw();
	let details: Details | undefined = $state.raw();
	let answers: Answer[] = $state.raw([]);
	let check = $state({ missing: 0, older: 0, broken: false, olderDetails: false });
	let busy = $state(false);

	// The locked page.
	let useCode = $state(false);
	let secret = $state('');
	let secretError = $state('');

	// The open page.
	let link = $state('');
	let qr = $state('');
	let view = $state<'answers' | 'edit' | 'passphrase' | 'code'>('answers');
	let form: EventForm | undefined = $state();
	let errors: Record<string, string> = $state({});
	let passphrase = $state('');
	let fields: PassphraseFields | undefined = $state();
	let checked = $state(false);
	let next: { code: string; lock: string } | undefined = $state.raw();

	const sum = $derived(totals(answers));
	const unreadable = $derived(answers.filter((a) => !a.open));
	const statusText = { attending: 'Coming', maybe: 'Maybe', declined: 'Not coming' };
	const statusColor = { attending: 'success', maybe: 'warning', declined: 'neutral' } as const;

	const message = (err: unknown, otherwise: string) => (err as { message?: string }).message || otherwise;

	async function load() {
		stored = (await api.get<{ data: Stored }>(`/sealed/${eventId}`)).data;
		const known = opened.get(eventId);
		if (known && known.text === stored.event.keys) await show(known);
	}

	onMount(async () => {
		if (reason) return;
		try {
			await load();
		} catch (err) {
			problem = message(err, 'Failed to load the event');
		}
	});

	/** Fills the page with what the keys open. */
	async function show(host: HostKeys) {
		const now = stored!;
		// The guest list must open even if the invitation was damaged.
		const { title, eventDate, timezone, rev, cancelled } = now.event;
		const opening = await openDetails(host, host.link, now.event.details).catch(() => undefined);
		const all = await openAll(host, now.replies);
		const result = await compare(seenAnswers.get(host.id), all);
		seenAnswers.set(host.id, result.seen);
		check = {
			missing: result.missing,
			older: result.older,
			broken: !opening,
			olderDetails: isOlderThanSeen(host.id, opening?.rev ?? rev)
		};
		details = opening ?? { rev, title, eventDate, timezone, cancelled, endDate: '', rsvpDeadline: '', location: '', description: '' };
		answers = all;
		keys = host;
		opened.set(eventId, host);
		link = `${window.location.origin}/s/${now.event.shareToken}#${invitationFragment(host)}`;
		qr = await QRCode.toDataURL(link, { width: 256, margin: 2 }).catch(() => '');
	}

	async function unlock(e: SubmitEvent) {
		e.preventDefault();
		if (!stored) return;
		busy = true;
		secretError = '';
		try {
			const { event } = stored;
			const known = await readKeys(event.keys);
			const host = useCode
				? await openWithCode(known, secret, event.recoveryLock, event.vault)
				: await openWithPassphrase(known, secret, event.passphraseLock, event.vault);
			await show(host);
			// Who needs the code has lost the passphrase.
			if (useCode) view = 'passphrase';
			secret = '';
		} catch (err) {
			const typing = message(err, '');
			secretError = useCode
				? typing.includes('typing') ? typing : 'This code does not open this event. A newer code may have replaced it.'
				: 'This passphrase does not open this event.';
		} finally {
			busy = false;
		}
	}

	/** Runs a change, says how it went, and shows what the server has then. */
	async function change(step: () => Promise<unknown>, done: string) {
		busy = true;
		try {
			await step();
			await load();
			view = 'answers';
			toast.success(done);
			return true;
		} catch (err) {
			toast.error(message(err, 'This did not work. Please try again.'));
			return false;
		} finally {
			busy = false;
		}
	}

	async function putDetails(changed: Details, retentionDays: number) {
		const locked = await sealDetails(keys!, changed);
		await api.put(`/sealed/${eventId}`, toPublic(changed, retentionDays, locked));
	}

	function edit() {
		form = toForm(details!, stored!.event.retentionDays);
		errors = {};
		view = 'edit';
	}

	function saveDetails(e: SubmitEvent) {
		e.preventDefault();
		errors = formErrors(form!);
		if (Object.keys(errors).length) return;
		change(() => putDetails(toDetails(form!, details!.rev + 1, details!.cancelled), Number(form!.retentionDays)), 'Saved. Guests see it when they open their link.');
	}

	function setCancelled(cancelled: boolean) {
		const question = cancelled
			? 'Cancel this event? Guests see it when they open their link. No message goes out, so please tell them yourself.'
			: 'Open this event again?';
		if (!confirm(question)) return;
		change(() => putDetails({ ...details!, rev: details!.rev + 1, cancelled }, stored!.event.retentionDays), cancelled ? 'Event cancelled' : 'Event open again');
	}

	const putLocks = (locks: { passphraseLock?: string; recoveryLock?: string }) => {
		const { passphraseLock, recoveryLock } = stored!.event;
		return api.put(`/sealed/${eventId}/locks`, { passphraseLock, recoveryLock, ...locks });
	};

	async function savePassphrase(e: SubmitEvent) {
		e.preventDefault();
		checked = true;
		if (!fields?.valid()) return;
		const save = async () => putLocks({ passphraseLock: await lockWithPassphrase(keys!, passphrase) });
		if (await change(save, 'Passphrase changed')) {
			passphrase = '';
			checked = false;
		}
	}

	async function newCode() {
		next = await lockWithNewCode(keys!);
		view = 'code';
	}

	async function removeAnswer(answer: Answer) {
		if (!confirm(`Delete the answer of ${answer.open?.name || 'this guest'}? This cannot be undone.`)) return;
		const seen = seenAnswers.get(keys!.id);
		delete seen[answer.slot];
		await change(async () => {
			await api.delete(`/sealed/${eventId}/replies/${answer.slot}`);
			seenAnswers.set(keys!.id, seen);
		}, 'Answer deleted');
	}

	/** From now on, compares with what the server shows at the moment. */
	async function acceptAnswers() {
		seenAnswers.set(keys!.id, (await compare({}, answers)).seen);
		check = { ...check, missing: 0, older: 0 };
	}

	async function removeEvent() {
		if (!confirm('Delete this event and all answers now? Nobody can bring them back.')) return;
		busy = true;
		try {
			await api.delete(`/sealed/${eventId}`);
			opened.delete(eventId);
			toast.success('Event deleted');
			await goto('/events');
		} catch (err) {
			toast.error(message(err, 'Failed to delete the event'));
			busy = false;
		}
	}

	async function copy(text: string, what: string) {
		try {
			await copyText(text);
			toast.success(`${what} copied`);
		} catch {
			toast.error('Could not copy');
		}
	}

	function download() {
		const url = URL.createObjectURL(new Blob([toCSV(answers)], { type: 'text/csv;charset=utf-8' }));
		const anchor = document.createElement('a');
		anchor.href = url;
		anchor.download = 'guest-list.csv';
		anchor.click();
		URL.revokeObjectURL(url);
	}

	function lock() {
		opened.delete(eventId);
		keys = details = undefined;
		answers = [];
		link = qr = '';
	}

	const card = 'rounded-lg border border-neutral-200 bg-surface p-5 shadow-sm sm:p-6';
	const heading = 'font-display text-lg font-semibold text-neutral-900';
	const textButton = 'py-1 text-sm text-primary underline underline-offset-2 hover:text-primary-hover';
</script>

<svelte:head>
	<title>Sealed Event -- OpenRSVP</title>
</svelte:head>

<AppShell>
	<div class="mx-auto max-w-3xl space-y-6">
		<div>
			<a href="/events" class="text-sm text-primary hover:text-primary-hover">&larr; Back to events</a>
			{#if stored}
				<h1 class="mt-2 flex flex-wrap items-center gap-3 font-display text-2xl font-bold text-neutral-900">
					<span class="min-w-0 break-words">{details?.title ?? stored.event.title}</span>
					<Badge variant="info">sealed</Badge>
					{#if details?.cancelled ?? stored.event.cancelled}<Badge variant="error">cancelled</Badge>{/if}
				</h1>
				<p class="mt-1 text-sm text-neutral-600">
					{formatDateTime(details?.eventDate ?? stored.event.eventDate, details?.timezone ?? stored.event.timezone)}
				</p>
			{/if}
		</div>

		{#if reason || problem}
			<div class="{card} text-sm text-neutral-700" role="alert">{reason || problem}</div>
		{:else if !stored}
			<div class="flex justify-center py-16"><Spinner size="lg" class="text-primary" /></div>
		{:else if !keys || !details}
			<form onsubmit={unlock} class="{card} space-y-4">
				<h2 class={heading}>Open the guest list</h2>
				<p class="text-sm text-neutral-600">
					This server has {stored.replies.length === 1 ? 'one locked answer' : `${stored.replies.length} locked answers`}. They are
					opened here in your browser. What you type stays on this device.
				</p>
				{#if useCode}
					<Input label="Recovery code" name="recovery-code" bind:value={secret} error={secretError} placeholder="XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX" required />
				{:else}
					<Input label="Passphrase" name="unlock" type="password" bind:value={secret} error={secretError} required />
				{/if}
				<div class="flex flex-wrap items-center justify-between gap-4">
					<button type="button" class={textButton} onclick={() => { useCode = !useCode; secret = secretError = ''; }}>
						{useCode ? 'Use the passphrase' : 'I forgot the passphrase'}
					</button>
					<Button type="submit" loading={busy}>Open</Button>
				</div>
			</form>
		{:else if view === 'edit' && form}
			<form onsubmit={saveDetails} class="{card} space-y-6" novalidate>
				<h2 class={heading}>Edit the event</h2>
				<EventFields bind:form {errors} />
				<p class="text-sm text-neutral-600">Sealed events send no messages. If the place or the time changes, please tell your guests yourself.</p>
				<div class="flex justify-between border-t border-neutral-200 pt-6">
					<Button variant="outline" onclick={() => (view = 'answers')}>Back</Button>
					<Button type="submit" loading={busy}>Save</Button>
				</div>
			</form>
		{:else if view === 'passphrase'}
			<form onsubmit={savePassphrase} class="{card} space-y-6" novalidate>
				<div>
					<h2 class={heading}>Choose a new passphrase</h2>
					<p class="mt-1 text-sm text-neutral-600">
						The recovery code stays the same. The old passphrase still opens copies of the database that were made before.
					</p>
				</div>
				<PassphraseFields bind:this={fields} bind:passphrase title={details.title} {checked} />
				<div class="flex justify-between border-t border-neutral-200 pt-6">
					<Button variant="outline" onclick={() => (view = 'answers')}>Not now</Button>
					<Button type="submit" loading={busy}>Save</Button>
				</div>
			</form>
		{:else if view === 'code' && next}
			<div class={card}>
				<RecoveryCode
					code={next.code}
					title={details.title}
					confirmLabel="Use this code"
					{busy}
					onconfirm={() => change(() => putLocks({ recoveryLock: next!.lock }), 'The new code works, the old one no longer does')}
					oncancel={() => (view = 'answers')}
				/>
			</div>
		{:else}
			{#if check.missing || check.older || check.broken || check.olderDetails || unreadable.length}
				<div class="rounded-lg bg-warning-light p-5 text-sm text-neutral-900" role="alert">
					<h2 class="font-semibold">Something is not as it was</h2>
					<ul class="mt-1 list-disc space-y-1 pl-5">
						{#if check.broken}
							<li>The invitation cannot be opened, so somebody changed it on the server. Your guests cannot open it either. Edit and save it to put it right.</li>
						{:else if check.olderDetails}
							<li>The server shows an older version of the invitation than this browser saw before.</li>
						{/if}
						{#if check.missing}
							<li>
								{check.missing === 1 ? 'One answer that this browser saw before is' : `${check.missing} answers that this browser saw before are`}
								missing. Only you can delete answers, so ask the person who runs this server if it was not you.
							</li>
						{/if}
						{#if check.older}
							<li>For {check.older === 1 ? 'one guest' : `${check.older} guests`}, the server shows an older answer than this browser saw before.</li>
						{/if}
						{#if unreadable.length}
							<li>
								{unreadable.length === 1 ? 'One answer' : `${unreadable.length} answers`} cannot be opened. It was changed, moved, or not made
								with your invitation link.
								{#each unreadable as answer (answer.slot)}
									<button type="button" class="ml-1 underline underline-offset-2" onclick={() => removeAnswer(answer)}>Delete it</button>
								{/each}
							</li>
						{/if}
					</ul>
					{#if check.missing || check.older}
						<button type="button" class="mt-2 underline underline-offset-2" onclick={acceptAnswers}>I know why, do not show this again</button>
					{/if}
				</div>
			{/if}

			<section class={card}>
				<h2 class={heading}>Invitation link</h2>
				<p class="mt-1 text-sm text-neutral-600">
					Send the whole link. The part after # is the key to the invitation, and this server never gets it. Everybody who has the
					link can read the invitation and answer.
				</p>
				<div class="mt-4 flex flex-col gap-4 sm:flex-row sm:items-start">
					<div class="min-w-0 flex-1 space-y-3">
						<textarea
							readonly
							rows="3"
							aria-label="Invitation link"
							value={link}
							class="block w-full resize-none rounded-md border border-neutral-300 bg-neutral-50 px-3 py-2 font-mono text-sm text-neutral-700 break-all"
						></textarea>
						<Button onclick={() => copy(link, 'Link')}>Copy Link</Button>
					</div>
					{#if qr}<img src={qr} alt="QR code of the invitation link" class="h-36 w-36 self-center rounded-lg" />{/if}
				</div>
			</section>

			<section class={card}>
				<div class="flex flex-wrap items-center justify-between gap-3">
					<h2 class={heading}>Guest list</h2>
					<div class="flex flex-wrap gap-2">
						<Button variant="outline" size="sm" loading={busy} onclick={() => change(async () => {}, 'Up to date')}>Check again</Button>
						{#if answers.length}<Button variant="outline" size="sm" onclick={download}>Download CSV</Button>{/if}
					</div>
				</div>
				<dl class="mt-4 grid grid-cols-3 gap-3 text-center">
					{#each [['Coming', sum.coming], ['Maybe', sum.maybe], ['Not coming', sum.declined]] as [label, n]}
						<div class="rounded-md bg-neutral-50 p-3">
							<dd class="font-display text-2xl font-bold text-neutral-900">{n}</dd>
							<dt class="text-xs text-neutral-600">{label}</dt>
						</div>
					{/each}
				</dl>
				{#if sum.children}
					<p class="mt-2 text-center text-sm text-neutral-600">
						Coming: {sum.adults} {sum.adults === 1 ? 'adult' : 'adults'}, {sum.children} {sum.children === 1 ? 'child' : 'children'}
					</p>
				{/if}
				<ul class="mt-4 divide-y divide-neutral-200">
					{#each answers as answer (answer.slot)}
						{#if answer.open}
							{@const reply = answer.open}
							<li class="py-4">
								<div class="flex items-start justify-between gap-3">
									<div class="min-w-0">
										<p class="break-words font-medium text-neutral-900">{reply.name}</p>
										{#if reply.contact}<p class="break-words text-sm text-neutral-600">{reply.contact}</p>{/if}
									</div>
									<Badge variant={statusColor[reply.status]}>{statusText[reply.status]}</Badge>
								</div>
								{#if reply.people.length > 1 || reply.people.some((p) => p.dietaryNotes || p.name)}
									<ul class="mt-2 space-y-1 text-sm text-neutral-700">
										{#each reply.people as person, i}
											<li class="break-words">
												{personName(reply, i)}{person.child ? ' (child)' : ''}{#if person.dietaryNotes}<span class="text-neutral-500">: {person.dietaryNotes}</span>{/if}
											</li>
										{/each}
									</ul>
								{/if}
								{#if reply.note}<p class="mt-2 whitespace-pre-wrap break-words rounded-md bg-neutral-50 p-3 text-sm text-neutral-700">{reply.note}</p>{/if}
								<p class="mt-2 flex flex-wrap items-center gap-x-3 text-xs text-neutral-500">
									{#if !Number.isNaN(Date.parse(reply.sentAt))}<span>Sent {formatDateTime(reply.sentAt)}</span>{/if}
									<button type="button" class="py-1 underline underline-offset-2 hover:text-error" onclick={() => removeAnswer(answer)}>Delete</button>
								</p>
							</li>
						{/if}
					{:else}
						<li class="py-6 text-center text-sm text-neutral-500">No answers yet. No email comes when somebody answers, so look here now and then.</li>
					{/each}
				</ul>
			</section>

			<section class={card}>
				<div class="flex items-center justify-between gap-3">
					<h2 class={heading}>Invitation</h2>
					<Button variant="outline" size="sm" onclick={edit}>Edit</Button>
				</div>
				<dl class="mt-3 space-y-3 text-sm">
					<div><dt class="text-neutral-500">Place</dt><dd class="break-words text-neutral-900">{details.location || 'Not specified'}</dd></div>
					{#if details.endDate}<div><dt class="text-neutral-500">End</dt><dd class="text-neutral-900">{formatDateTime(details.endDate, details.timezone)}</dd></div>{/if}
					{#if details.rsvpDeadline}<div><dt class="text-neutral-500">Answers until</dt><dd class="text-neutral-900">{formatDateTime(details.rsvpDeadline, details.timezone)}</dd></div>{/if}
					{#if details.description}<div><dt class="text-neutral-500">Description</dt><dd class="whitespace-pre-wrap break-words text-neutral-900">{details.description}</dd></div>{/if}
				</dl>
			</section>

			<section class={card}>
				<h2 class={heading}>Your keys and this event</h2>
				<p class="mt-1 text-sm text-neutral-600">
					On another device, sign in and open this page with your passphrase. The event and all answers are deleted on
					{formatDate(stored.deletedAt, details.timezone)}.
				</p>
				<div class="mt-4 flex flex-wrap gap-3">
					<Button variant="outline" size="sm" onclick={() => (view = 'passphrase')}>Change passphrase</Button>
					<Button variant="outline" size="sm" onclick={newCode}>New recovery code</Button>
					<Button variant="outline" size="sm" onclick={lock}>Lock this page</Button>
					<Button variant="outline" size="sm" disabled={busy} onclick={() => setCancelled(!details!.cancelled)}>
						{details.cancelled ? 'Open event again' : 'Cancel event'}
					</Button>
					<Button variant="danger" size="sm" disabled={busy} onclick={removeEvent}>Delete event</Button>
				</div>
				<details class="mt-5 border-t border-neutral-200 pt-4">
					<summary class="cursor-pointer text-sm font-medium text-neutral-900">What this server can and cannot see</summary>
					<div class="mt-3"><SealedFacts /></div>
				</details>
			</section>
		{/if}
	</div>
</AppShell>
