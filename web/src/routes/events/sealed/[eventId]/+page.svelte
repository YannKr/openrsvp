<script lang="ts">
	import { beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import QRCode from 'qrcode';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { formatDate, formatDateTime } from '#lib/utils/dates.js';
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import EventFields, { emptyForm, formErrors, toDetails, toForm, toPublic, type EventForm } from '#lib/sealed/EventFields.svelte';
	import PassphraseFields, { chosen, isValid, newChoice } from '#lib/sealed/PassphraseFields.svelte';
	import RecoveryCode from '#lib/sealed/RecoveryCode.svelte';
	import SealedFacts from '#lib/sealed/SealedFacts.svelte';
	import SealedShell from '#lib/sealed/SealedShell.svelte';
	import { openAll, personName, toCSV, totals, type Answer, type GuestList, type StoredReply } from '#lib/sealed/answers.js';
	import {
		invitationPath, lockWithNewCode, lockWithPassphrase, openDetails, openWithCode, openWithPassphrase, parseCode, readKeys, sealDetails,
		SealError, VaultError, type Details, type HostKeys
	} from '#lib/sealed/protocol.js';
	import { digest, explain, hostMemory, isOlder, lockDigests, opened, unavailable, wasRefused, type LockTexts } from '#lib/sealed/store.js';

	/** What the server has, as far as this page uses it. */
	interface Stored {
		event: LockTexts & { keys: string; details: string; rev: number };
		replies: StoredReply[];
	}

	type LockName = 'passphraseLock' | 'recoveryLock';
	const names = { passphraseLock: 'passphrase', recoveryLock: 'recovery code', vault: 'keys' };

	const eventId = page.params.eventId!;
	const reason = unavailable();

	let stored: Stored | undefined = $state.raw();
	let problem = $state('');
	let keys: HostKeys | undefined = $state.raw();
	/** What the host signed last, or nothing if the server does not show that. */
	let details: Details | undefined = $state.raw();
	let list: GuestList | undefined = $state.raw();
	let invitation = $state<'good' | 'broken' | 'older'>('good');
	let changedLocks: string[] = $state.raw([]);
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
	/** Set when the server does not show the last invitation, and the host has to say it. */
	let takesPlace: boolean | undefined = $state();
	let choice = $state(newChoice());
	let checked = $state(false);
	let next: { code: string; lock: string; madeAt: Date } | undefined = $state.raw();
	/** What the server had when the host began a change. It refuses the change if that is no longer so. */
	let base: Stored['event'] | undefined;
	/** A new lock that the server may have or not. */
	let uncertain: { name: LockName; lock: string } | undefined = $state.raw();

	const answers = $derived(list?.answers ?? []);
	const older = $derived(answers.filter((a) => a.older).length);
	const sum = $derived(totals(answers));
	const suspicious = $derived(!!list && (invitation !== 'good' || changedLocks.length + older + list.missing + list.returned.length + list.unreadable.length > 0));
	const deletedAt = $derived(details && new Date(Date.parse(details.eventDate) + details.retentionDays * 86_400_000).toISOString());
	const statusText = { attending: 'Coming', maybe: 'Maybe', declined: 'Not coming' };
	const statusColor = { attending: 'success', maybe: 'warning', declined: 'neutral' } as const;

	async function load() {
		const { data } = await api.get<{ data: Stored }>(`/sealed/${eventId}`);
		await readKeys(data.event.keys, eventId);
		stored = { event: data.event, replies: Array.isArray(data.replies) ? data.replies.filter((r) => r && typeof r === 'object') : [] };
		if (uncertain) {
			const { name, lock } = uncertain;
			uncertain = undefined;
			if (stored.event[name] === lock) await rememberLock(name, lock);
		}
		const known = opened.get(eventId);
		if (known) await show(known);
	}

	onMount(async () => {
		if (reason) return;
		try {
			await load();
		} catch (err) {
			problem = explain(err, 'This page could not be loaded. Please try again.');
		}
	});

	/** Fills the page with what the keys open, and compares it with what this browser saw before. */
	async function show(host: HostKeys) {
		const { event, replies } = stored!;
		const before = hostMemory.get(eventId);

		const opening = await openDetails(host, host.link, event.details).catch(() => undefined);
		const seen: [number, string] | undefined = opening && [opening.rev, await digest(event.details)];
		invitation = !seen ? 'broken' : isOlder(seen, before.details) ? 'older' : 'good';
		details = invitation === 'good' ? opening : undefined;

		const all = await openAll(host, replies, before);
		const locks = await lockDigests(event);
		changedLocks = Object.entries(names).flatMap(([lock, name]) => {
			const known = before.locks?.[lock as keyof LockTexts];
			return known && known !== locks[lock as keyof LockTexts] ? [name] : [];
		});
		hostMemory.update(eventId, { answers: all.seen, locks: before.locks ?? locks, details: details ? seen : before.details, cancelled: details?.cancelled ?? before.cancelled, title: details?.title ?? before.title });

		list = all;
		keys = host;
		opened.set(eventId, host);
		link = window.location.origin + invitationPath(host.id, host.link);
		qr = await QRCode.toDataURL(link, { width: 256, margin: 2 }).catch(() => '');
	}

	async function unlock(e: SubmitEvent) {
		e.preventDefault();
		if (!stored) return;
		busy = true;
		secretError = '';
		const { event } = stored;
		const what = useCode ? 'recovery code' : 'passphrase';
		const lockName = useCode ? 'recoveryLock' : 'passphraseLock';
		try {
			const known = await readKeys(event.keys, eventId);
			if (useCode) await parseCode(secret).catch((err) => { secretError = err.message; });
			if (secretError) return;
			const host = await (useCode ? openWithCode : openWithPassphrase)(known, secret, event[lockName], event.vault);
			await show(host);
			// Who needs the code has lost the passphrase.
			if (useCode) startPassphrase();
			secret = '';
		} catch (err) {
			const before = hostMemory.get(eventId).locks?.[lockName];
			if (err instanceof VaultError) {
				secretError = `The ${what} is right, but your keys on this server are damaged. Ask the person who runs it for a backup.`;
			} else if (err instanceof SealError && err.kind === 'damaged') {
				secretError = `The record for the ${what} is damaged on the server. Try the ${useCode ? 'passphrase' : 'recovery code'}, or ask for a backup.`;
			} else if (before && before !== (await digest(event[lockName]))) {
				secretError = `This does not open the event. The ${what} was changed since this browser last opened it. If you did that on another device, use the new one. If not, the server changed it.`;
			} else {
				secretError = `This ${what} does not open this event.`;
			}
		} finally {
			busy = false;
		}
	}

	/**
	 * Runs a change, says how it went, and shows what the server has then. When
	 * the connection breaks, the server may have made the change all the same, so
	 * landed looks for it. after notes a change that was made.
	 */
	async function change(step: () => Promise<unknown>, done: string, landed: () => boolean = () => false, after: () => Promise<void> = async () => {}) {
		busy = true;
		let failed: unknown;
		try {
			try {
				await step();
				await after();
			} catch (err) {
				failed = err;
			}
			try {
				await load();
			} catch {
				if (uncertain) return;
				if (failed && !wasRefused(failed)) toast.error('The server does not answer, so this may or may not have been saved. Press “Check again” before you repeat it.');
				else toast.error(failed ? explain(failed, 'Not saved. Please try again.') : `${done} But this page could not be loaded again.`);
				if (!failed) view = 'answers';
				return;
			}
			if (failed) {
				if (wasRefused(failed) || !landed()) {
					toast.error(explain(failed, 'Not saved. Please try again.'));
					return;
				}
				await after();
				await show(keys!);
			}
			view = 'answers';
			toast.success(done);
		} finally {
			busy = false;
		}
	}

	/**
	 * A later number than any this browser knows, so that no two versions share
	 * one. It is not taken from the server, which could keep two versions apart
	 * or use up the numbers.
	 */
	const nextRev = () => Math.max(Date.now(), (hostMemory.get(eventId).details?.[0] ?? 0) + 1);

	async function putDetails(changed: Details, done: string) {
		const locked = await sealDetails(keys!, changed);
		const after = async () => {
			hostMemory.update(eventId, { details: [changed.rev, await digest(locked)], cancelled: changed.cancelled });
		};
		await change(() => api.put(`/sealed/${eventId}`, { ...toPublic(changed, locked), was: base!.rev }), done, () => stored!.event.details === locked, after);
	}

	function edit() {
		// Only what the host signed may come back into the form.
		form = details ? toForm(details) : emptyForm();
		const { cancelled } = details ?? hostMemory.get(eventId);
		takesPlace = cancelled === undefined ? undefined : !cancelled;
		base = stored!.event;
		errors = {};
		view = 'edit';
	}

	async function saveDetails(e: SubmitEvent) {
		e.preventDefault();
		errors = formErrors(form!);
		if (takesPlace === undefined) errors.takesPlace = 'Please say whether it takes place';
		if (Object.keys(errors).length) return;
		await putDetails(toDetails(form!, nextRev(), !takesPlace), 'Saved. Guests see it when they open their link.');
	}

	async function setCancelled(cancelled: boolean) {
		const question = cancelled
			? 'Cancel this event? Guests see it when they open their link. No message goes out, so please tell them yourself.'
			: 'Open this event again?';
		if (!confirm(question)) return;
		base = stored!.event;
		await putDetails({ ...details!, rev: nextRev(), cancelled }, cancelled ? 'Event cancelled.' : 'Event open again.');
	}

	async function rememberLock(name: LockName, lock: string) {
		const { locks } = hostMemory.get(eventId);
		if (locks) hostMemory.update(eventId, { locks: { ...locks, [name]: await digest(lock) } });
	}

	/** Replaces one lock, if the server still has the one from when the host began. */
	async function putLock(name: LockName, lock: string, done: string) {
		const body = { lock, was: base![name] };
		const step = async () => {
			try {
				if (name === 'passphraseLock') await api.put(`/sealed/${eventId}/passphrase-lock`, body);
				else await api.put(`/sealed/${eventId}/recovery-lock`, body);
			} catch (err) {
				// Losing track here can cost the host the only way in, so this stays
				// on the page until the server has shown which lock it has.
				if (!wasRefused(err)) uncertain = { name, lock };
				throw err;
			}
		};
		await change(step, done, () => stored!.event[name] === lock, () => rememberLock(name, lock));
	}

	async function checkAgain() {
		busy = true;
		await load().then(
			() => toast.success('Loaded again.'),
			(err) => toast.error(explain(err, 'This page could not be loaded again. Please try again later.'))
		);
		busy = false;
	}

	/** Asks the server which of two locks it has. */
	async function findOut() {
		const { name, lock } = uncertain!;
		busy = true;
		try {
			await load();
			if (stored!.event[name] === lock) {
				view = 'answers';
				toast.success(`The new ${names[name]} was saved. The old one no longer opens this event.`);
			} else toast.error(`The new ${names[name]} was not saved. The old one still works.`);
		} catch {
			toast.error('The server still does not answer. Please keep both and try again later.');
		} finally {
			busy = false;
		}
	}

	function startPassphrase() {
		choice = newChoice();
		checked = false;
		base = stored!.event;
		view = 'passphrase';
	}

	async function savePassphrase(e: SubmitEvent) {
		e.preventDefault();
		checked = true;
		if (!isValid(choice, details?.title ?? '')) return;
		busy = true;
		await putLock('passphraseLock', await lockWithPassphrase(keys!, chosen(choice)), 'Passphrase changed.');
	}

	async function newCode() {
		next = { ...(await lockWithNewCode(keys!)), madeAt: new Date() };
		base = stored!.event;
		view = 'code';
	}

	function keepOld(name: LockName) {
		view = 'answers';
		toast.success(`Nothing was changed. Your old ${names[name]} still works, and the new one opens nothing.`);
	}

	beforeNavigate(({ cancel, willUnload }) => {
		if (view !== 'passphrase' && view !== 'code') return;
		const question = uncertain
			? `The new ${names[uncertain.name]} may or may not have been saved. Keep the old one and the new one. Leave this page?`
			: 'The new passphrase or code is not saved, and would open nothing. Leave all the same?';
		if (willUnload || !confirm(question)) cancel();
	});

	async function removeAnswers(slots: string[], question: string) {
		if (!confirm(`${question} This cannot be undone.`)) return;
		const gone = () => !stored!.replies.some((r) => slots.includes(r.slot));
		await change(() => api.post(`/sealed/${eventId}/delete-replies`, { slots }), 'Deleted.', gone, async () => {
			const { answers: seen, deleted } = hostMemory.get(eventId);
			for (const slot of slots) {
				const seq = Math.max(seen[slot]?.[0] ?? 0, deleted[slot] ?? 0);
				if (seq) deleted[slot] = seq;
				delete seen[slot];
			}
			hostMemory.update(eventId, { answers: seen, deleted });
		});
	}

	/** From now on, compares with what the server shows at the moment. */
	async function accept() {
		const { deleted } = hostMemory.get(eventId);
		for (const { slot } of list!.returned) delete deleted[slot];
		hostMemory.update(eventId, { answers: {}, deleted, locks: undefined });
		await show(keys!);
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
			toast.error(explain(err, 'The server did not answer. Look in your list whether the event is gone, or try again.'));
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
		list = undefined;
		link = qr = '';
	}

	const card = 'rounded-lg border border-neutral-200 bg-surface p-5 shadow-sm sm:p-6';
	const heading = 'font-display text-lg font-semibold text-neutral-900';
	const textButton = 'py-1 text-sm text-primary underline underline-offset-2 hover:text-primary-hover';
</script>

<svelte:head>
	<title>Sealed Event -- OpenRSVP</title>
</svelte:head>

<SealedShell>
	<div class="mx-auto max-w-3xl space-y-6">
		<div>
			<a href="/events" class="text-sm text-primary hover:text-primary-hover">&larr; Back to events</a>
			{#if stored}
				<h1 class="mt-2 flex flex-wrap items-center gap-3 font-display text-2xl font-bold text-neutral-900">
					<span class="min-w-0 break-words">{details?.title ?? 'Sealed event'}</span>
					{#if details}<Badge variant="info">sealed</Badge>{/if}
					{#if details?.cancelled}<Badge variant="error">cancelled</Badge>{/if}
				</h1>
				{#if details}
					<p class="mt-1 text-sm text-neutral-600">{formatDateTime(details.eventDate, details.timezone)}</p>
				{:else if hostMemory.get(eventId).title}
					<p class="mt-1 break-words text-sm text-neutral-600">“{hostMemory.get(eventId).title}” when this browser last opened it</p>
				{/if}
			{/if}
		</div>

		{#if reason || problem}
			<div class="{card} text-sm text-neutral-700" role="alert">{reason || problem}</div>
		{:else if !stored}
			<div class="flex justify-center py-16"><Spinner size="lg" class="text-primary" /></div>
		{:else if !keys || !list}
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
			<div class="flex flex-wrap items-center justify-between gap-4 px-1 text-sm text-neutral-600">
				<p>Lost both the passphrase and the recovery code? Then the guest list stays closed, but you can delete the event.</p>
				<Button variant="outline" size="sm" disabled={busy} onclick={removeEvent}>Delete event</Button>
			</div>
		{:else}
		{#if uncertain}
			<div class="rounded-lg bg-warning-light p-5 text-sm text-neutral-900" role="alert">
				<p>
					The server does not answer. The new {names[uncertain.name]} may or may not have been saved. Keep the old one and the new one until you
					know.
				</p>
				<Button class="mt-3" variant="outline" size="sm" loading={busy} onclick={findOut}>Find out</Button>
			</div>
		{/if}
		{#if view === 'edit' && form}
			<form onsubmit={saveDetails} class="{card} space-y-6" novalidate>
				<h2 class={heading}>{details ? 'Edit the event' : 'Write the invitation again'}</h2>
				{#if !details}
					<p class="text-sm text-neutral-600">The form is empty, because what this server shows is not the last invitation that you wrote.</p>
				{/if}
				<EventFields bind:form {errors} />
				{#if !details}
					<fieldset class="space-y-2 text-sm text-neutral-700">
						<legend class="mb-2 font-medium">Does the event take place?</legend>
						<label class="flex items-center gap-2"><input type="radio" name="takesPlace" value={true} bind:group={takesPlace} /> It takes place</label>
						<label class="flex items-center gap-2"><input type="radio" name="takesPlace" value={false} bind:group={takesPlace} /> It is cancelled</label>
						{#if errors.takesPlace}<p class="text-error">{errors.takesPlace}</p>{/if}
					</fieldset>
				{/if}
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
						The recovery code stays the same. The old passphrase still opens copies of the database that somebody made before.
					</p>
				</div>
				<PassphraseFields bind:choice title={details?.title ?? ''} {checked} />
				<div class="flex justify-between border-t border-neutral-200 pt-6">
					<Button variant="outline" disabled={!!uncertain} onclick={() => keepOld('passphraseLock')}>Not now</Button>
					<Button type="submit" disabled={!!uncertain} loading={busy}>Save</Button>
				</div>
			</form>
		{:else if view === 'code' && next}
			<div class={card}>
				<RecoveryCode
					code={next.code}
					madeAt={next.madeAt}
					title={details?.title ?? ''}
					confirmLabel="Use this code"
					busy={busy || !!uncertain}
					onconfirm={() => putLock('recoveryLock', next!.lock, 'The new code works. The old one still opens copies of the database that somebody made before.')}
					oncancel={uncertain ? undefined : () => keepOld('recoveryLock')}
				/>
			</div>
		{:else}
			{#if suspicious}
				<div class="rounded-lg bg-warning-light p-5 text-sm text-neutral-900" role="alert">
					<h2 class="font-semibold">Something is not as it was</h2>
					<ul class="mt-1 list-disc space-y-1 pl-5">
						{#if invitation === 'broken'}
							<li>The invitation cannot be opened, so it was changed on the server. Your guests cannot open it either. Please write it again.</li>
						{:else if invitation === 'older'}
							<li>The server shows an older version of the invitation than the last one that this browser saw. Please write it again.</li>
						{/if}
						{#if changedLocks.includes('keys')}
							<li>
								Your keys on this server were changed, so the event may not open again once you close this page. Download the guest list now, and
								ask the person who runs this server for a backup.
							</li>
						{:else if changedLocks.length}
							<li>
								The record for your {changedLocks.join(' and your ')} did not come from this browser. If you did not change it on another device,
								the server did, and yours may no longer work: set both again below.
							</li>
						{/if}
						{#if list.missing}
							<li>
								{list.missing === 1 ? 'One answer that this browser saw before is' : `${list.missing} answers that this browser saw before are`}
								missing. Only you can delete answers, so ask the person who runs this server if it was not you.
							</li>
						{/if}
						{#if older}
							<li>For {older === 1 ? 'one guest' : `${older} guests`}, the server shows an older answer than this browser saw before.</li>
						{/if}
						{#if list.returned.length}
							<li>
								The server shows {list.returned.length === 1 ? 'an answer' : `${list.returned.length} answers`} again that you deleted. It is left out
								of the list below.
							</li>
						{/if}
						{#if list.unreadable.length}
							<li>
								{list.unreadable.length === 1 ? 'One answer' : `${list.unreadable.length} answers`} cannot be opened: changed, moved, or not made with
								your invitation link.
								<button type="button" class="ml-1 underline underline-offset-2" onclick={() => removeAnswers(list!.unreadable, 'Delete what cannot be opened?')}>
									{list.unreadable.length === 1 ? 'Delete it' : 'Delete them'}
								</button>
							</li>
						{/if}
					</ul>
					{#if changedLocks.length + older + list.missing + list.returned.length}
						<button type="button" class="mt-2 underline underline-offset-2" onclick={accept}>I know why, do not show this again</button>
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
							rows="4"
							aria-label="Invitation link"
							value={link}
							class="block w-full resize-none rounded-md border border-neutral-300 bg-neutral-50 px-3 py-2 font-mono text-xs text-neutral-700 break-all"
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
						<Button variant="outline" size="sm" loading={busy} onclick={checkAgain}>Check again</Button>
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
									{#if answer.older}<span class="font-medium text-warning">Older than the one you saw</span>{/if}
									{#if !Number.isNaN(Date.parse(reply.sentAt))}<span>Sent {formatDateTime(reply.sentAt)}</span>{/if}
									<button type="button" class="py-1 underline underline-offset-2 hover:text-error" onclick={() => removeAnswers([answer.slot], `Delete the answer of ${reply.name || 'this guest'}?`)}>Delete</button>
								</p>
							</li>
					{:else}
						<li class="py-6 text-center text-sm text-neutral-500">No answers yet. No email comes when somebody answers, so look here now and then.</li>
					{/each}
				</ul>
			</section>

			<section class={card}>
				<div class="flex items-center justify-between gap-3">
					<h2 class={heading}>Invitation</h2>
					<Button variant="outline" size="sm" onclick={edit}>{details ? 'Edit' : 'Write it again'}</Button>
				</div>
				{#if details}
				<dl class="mt-3 space-y-3 text-sm">
					<div><dt class="text-neutral-500">Place</dt><dd class="break-words text-neutral-900">{details.location || 'Not specified'}</dd></div>
					{#if details.endDate}<div><dt class="text-neutral-500">End</dt><dd class="text-neutral-900">{formatDateTime(details.endDate, details.timezone)}</dd></div>{/if}
					{#if details.rsvpDeadline}<div><dt class="text-neutral-500">Answers until</dt><dd class="text-neutral-900">{formatDateTime(details.rsvpDeadline, details.timezone)}</dd></div>{/if}
					{#if details.description}<div><dt class="text-neutral-500">Description</dt><dd class="whitespace-pre-wrap break-words text-neutral-900">{details.description}</dd></div>{/if}
				</dl>
				<p class="mt-3 text-xs text-neutral-500">Last changed {formatDateTime(new Date(details.rev).toISOString())}</p>
				{/if}
			</section>

			<section class={card}>
				<h2 class={heading}>Your keys and this event</h2>
				<p class="mt-1 text-sm text-neutral-600">
					On another device, sign in and open this page with your passphrase.
					{#if details && deletedAt}The server is to delete the event and all answers on {formatDate(deletedAt, details.timezone)}.{/if}
				</p>
				<div class="mt-4 flex flex-wrap gap-3">
					<Button variant="outline" size="sm" onclick={startPassphrase}>Change passphrase</Button>
					<Button variant="outline" size="sm" onclick={newCode}>New recovery code</Button>
					<Button variant="outline" size="sm" onclick={lock}>Lock this page</Button>
					{#if details}
						<Button variant="outline" size="sm" disabled={busy} onclick={() => setCancelled(!details!.cancelled)}>
							{details.cancelled ? 'Open event again' : 'Cancel event'}
						</Button>
					{/if}
					<Button variant="danger" size="sm" disabled={busy} onclick={removeEvent}>Delete event</Button>
				</div>
				<details class="mt-5 border-t border-neutral-200 pt-4">
					<summary class="cursor-pointer text-sm font-medium text-neutral-900">What this server can and cannot see</summary>
					<div class="mt-3"><SealedFacts /></div>
				</details>
			</section>
		{/if}
		{/if}
	</div>
</SealedShell>
