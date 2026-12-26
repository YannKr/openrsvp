<script lang="ts">
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api } from '#lib/api/client.js';
	import type { ApiError, Event } from '#lib/types/index.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import type { SignupList } from '#lib/signup/types.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	// For the wall or the clipboard. Open places are lines to write a name on.

	const eventId = page.params.eventId ?? '';
	const mostLines = 12;
	let event = $state<Event | null>(null);
	let lists = $state<SignupList[] | null>(null);
	let error = $state('');
	let notes = $state(true);
	const today = new Date().toLocaleDateString('en-US', { year: 'numeric', month: 'long', day: 'numeric' });

	onMount(() => {
		api.get<{ data: Event }>(`/events/${eventId}`).then((r) => (event = r.data)).catch(() => {});
		api.get<{ data: SignupList[] }>(`/signup-lists/event/${eventId}`).then((r) => (lists = r.data)).catch((err) => (error = (err as ApiError).message || 'The lists could not be loaded.'));
	});
</script>

<svelte:head>
	<title>Sign-up lists{event ? ` - ${event.title}` : ''}</title>
	{@html '<style>@page { margin: 12mm }</style>'}
</svelte:head>

<div class="min-h-screen bg-neutral-50 print:bg-white">
	<div class="no-print border-b border-neutral-200 bg-surface px-4 py-3">
		<div class="mx-auto flex max-w-3xl flex-wrap items-center justify-between gap-3">
			<a href="/events/{eventId}/signups" class="text-sm text-primary hover:text-primary-hover">&larr; Back to the lists</a>
			<label class="flex min-h-11 items-center gap-2 text-sm text-neutral-700"><input type="checkbox" bind:checked={notes} class="h-5 w-5 rounded border-neutral-300 text-primary focus:ring-primary/40" /> With the notes of guests</label>
			<Button class="min-h-11" onclick={() => window.print()}>Print or save as PDF</Button>
		</div>
	</div>

	{#if error}
		<p class="py-16 text-center text-neutral-700">{error}</p>
	{:else if !lists}
		<div class="flex justify-center py-16"><Spinner size="lg" class="text-primary" /></div>
	{:else}
		<!-- Paper is white, whatever the theme of the page. -->
		<main class="paper mx-auto my-6 max-w-3xl bg-white p-5 shadow-md sm:p-10 print:m-0 print:max-w-none print:p-0 print:shadow-none">
			<header class="mb-5 border-b border-neutral-300 pb-3">
				<h1 class="font-display text-2xl font-bold break-words">{event?.title ?? 'Sign-up lists'}</h1>
				<p class="text-sm text-neutral-600">{event ? `${formatDateTime(event.eventDate, event.timezone)} · ` : ''}as of {today}</p>
			</header>
			{#each lists as list (list.id)}
				<section class="mb-8">
					<h2 class="border-b border-neutral-400 pb-1 text-lg font-semibold break-words">{list.title}</h2>
					{#each list.items as item (item.id)}
						{@const left = item.needed - item.taken}
						<div class="grid break-inside-avoid grid-cols-5 gap-4 border-b border-neutral-200 py-2 text-sm">
							<div class="col-span-2 min-w-0 break-words">
								<p class="font-semibold">{item.name} <span class="font-normal text-neutral-600">&middot; {item.needed}</span></p>
								{#if item.time}<p>{item.time}</p>{/if}
								{#if item.note}<p class="text-neutral-600">{item.note}</p>{/if}
							</div>
							<ul class="col-span-3 min-w-0 break-words">
								{#each item.signUps as by (by.attendeeId)}
									<li class="py-0.5">{by.name}{by.quantity > 1 ? ` × ${by.quantity}` : ''}{#if notes && by.note}<span class="text-neutral-600">&nbsp;&middot; {by.note}</span>{/if}</li>
								{/each}
								{#each { length: Math.min(left, mostLines) }}<li class="h-7 border-b border-dotted border-neutral-400"><span class="sr-only">Open</span></li>{/each}
								{#if left > mostLines}<li class="pt-1 text-neutral-600">and {left - mostLines} more</li>{/if}
							</ul>
						</div>
					{/each}
				</section>
			{:else}
				<p class="py-8 text-center text-neutral-600">There are no lists yet.</p>
			{/each}
		</main>
	{/if}
</div>

<style>
	/* The light colours of the theme, also when the page is dark. */
	.paper {
		--color-neutral-200: #e7e5e4;
		--color-neutral-300: #d6d3d1;
		--color-neutral-400: #a8a29e;
		--color-neutral-600: #57534e;
		color: #1c1917;
	}
	@media print {
		.no-print {
			display: none;
		}
	}
</style>
