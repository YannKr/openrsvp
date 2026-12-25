<script lang="ts">
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import type { ApiError, Attendee, Event } from '#lib/types/index.js';
	import { editList, listNames, readyMade, type Draft, type SignupItem, type SignupList, type SignUp } from '#lib/signup/types.js';
	import AppShell from '#lib/components/layout/AppShell.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import ListEditor from '#lib/components/signup/ListEditor.svelte';
	import SignUpForm from '#lib/components/signup/SignUpForm.svelte';

	const eventId = page.params.eventId ?? '';
	const base = `/signup-lists/event/${eventId}`;

	let event = $state<Event | null>(null);
	let coming = $state<Attendee[]>([]);
	let lists = $state<SignupList[]>([]);
	let loading = $state(true);
	let failed = $state('');

	let draft = $state<Draft | null>(null);
	let choosing = $state(false); // another ready-made list
	/** The item that gets a guest from the host, and who. */
	let adding = $state<{ item: string; guest: string; change?: SignUp } | null>(null);
	let removing = $state<SignupList | null>(null);
	let confirmRemove = $state(false);

	onMount(() => {
		load();
		api.get<{ data: Event }>(`/events/${eventId}`).then((r) => (event = r.data)).catch(() => {});
		loadGuests();
		// Guests sign up while the host does something else.
		const visible = () => { if (!document.hidden) { load(); loadGuests(); } };
		document.addEventListener('visibilitychange', visible);
		return () => document.removeEventListener('visibilitychange', visible);
	});

	async function load() {
		try {
			lists = (await api.get<{ data: SignupList[] }>(`/signup-lists/event/${eventId}`)).data;
			failed = '';
		} catch (err) {
			if (loading) failed = (err as ApiError).message || 'The lists could not be loaded.';
		} finally {
			loading = false;
		}
	}

	async function loadGuests() {
		try {
			const { data } = await api.get<{ data: Attendee[] }>(`/rsvp/event/${eventId}`);
			coming = data.filter((a) => a.rsvpStatus === 'attending').sort((a, b) => a.name.localeCompare(b.name));
		} catch {
			// The lists work without it.
		}
	}

	/** Does a change, shows the lists after it, and says when it did not work. */
	async function change(request: Promise<{ data: SignupList[] }>): Promise<boolean> {
		try {
			lists = (await request).data;
			return true;
		} catch (err) {
			toast.error((err as ApiError).message || 'That did not work. Please try again.');
			load();
			return false;
		}
	}

	async function save(d: Draft) {
		const { id, version, title } = d;
		const items = d.items.map(({ id, name, note, startsAt, endsAt, needed }) => ({ id, name, note, startsAt, endsAt, needed }));
		try {
			const saved = id
				? await api.put<{ data: SignupList[] }>(`/signup-lists/event/${eventId}/lists/${id}`, { title, version, items })
				: await api.post<{ data: SignupList[] }>(`/signup-lists/event/${eventId}`, { title, items });
			lists = saved.data;
			draft = null;
		} catch (err) {
			load();
			throw err;
		}
	}

	function start(d: Draft) {
		draft = d;
		choosing = false;
		adding = null;
		window.scrollTo({ top: 0 });
	}

	function move(n: number, by: number) {
		const ids = lists.map((l) => l.id);
		[ids[n], ids[n + by]] = [ids[n + by], ids[n]];
		change(api.put(`/signup-lists/event/${eventId}/order`, { lists: ids }));
	}

	async function signUp(item: SignupItem, guest: string, quantity: number, note: string) {
		try {
			lists = (await api.put<{ data: SignupList[] }>(`/signup-lists/event/${eventId}/items/${item.id}/guests/${guest}`, { quantity, note })).data;
			adding = null;
		} catch (err) {
			load();
			throw err;
		}
	}

	async function remove() {
		if (removing && (await change(api.delete(`/signup-lists/event/${eventId}/lists/${removing.id}`)))) confirmRemove = false;
	}

	async function download() {
		try {
			await api.download(`${base}/export`, 'sign-up-lists.csv');
		} catch (err) {
			toast.error((err as ApiError).message || 'The lists could not be downloaded.');
		}
	}

	const taken = (l: SignupList) => l.items.reduce((n, i) => n + i.taken, 0);
	const needed = (l: SignupList) => l.items.reduce((n, i) => n + i.needed, 0);
	const free = (item: SignupItem) => coming.filter((a) => !item.signUps.some((s) => s.attendeeId === a.id));
	const icon = 'min-h-11 min-w-11 rounded-md px-2 text-sm font-medium text-neutral-700 hover:bg-neutral-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:text-neutral-300 disabled:hover:bg-transparent';
