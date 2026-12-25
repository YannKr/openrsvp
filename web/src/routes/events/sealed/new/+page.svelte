<script lang="ts">
	import { goto } from '$app/navigation';
	import { api } from '#lib/api/client.js';
	import { currentUser } from '#lib/stores/auth.js';
	import { toast } from '#lib/stores/toast.js';
	import AppShell from '#lib/components/layout/AppShell.svelte';
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EventFields, { formErrors, toDetails, toPublic, type EventForm } from '#lib/sealed/EventFields.svelte';
	import PassphraseFields from '#lib/sealed/PassphraseFields.svelte';
	import RecoveryCode from '#lib/sealed/RecoveryCode.svelte';
	import SealedFacts from '#lib/sealed/SealedFacts.svelte';
	import { lockWithNewCode, lockWithPassphrase, newEvent, sealDetails, type HostKeys } from '#lib/sealed/protocol.js';
	import { opened, unavailable } from '#lib/sealed/store.js';

	const reason = unavailable();

	let form: EventForm = $state({
		title: '', eventDate: '', endDate: '', rsvpDeadline: '', location: '', description: '', retentionDays: '30',
		timezone: $currentUser?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || ''
	});
	let errors: Record<string, string> = $state({});
	let passphrase = $state('');
	let fields: PassphraseFields | undefined = $state();
	let checked = $state(false);
	let busy = $state(false);

	/** Made in the first step and sent in the second, when the host has the code. */
	let made: { keys: HostKeys; vault: string; passphraseLock: string; recoveryLock: string; code: string } | undefined = $state.raw();

	async function prepare(e: SubmitEvent) {
		e.preventDefault();
		errors = formErrors(form);
		checked = true;
		if (Object.keys(errors).length || !fields?.valid()) {
			toast.error('Please check the marked fields');
			return;
		}
		busy = true;
		try {
			const { keys, vault } = await newEvent();
			const passphraseLock = await lockWithPassphrase(keys, passphrase);
			const { code, lock } = await lockWithNewCode(keys);
			made = { keys, vault, passphraseLock, recoveryLock: lock, code };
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
		try {
			const { keys, vault, passphraseLock, recoveryLock } = made;
			const details = toDetails(form, 1, false);
			const body = {
				...toPublic(details, Number(form.retentionDays), await sealDetails(keys, details)),
				keys: keys.text, vault, passphraseLock, recoveryLock
			};
			const { data } = await api.post<{ data: { id: string } }>('/sealed', body);
			opened.set(data.id, keys);
			toast.success('Sealed event created');
			await goto(`/events/sealed/${data.id}`);
		} catch (err) {
			toast.error((err as { message?: string }).message || 'Failed to create the event');
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head>
	<title>Create Sealed Event -- OpenRSVP</title>
</svelte:head>

<AppShell>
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
				{#if made}
					<RecoveryCode
						code={made.code}
						title={form.title.trim()}
						confirmLabel="Create Sealed Event"
						{busy}
						onconfirm={create}
						oncancel={() => (made = undefined)}
					/>
				{:else}
					<SealedFacts />
					<form onsubmit={prepare} class="mt-6 space-y-6 border-t border-neutral-200 pt-6" novalidate>
						<EventFields bind:form {errors} />
						<fieldset class="border-t border-neutral-200 pt-6">
							<legend class="float-left mb-4 w-full text-sm font-semibold text-neutral-900">Your key to the guest list</legend>
							<div class="clear-both">
								<PassphraseFields bind:this={fields} bind:passphrase title={form.title} {checked} />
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
</AppShell>
