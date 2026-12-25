<script lang="ts">
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { currentUser } from '#lib/stores/auth.js';
	import { events, eventsLoading } from '#lib/stores/events.js';
	import { formatDateTime, daysUntil } from '#lib/utils/dates.js';
	import type { Event } from '#lib/types/index.js';
	import AppShell from '#lib/components/layout/AppShell.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Badge from '#lib/components/ui/Badge.svelte';
	import Card from '#lib/components/ui/Card.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import { onMount } from 'svelte';

	interface SealedItem {
		id: string;
		title: string;
		eventDate: string;
		timezone: string;
		cancelled: boolean;
		replies: number;
	}
	let sealed: SealedItem[] = $state([]);

	onMount(async () => {
		$eventsLoading = true;
		api.get<{ data: SealedItem[] }>('/sealed').then((result) => (sealed = result.data)).catch(() => {
			toast.error('Failed to load your sealed events');
		});
		try {
			const result = await api.get<{ data: Event[] }>('/events');
			$events = result.data;
		} catch (err: unknown) {
			const apiErr = err as { message?: string };
			toast.error(apiErr.message || 'Failed to load events');
		} finally {
			$eventsLoading = false;
		}
	});

	function statusVariant(status: Event['status']): 'success' | 'warning' | 'error' | 'info' | 'neutral' {
		const map: Record<Event['status'], 'success' | 'warning' | 'error' | 'info' | 'neutral'> = {
			draft: 'neutral',
			published: 'success',
			cancelled: 'error',
			archived: 'warning'
		};
		return map[status];
	}
</script>

<svelte:head>
	<title>My Events -- OpenRSVP</title>
</svelte:head>

<AppShell>
	<div class="flex items-center justify-between mb-8">
		<h1 class="text-2xl font-bold font-display text-neutral-900">My Events</h1>
		<div class="flex items-center gap-3">
			<Button variant="outline" href="/events/series">Series</Button>
			<Button href="/events/new">Create Event</Button>
		</div>
	</div>

	{#if $eventsLoading}
		<div class="flex items-center justify-center py-16">
			<Spinner size="lg" class="text-primary" />
		</div>
	{:else if $events.length === 0 && !sealed.length}
		<!-- Empty state -->
		<Card>
			<div class="text-center py-12">
				<svg
					class="mx-auto h-12 w-12 text-neutral-400"
					fill="none"
					viewBox="0 0 24 24"
					stroke="currentColor"
				>
					<path
						stroke-linecap="round"
						stroke-linejoin="round"
						stroke-width="1.5"
						d="M8 7V3m8 4V3m-9 8h10M5 21h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z"
					/>
				</svg>
				<h3 class="mt-4 text-lg font-medium font-display text-neutral-900">No events yet</h3>
				<p class="mt-2 text-sm text-neutral-500">Get started by creating your first event.</p>
				<div class="mt-6">
					<Button href="/events/new">Create Your First Event</Button>
				</div>
			</div>
		</Card>
	{:else}
		<!-- Event grid -->
		<div class="grid grid-cols-1 md:grid-cols-2 gap-6">
			{#each $events as event (event.id)}
				<a href="/events/{event.id}" class="block group">
					<Card class="transition-shadow group-hover:shadow-md">
						<div class="flex items-start justify-between">
							<div class="flex-1 min-w-0">
								<h3
									class="text-lg font-semibold font-display text-neutral-900 group-hover:text-primary transition-colors truncate"
								>
									{event.title}
								</h3>
								<p class="mt-1 text-sm text-neutral-600">{formatDateTime(event.eventDate, event.timezone)}</p>
								{#if event.location}
									<p class="mt-1 text-sm text-neutral-500 flex items-center gap-1">
										<svg
											class="h-4 w-4 shrink-0"
											fill="none"
											viewBox="0 0 24 24"
											stroke="currentColor"
										>
											<path
												stroke-linecap="round"
												stroke-linejoin="round"
												stroke-width="2"
												d="M17.657 16.657L13.414 20.9a1.998 1.998 0 01-2.827 0l-4.244-4.243a8 8 0 1111.314 0z"
											/>
											<path
												stroke-linecap="round"
												stroke-linejoin="round"
												stroke-width="2"
												d="M15 11a3 3 0 11-6 0 3 3 0 016 0z"
											/>
										</svg>
										<span class="truncate">{event.location}</span>
									</p>
								{/if}
							</div>
							<div class="flex items-center gap-2">
								{#if event.seriesId}
									<span class="inline-flex items-center rounded-full bg-primary-lighter px-2 py-0.5 text-xs font-medium text-primary">Series</span>
								{/if}
								{#if event.organizerId !== $currentUser?.id}
									<span class="inline-flex items-center rounded-full bg-info-light px-2 py-0.5 text-xs font-medium text-info">Co-host</span>
								{/if}
								<Badge variant={statusVariant(event.status)}>
									{event.status}
								</Badge>
							</div>
						</div>
						<div class="mt-4 flex items-center justify-between text-xs text-neutral-500">
							<span>
								{#if daysUntil(event.eventDate) > 0}
									{daysUntil(event.eventDate)} days away
								{:else if daysUntil(event.eventDate) === 0}
									Today
								{:else}
									{Math.abs(daysUntil(event.eventDate))} days ago
								{/if}
							</span>
							<span class="font-mono text-neutral-400">{event.shareToken}</span>
						</div>
					</Card>
				</a>
			{/each}
		</div>
	{/if}

	{#if sealed.length}
		<h2 class="mt-10 mb-4 text-lg font-semibold font-display text-neutral-900">Sealed events</h2>
		<div class="grid grid-cols-1 md:grid-cols-2 gap-6">
			{#each sealed as event (event.id)}
				<a href="/events/sealed/{event.id}" class="block group">
					<Card class="group-hover:shadow-md">
						<div class="flex items-start justify-between gap-2">
							<h3 class="min-w-0 truncate text-lg font-semibold font-display text-neutral-900 group-hover:text-primary transition-colors">{event.title}</h3>
							<Badge variant={event.cancelled ? 'error' : 'info'}>{event.cancelled ? 'cancelled' : 'sealed'}</Badge>
						</div>
						<p class="mt-1 text-sm text-neutral-600">{formatDateTime(event.eventDate, event.timezone)}</p>
						<p class="mt-4 text-xs text-neutral-500">{event.replies} locked {event.replies === 1 ? 'answer' : 'answers'}</p>
					</Card>
				</a>
			{/each}
		</div>
	{/if}
</AppShell>
