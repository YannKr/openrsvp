<script lang="ts">
	import { api } from '#lib/api/client.js';
	import type { ApiError } from '#lib/types/index.js';
	import { listNames, openEntry, people, type Entry, type GuestSignupItem, type GuestSignupList } from '#lib/signup/types.js';
	import SignUpForm from './SignUpForm.svelte';

	// The sign-up lists on a guest's own page.

	interface Props {
		lists: GuestSignupList[];
		token: string;
		status: string;
		/** Gets the lists again after something changed at the same moment. */
		reload: () => Promise<void>;
	}
	let { lists = $bindable(), token, status, reload }: Props = $props();

	const coming = $derived(status === 'attending');
	let open = $state<string | null>(null);
	const entries = $state<Record<string, Entry>>({});
	let withdrawing = $state<string | null>(null);
	/** What did not work, next to the item it is about, or at the top when that is gone. */
	let error = $state({ item: '', text: '' });

	const path = (item: GuestSignupItem) => `/signup-lists/public/${token}/items/${item.id}`;

	function show(item: GuestSignupItem) {
		openEntry(entries, item.id, item.mine);
		open = item.id;
		error = { item: '', text: '' };
	}

	function close(item: GuestSignupItem) {
		open = null;
		delete entries[item.id];
	}

	async function signUp(item: GuestSignupItem) {
		const { quantity, note, change } = entries[item.id];
		error = { item: '', text: '' };
		try {
			lists = (await api.put<{ data: GuestSignupList[] }>(path(item), { quantity, note, change })).data;
			close(item);
		} catch (err) {
			const { status } = err as ApiError;
			if (status === 404 || status === 409) await reload();
			const now = lists.flatMap((l) => l.items).find((i) => i.id === item.id);
			// The guest knows now, so the next click signs up on purpose.
			if (!now?.mine) entries[item.id].change = false;
			if (now && (now.left > 0 || now.mine)) throw err; // The form shows it.
			close(item);
			error = { item: now?.id ?? '', text: (err as ApiError).message ?? '' };
		}
	}

	async function withdraw(item: GuestSignupItem) {
		error = { item: '', text: '' };
		withdrawing = item.id;
		try {
			lists = (await api.delete<{ data: GuestSignupList[] }>(path(item))).data;
		} catch (err) {
			error = { item: item.id, text: (err as ApiError).message || 'That did not work. Please try again.' };
		} finally {
			withdrawing = null;
		}
	}
</script>

{#snippet problem()}
	<p role="alert" class="mt-3 rounded-md bg-warning-light border border-warning/20 px-4 py-3 text-sm text-neutral-900">{error.text}</p>
{/snippet}

<section id="sign-up" aria-labelledby="sign-up-title" class="bg-surface rounded-xl shadow-lg border border-neutral-200 p-6 sm:p-8 mb-6 scroll-mt-4">
	<h2 id="sign-up-title" class="font-display text-lg font-semibold text-neutral-900">Bring Something or Help</h2>
	{#if !coming}
		<p class="mt-1 text-sm text-neutral-600">
			{status === 'waitlisted' ? 'You can sign up as soon as you have a place.' : 'You can sign up when your reply is "Attending".'}
		</p>
	{/if}
	{#if error.text && !error.item}{@render problem()}{/if}

	{#each lists as list (list.id)}
		<h3 class="mt-5 text-sm font-semibold text-neutral-700 break-words">{list.title}</h3>
		<ul class="mt-1 divide-y divide-neutral-200">
			{#each list.items as item (item.id)}
				<li class="py-3">
					<div class="flex items-start justify-between gap-3">
						<div class="min-w-0">
							<p class="font-medium text-neutral-900 break-words">{item.name}</p>
							{#if item.time}<p class="text-sm text-neutral-700">{item.time}</p>{/if}
							{#if item.note}<p class="text-sm text-neutral-600 break-words">{item.note}</p>{/if}
							<p class="text-sm text-neutral-600">
								{#if item.left === 0}All taken{:else}{item.left} of {item.needed} still open{/if}
							</p>
							{#if item.others}<p class="text-sm text-neutral-600 break-words">{people(item.others)}</p>{/if}
						</div>
						{#if coming && !item.mine && item.left > 0 && open !== item.id}
							<button type="button" onclick={() => show(item)} aria-label="Sign up for {item.name}" class="min-h-11 flex-none rounded-md border border-primary px-4 text-sm font-semibold text-primary transition-colors hover:bg-primary-lighter focus:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2">Sign up</button>
						{/if}
					</div>
					{#if open === item.id}
						<SignUpForm
							name={item.name}
							max={item.left + (item.mine?.quantity ?? 0)}
							bind:entry={entries[item.id]}
							noteHelp="for the host"
							submit={item.mine ? 'Save' : 'Sign me up'}
							save={() => signUp(item)}
							cancel={() => close(item)}
						/>
					{:else if item.mine}
						<div class="mt-2 rounded-md border border-success/30 bg-success-light/40 px-3 py-2">
							<div class="flex flex-wrap items-center justify-between gap-x-3">
								<p class="min-w-0 text-sm text-neutral-900 break-words">
									<span class="font-semibold">You're signed up{item.mine.quantity > 1 ? ` for ${item.mine.quantity}` : ''}</span>{#if item.mine.note}: {item.mine.note}{/if}
								</p>
								<div class="-mx-2 flex">
									<button type="button" onclick={() => show(item)} aria-label="Change {item.name}" class="min-h-11 rounded-md px-2 text-sm font-medium text-primary hover:text-primary-hover focus:outline-none focus-visible:ring-2 focus-visible:ring-primary">Change</button>
									<button type="button" onclick={() => withdraw(item)} disabled={withdrawing === item.id} aria-label="Withdraw from {item.name}" class="min-h-11 rounded-md px-2 text-sm font-medium text-neutral-700 hover:text-neutral-900 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-50">Withdraw</button>
								</div>
							</div>
							{#if item.mine.sameTimeAs}
								<p class="pb-1 text-sm text-neutral-900 break-words">Just so you know: this is at the same time as {listNames(item.mine.sameTimeAs)}.</p>
							{/if}
						</div>
					{/if}
					{#if error.text && error.item === item.id}{@render problem()}{/if}
				</li>
			{/each}
		</ul>
	{/each}
</section>
