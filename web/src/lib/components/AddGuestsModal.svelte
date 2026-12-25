<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { api } from '#lib/api/client.js';
	import type { ApiError, CSVImportResult, ImportRowResult } from '#lib/types/index.js';
	import { parseGuestList, type GuestEntry } from '#lib/utils/guestList.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';

	interface Props {
		open?: boolean;
		eventId: string;
		/** Called when the dialog closes after at least one guest was added. */
		onadded: () => void;
	}

	let { open = $bindable(false), eventId, onadded }: Props = $props();

	// A longer list is easier to check in a file than in this form.
	const MAX_ROWS = 50;

	interface Row extends GuestEntry {
		key: number;
		/** Why the server did not add this guest. */
		problem: string;
	}

	let nextKey = 0;
	function newRow(guest: Partial<GuestEntry> = {}): Row {
		return { key: nextKey++, name: '', email: '', phone: '', problem: '', ...guest };
	}

	let rows: Row[] = $state([newRow()]);
	let sendInvitations = $state(false);
	let saving = $state(false);
	let error = $state('');
	let added: ImportRowResult[] = $state([]);
	let invitationsRequested = $state(false);
	let listChanged = false;
	let summary: HTMLDivElement | undefined = $state();

	const isBlank = (row: GuestEntry) => !row.name.trim() && !row.email.trim() && !row.phone.trim();
	const filledRows = $derived(rows.filter((row) => !isBlank(row)));
	const withoutEmail = $derived(filledRows.filter((row) => !row.email.trim()));

	// Rows that were not saved stay when the dialog is closed by accident.
	$effect(() => {
		if (!open) {
			// Once, not after every guest: the RSVP endpoints allow 30 requests a minute.
			if (listChanged) untrack(onadded);
			listChanged = false;
			return;
		}
		untrack(() => {
			added = [];
			error = '';
			focusName(rows[0].key);
		});
	});

	async function focusName(key: number) {
		await tick();
		document.getElementById(`input-guestName${key}`)?.focus();
	}

	// On a phone the button is far below the message.
	$effect(() => {
		if (error || added.length > 0) summary?.scrollIntoView({ block: 'nearest' });
	});

	function addRow() {
		const row = newRow();
		rows.push(row);
		focusName(row.key);
	}

	function removeRow(key: number) {
		rows = rows.filter((row) => row.key !== key);
		if (rows.length === 0) rows = [newRow()];
		focusName(rows[0].key);
	}

	/**
	 * Spread a pasted list over the rows, starting at the given one. Returns
	 * false for text that belongs in a single field.
	 */
	function spread(row: Row, text: string, rowIsFree: boolean): boolean {
		const guests = parseGuestList(text);
		const hasContact = guests.some((guest) => guest.email || guest.phone);
		const isList =
			guests.length > 1
				? hasContact || /[\r\n]/.test(text.trim())
				: hasContact && guests[0].name !== '';
		if (!isList) return false;

		const index = rows.indexOf(row);
		const others = rows.filter((other) => other !== row && !isBlank(other)).length;
		if (others + guests.length + (rowIsFree ? 0 : 1) > MAX_ROWS) {
			error = `That is a list of ${guests.length} guests. You can enter up to ${MAX_ROWS} here. Use Import CSV for more.`;
			return true;
		}

		error = '';
		const pasted = guests.map((guest) => newRow(guest));
		// Keep the key of a free row, so the field in use keeps the focus.
		if (rowIsFree) pasted[0].key = row.key;
		rows = [
			...rows.slice(0, index).filter((other) => !isBlank(other)),
			...(rowIsFree ? [] : [row]),
			...pasted,
			...rows.slice(index + 1).filter((other) => !isBlank(other))
		];
		return true;
	}

	function handlePaste(e: ClipboardEvent, row: Row) {
		if (spread(row, e.clipboardData?.getData('text/plain') ?? '', isBlank(row))) {
			e.preventDefault();
		}
	}

	// Some phone keyboards insert the clipboard without a paste event, and a
	// guest can be typed as "Ana Ruiz <ana@example.com>" too.
	function handleChange(e: Event, row: Row) {
		const text = (e.target as HTMLInputElement).value;
		const isOnlyField = [row.name, row.email, row.phone].filter((value) => value.trim()).length === 1;
		if (isOnlyField) spread(row, text, true);
	}

	async function submit() {
		added = [];
		error = '';
		if (filledRows.length === 0) {
			rows[0].problem = 'enter a name, and an email or a phone number';
			return;
		}

		saving = true;
		const sent = filledRows;
		try {
			const res = await api.post<{ data: CSVImportResult }>(`/rsvp/event/${eventId}/import`, {
				rows: sent.map(({ name, email, phone }) => ({ name, email, phone })),
				sendInvitations,
				source: 'manual'
			});
			const outcomes = res.data.rows;
			invitationsRequested = sendInvitations;
			added = outcomes.filter((outcome) => outcome.status === 'added');
			// Only what still needs attention stays in the form.
			rows = sent
				.map((row, i) => ({ ...row, problem: outcomes[i].reason ?? '' }))
				.filter((_, i) => outcomes[i].status !== 'added');
			if (rows.length === 0) rows = [newRow()];
			if (added.length > 0) {
				// The dialog may have been closed while the request was running.
				if (open) listChanged = true;
				else onadded();
			}
		} catch (err) {
			error = (err as ApiError).message || 'Failed to add guests';
		} finally {
			saving = false;
		}
	}

	function names(guests: { name: string }[]): string {
		const shown = guests.slice(0, 5).map((guest) => guest.name);
		if (guests.length > shown.length) shown.push(`${guests.length - shown.length} more`);
		return shown.length > 1 ? `${shown.slice(0, -1).join(', ')} and ${shown.at(-1)}` : shown[0];
	}

	const invitedCount = $derived(added.filter((guest) => guest.invited).length);
	const addedWithoutEmail = $derived(added.filter((guest) => !guest.email));
	const problemCount = $derived(rows.filter((row) => row.problem).length);
