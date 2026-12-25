<script lang="ts">
	import { beforeNavigate, goto } from '$app/navigation';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EventFields, { emptyForm, formErrors, toDetails, toPublic, type EventForm } from '#lib/sealed/EventFields.svelte';
	import PassphraseFields, { chosen, isValid, newChoice } from '#lib/sealed/PassphraseFields.svelte';
	import RecoveryCode from '#lib/sealed/RecoveryCode.svelte';
	import SealedFacts from '#lib/sealed/SealedFacts.svelte';
	import SealedShell from '#lib/sealed/SealedShell.svelte';
	import { lockWithNewCode, lockWithPassphrase, newEvent, sealDetails, type HostKeys } from '#lib/sealed/protocol.js';
	import { explain, hostMemory, lockDigests, opened, unavailable, wasRefused, type LockTexts } from '#lib/sealed/store.js';

	const reason = unavailable();

	let form: EventForm = $state(emptyForm());
	let errors: Record<string, string> = $state({});
	let choice = $state(newChoice());
	let checked = $state(false);
	let busy = $state(false);
	let step = $state<'form' | 'code'>('form');

	/** Made once for this page. A code that somebody printed must stay the same. */
	let made: { keys: HostKeys; vault: string; recoveryLock: string; code: string; madeAt: Date } | undefined = $state.raw();
	/** What the server may have already. From then on nothing may change. */
	let sent: (LockTexts & Record<string, unknown>) | undefined = $state.raw();
	/** An attempt had no clear end. */
	let uncertain = $state(false);
	let done = false;

	beforeNavigate(({ cancel, willUnload }) => {
		if (!made || done) return;
		const question = uncertain
			? 'This event may have been created. Keep the passphrase and the recovery code until you have looked in your list of events. Leave this page?'
			: 'This event is not created yet. The passphrase and the recovery code from this page would open nothing. Leave all the same?';
		if (willUnload || !confirm(question)) cancel();
	});

	async function prepare(e: SubmitEvent) {
		e.preventDefault();
		errors = formErrors(form);
		checked = true;
		if (Object.keys(errors).length || !isValid(choice, form.title)) {
			toast.error('Please check the marked fields');
			return;
		}
		busy = true;
		try {
			if (!made) {
				const { keys, vault } = await newEvent();
				const { code, lock } = await lockWithNewCode(keys);
				made = { keys, vault, recoveryLock: lock, code, madeAt: new Date() };
			}
			step = 'code';
			window.scrollTo(0, 0);
		} catch {
			toast.error('This browser could not make the keys. Please try another one.');
		} finally {
			busy = false;
		}
	}

	async function create() {
		if (!made) return;
		busy = true;
		const { keys, vault, recoveryLock } = made;
		try {
			// After a broken connection the same request goes out again. The server
			// takes it once.
			if (!sent) {
				const details = toDetails(form, Date.now(), false);
				const passphraseLock = await lockWithPassphrase(keys, chosen(choice));
				sent = { ...toPublic(details, await sealDetails(keys, details)), keys: keys.text, vault, passphraseLock, recoveryLock };
			}
			await api.post('/sealed', sent);
			// The next page compares this with what the server has kept.
			hostMemory.update(keys.id, { locks: await lockDigests(sent) });
			opened.set(keys.id, keys);
			done = true;
			toast.success('Sealed event created');
			await goto(`/events/sealed/${keys.id}`);
		} catch (err) {
			if (!wasRefused(err)) uncertain = true;
			else if (!uncertain) sent = undefined;
			toast.error(explain(err, 'No answer from the server. Please try again.'));
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head>
	<title>Create Sealed Event -- OpenRSVP</title>
</svelte:head>

<SealedShell>
	<div class="mx-auto max-w-3xl">
		<div class="mb-8">
			<a href="/events/new" class="text-sm text-primary hover:text-primary-hover">&larr; Create an ordinary event instead</a>
			<h1 class="mt-2 flex flex-wrap items-center gap-3 font-display text-2xl font-bold text-neutral-900">
				Create a Sealed Event <Badge variant="warning">experimental</Badge>
			</h1>
		</div>

		{#if reason}
			<div class="rounded-lg border border-neutral-200 bg-surface p-6 text-sm text-neutral-700" role="alert">
				<h2 class="mb-2 font-display text-lg font-semibold text-neutral-900">Not possible at this address</h2>
				<p>{reason}</p>
			</div>
		{:else}
			<div class="rounded-lg border border-neutral-200 bg-surface p-5 shadow-sm sm:p-6">
				{#if step === 'code' && made}
					{#if uncertain && !busy}
						<p class="mb-6 rounded-md bg-warning-light px-4 py-3 text-sm text-neutral-900" role="alert">
							The server did not answer, so the event may have been created or not. Please try again: it is created only once. Keep the
							passphrase and this code.
						</p>
					{/if}
					<RecoveryCode
						code={made.code}
						madeAt={made.madeAt}
						title={form.title.trim()}
						confirmLabel="Create Sealed Event"
						{busy}
						onconfirm={create}
						oncancel={uncertain ? undefined : () => (step = 'form')}
					/>
				{:else}
					<SealedFacts />
					<form onsubmit={prepare} class="mt-6 space-y-6 border-t border-neutral-200 pt-6" novalidate>
						<EventFields bind:form {errors} />
						<fieldset class="border-t border-neutral-200 pt-6">
							<legend class="float-left mb-4 w-full text-sm font-semibold text-neutral-900">Your key to the guest list</legend>
							<div class="clear-both">
								<PassphraseFields bind:choice title={form.title} {checked} />
							</div>
						</fieldset>
						<div class="flex items-center justify-end gap-4 border-t border-neutral-200 pt-6">
							<Button type="submit" loading={busy}>Next: recovery code</Button>
						</div>
					</form>
				{/if}
			</div>
		{/if}
	</div>
</SealedShell>