</script>

<svelte:head>
	<title>Sign-up lists{event ? ` - ${event.title}` : ''} -- OpenRSVP</title>
</svelte:head>

{#snippet choices()}
	<div class="grid gap-3 sm:grid-cols-2">
		{#each readyMade as option}
			<button type="button" onclick={() => start(option.draft(event))} class="rounded-lg border border-neutral-200 bg-surface p-4 text-left shadow-sm transition-colors hover:border-primary focus:outline-none focus-visible:ring-2 focus-visible:ring-primary">
				<span class="block font-semibold text-neutral-900">{option.name}</span>
				<span class="block text-sm text-neutral-600">{option.about}</span>
			</button>
		{/each}
	</div>
{/snippet}

<AppShell>
	<div class="mx-auto max-w-3xl">
		<a href="/events/{eventId}" class="text-sm text-primary hover:text-primary-hover">&larr; Back to the event</a>
		<div class="mt-3 mb-6 flex flex-wrap items-center justify-between gap-3">
			<h1 class="font-display text-2xl font-bold text-neutral-900">Sign-up lists</h1>
			{#if lists.length > 0 && !draft}
				<div class="flex flex-wrap gap-2">
					<Button variant="outline" class="min-h-11" href="/events/{eventId}/signups/print">Print</Button>
					<Button variant="outline" class="min-h-11" onclick={download}>Download as CSV</Button>
				</div>
			{/if}
		</div>

		{#if loading}
			<div class="flex justify-center py-16"><Spinner size="lg" class="text-primary" /></div>
		{:else if failed}
			<p class="py-16 text-center text-neutral-700">{failed}</p>
		{:else if draft}
			{#key draft}<ListEditor {draft} {save} cancel={() => (draft = null)} />{/key}
		{:else if lists.length === 0}
			<p class="mb-4 text-neutral-700">Let guests say what they bring or where they help. They sign up on their own RSVP page, and never more than you need. Start with a list and change it as you like.</p>
			{@render choices()}
		{:else}
			<div class="space-y-6">
				{#each lists as list, n (list.id)}
					<section aria-labelledby="list-{list.id}" class="rounded-lg border border-neutral-200 bg-surface shadow-sm">
						<div class="flex flex-wrap items-center gap-x-3 border-b border-neutral-200 px-4 py-2 sm:px-6">
							<h2 id="list-{list.id}" class="min-w-0 font-display text-lg font-semibold text-neutral-900 break-words">{list.title}</h2>
							<p class="text-sm text-neutral-600">{taken(list)} of {needed(list)} taken</p>
							<div class="-mr-2 ml-auto flex">
								{#if lists.length > 1}
									<button type="button" class={icon} aria-label="Move {list.title} up" disabled={n === 0} onclick={() => move(n, -1)}>&uarr;</button>
									<button type="button" class={icon} aria-label="Move {list.title} down" disabled={n === lists.length - 1} onclick={() => move(n, 1)}>&darr;</button>
								{/if}
								<button type="button" class={icon} aria-label="Edit {list.title}" onclick={() => start(editList(list))}>Edit</button>
								<button type="button" class={icon} aria-label="Delete {list.title}" onclick={() => { removing = list; confirmRemove = true; }}>Delete</button>
							</div>
						</div>
						<ul class="divide-y divide-neutral-200 px-4 sm:px-6">
							{#each list.items as item (item.id)}
								{@const left = item.needed - item.taken}
								<li class="py-3">
									<div class="flex items-start justify-between gap-3">
										<div class="min-w-0">
											<p class="font-medium text-neutral-900 break-words">{item.name}</p>
											{#if item.time}<p class="text-sm text-neutral-700">{item.time}</p>{/if}
											{#if item.note}<p class="text-sm text-neutral-600 break-words">{item.note}</p>{/if}
										</div>
										<p class="flex-none rounded-full px-2.5 py-0.5 text-sm font-medium {left ? 'bg-neutral-100 text-neutral-700' : 'bg-success-light text-neutral-900'}">{left ? `${left} of ${item.needed} open` : 'All taken'}</p>
									</div>
									{#if item.signUps.length > 0}
										<ul class="mt-1">
											{#each item.signUps as by (by.attendeeId)}
												<li class="text-sm text-neutral-900">
													<div class="flex items-center gap-1">
														<p class="min-w-0 flex-1 break-words">
															{by.name}{#if by.quantity > 1}<span class="font-semibold">&nbsp;&times; {by.quantity}</span>{/if}{#if by.note}<span class="text-neutral-600">&nbsp;&middot; {by.note}</span>{/if}
														</p>
														<button type="button" class={icon} aria-label="Change {by.name} for {item.name}" onclick={() => (adding = { item: item.id, guest: by.attendeeId, change: by })}>Change</button>
														<button type="button" class="{icon} text-lg" aria-label="Take {by.name} off {item.name}" onclick={() => change(api.delete(`/signup-lists/event/${eventId}/items/${item.id}/guests/${by.attendeeId}`))}>&times;</button>
													</div>
													{#if by.sameTimeAs}<p class="pb-1 text-neutral-600 break-words">At the same time as {listNames(by.sameTimeAs)}</p>{/if}
												</li>
											{/each}
										</ul>
									{/if}
									{#if adding?.item === item.id}
										{@const target = adding}
										{#if !target.change}
											<label class="mt-3 block text-sm text-neutral-700">Guest
												<select bind:value={target.guest} class="mt-1 block w-full rounded-md border border-neutral-300 bg-surface px-3 py-2.5 text-base text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary">
													{#each free(item) as guest (guest.id)}<option value={guest.id}>{guest.name}</option>{/each}
												</select>
											</label>
										{/if}
										{#key target.change}
											<SignUpForm
												name={item.name}
												max={left + (target.change?.quantity ?? 0)}
												quantity={target.change?.quantity}
												note={target.change?.note}
												submit={target.change ? `Save ${target.change.name}` : 'Sign up'}
												save={(quantity, note) => signUp(item, target.guest, quantity, note)}
												cancel={() => (adding = null)}
											/>
										{/key}
									{:else if left > 0 && free(item).length > 0}
										<button type="button" class="{icon} -ml-2 text-primary" aria-label="Sign up a guest for {item.name}" onclick={() => (adding = { item: item.id, guest: free(item)[0].id })}>+ Sign up a guest</button>
									{/if}
								</li>
							{/each}
						</ul>
					</section>
				{/each}
			</div>
			<div class="mt-6">
				{#if choosing}
					<h2 class="mb-3 font-semibold text-neutral-900">Start with</h2>
					{@render choices()}
				{:else}
					<Button class="min-h-11" onclick={() => (choosing = true)}>Add a list</Button>
				{/if}
			</div>
		{/if}
	</div>
</AppShell>

<Modal bind:open={confirmRemove} title="Delete this list?">
	<p class="text-neutral-700">
		"{removing?.title}" goes away for everybody.
		{#if removing && taken(removing) > 0}The sign-ups on it are lost, and the guests get no message about it.{/if}
	</p>
	{#snippet actions()}
		<Button variant="outline" class="min-h-11" onclick={() => (confirmRemove = false)}>Keep it</Button>
		<Button variant="danger" class="min-h-11" onclick={remove}>Delete list</Button>
	{/snippet}
</Modal>