</script>

<Modal bind:open title="Add Guests">
	<form
		class="space-y-4"
		novalidate
		onsubmit={(e) => {
			e.preventDefault();
			submit();
		}}
	>
		<div>
			<div aria-live="polite" bind:this={summary}>
				{#if added.length > 0}
					<div class="mb-3 rounded-lg border border-success bg-success-light px-4 py-3 text-sm text-success break-words">
						<p class="font-medium">Added {names(added)}.</p>
						{#if invitationsRequested}
							{#if invitedCount > 0}
								<p>Invitations on their way: {invitedCount}. Email Delivery on the event page shows the progress.</p>
							{/if}
							{#if addedWithoutEmail.length > 0}
								<p>No invitation for {names(addedWithoutEmail)}: no email address.</p>
							{/if}
							{#if invitedCount + addedWithoutEmail.length < added.length}
								<p>No invitations were sent, because this server cannot send email.</p>
							{/if}
						{/if}
					</div>
				{/if}
				{#if problemCount > 0 && added.length > 0}
					<p class="mb-3 text-sm text-neutral-700">
						Not added: {problemCount}. Correct or remove {problemCount === 1 ? 'this guest' : 'these guests'} below.
					</p>
				{/if}
				{#if error}
					<p class="mb-3 rounded-lg border border-error bg-error-light px-4 py-3 text-sm text-error">{error}</p>
				{/if}
			</div>

			<p class="text-sm text-neutral-600">
				Enter a name, and an email or a phone number with its country code. You can also paste a list, such as
				“Ana Ruiz &lt;ana@example.com&gt;, Ben Lee &lt;ben@example.com&gt;”.
			</p>
		</div>

		{#each rows as row, i (row.key)}
			<fieldset
				class="min-w-0 rounded-lg border p-3 {row.problem ? 'border-error' : 'border-neutral-200'}"
				aria-describedby={row.problem ? `guest-problem-${row.key}` : undefined}
				disabled={saving}
				onpaste={(e) => handlePaste(e, row)}
				onchange={(e) => handleChange(e, row)}
			>
				<legend class="sr-only">Guest {i + 1}</legend>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<div class="flex items-end gap-2 sm:col-span-2">
						<Input label="Name" name="guestName{row.key}" bind:value={row.name} class="min-w-0 flex-1" />
						{#if rows.length > 1}
							<button
								type="button"
								onclick={() => removeRow(row.key)}
								aria-label="Remove guest {i + 1} from this form"
								class="rounded-md p-2 text-neutral-400 transition-colors duration-short ease-out hover:bg-neutral-100 hover:text-neutral-600 focus:outline-none focus:ring-2 focus:ring-primary"
							>
								<svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
									<path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
								</svg>
							</button>
						{/if}
					</div>
					<Input label="Email" name="guestEmail{row.key}" type="email" bind:value={row.email} />
					<Input label="Phone" name="guestPhone{row.key}" type="tel" bind:value={row.phone} />
				</div>
				{#if row.problem}
					<p id="guest-problem-{row.key}" class="mt-2 break-words text-sm text-error first-letter:uppercase">
						{row.problem}
					</p>
				{/if}
			</fieldset>
		{/each}

		{#if rows.length < MAX_ROWS}
			<Button variant="ghost" size="sm" onclick={addRow} disabled={saving}>+ Add another guest</Button>
		{/if}

		<div>
			<label class="flex cursor-pointer items-center gap-3">
				<input
					type="checkbox"
					bind:checked={sendInvitations}
					disabled={saving}
					class="rounded border-neutral-300 text-primary focus:ring-primary/40"
				/>
				<span class="text-sm text-neutral-700">Send invitation emails</span>
			</label>
			{#if sendInvitations && withoutEmail.length > 0}
				<p class="mt-1 text-sm text-neutral-500">
					Guests without an email address will be added, but get no invitation.
				</p>
			{/if}
		</div>

		<div class="flex justify-end gap-3 border-t border-neutral-200 pt-4">
			<Button variant="outline" size="sm" onclick={() => (open = false)}>
				{added.length > 0 ? 'Done' : 'Cancel'}
			</Button>
			<Button type="submit" size="sm" loading={saving}>
				{filledRows.length > 1 ? `Add ${filledRows.length} Guests` : 'Add Guest'}
			</Button>
		</div>
	</form>
</Modal>
