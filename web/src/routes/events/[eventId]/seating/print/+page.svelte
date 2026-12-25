<script lang="ts">
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import type { ApiError, Event } from '#lib/types/index.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import { questionLabel } from '#lib/seating/plan.js';
	import { SeatingPlan } from '#lib/seating/store.svelte.js';
	import type { Guest, Question, SeatingTable } from '#lib/seating/types.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import Room from '#lib/components/seating/Room.svelte';

	// What goes to the venue, the caterer and the door. The browser's print dialog
	// does the rest, "Save as PDF" included.

	const eventId = page.params.eventId ?? '';
	const seating = new SeatingPlan(eventId);
	let event = $state<Event | null>(null);

	type Sheet = 'chart' | 'names' | 'cards' | 'caterer';
	const sheets: [Sheet, string][] = [['chart', 'Seating chart'], ['names', 'List by name'], ['cards', 'Place cards'], ['caterer', 'Caterer sheet']];
	let sheet = $state<Sheet>('chart');

	onMount(() => {
		seating.load();
		api.get<{ data: Event }>(`/events/${eventId}`).then((r) => (event = r.data)).catch(() => {});
	});

	const byName = (a: Guest, b: Guest) => a.name.localeCompare(b.name);
	const tableName = (g: Guest) => seating.table.get(seating.plan.places[g.id]?.table)?.name ?? 'No place yet';
	const count = (t: SeatingTable) => seating.at.get(t.id)?.length ?? 0;
	const names = $derived(seating.coming.toSorted(byName));
	/** Each table with its people, and last those without one, so that nobody is missing. */
	const groups = $derived([
		...seating.plan.tables.map((t) => ({ name: t.name, seats: t.seats, people: seating.at.get(t.id) ?? [] })).filter((g) => g.people.length > 0),
		...(seating.unseated.length ? [{ name: 'No place yet', seats: 0, people: seating.unseated }] : [])
	]);
	const cards = $derived(groups.flatMap((g) => (g.seats ? g.people.map((guest) => ({ guest, table: g.name })) : [])));

	/**
	 * How many chose what, as in "3 Fish, 4 Pasta, 1 no answer". A question for the
	 * party counts once for each party that has its spokesperson here.
	 */
	function tally(people: Guest[], question: Question): string {
		const votes = new Map<string, number>();
		let none = 0;
		for (const g of people) {
			const answer = g.answers?.[question.id];
			if (!answer && !question.perPerson && !g.replied) continue;
			if (answer) votes.set(answer, (votes.get(answer) ?? 0) + 1);
			else none++;
		}
		const parts = [...votes].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([answer, n]) => `${n} ${answer}`);
		return [...parts, ...(none ? [`${none} no answer`] : [])].join(', ');
	}
	/** All that one person's row says: the own notes and what was answered. */
	function notes(guest: Guest, group: Guest[]): string[] {
		const own = [...(guest.dietaryNotes ? [guest.dietaryNotes] : []), ...answered(guest, (q) => `${questionLabel(q)}:`)];
		// Whoever sits apart from the one who answered would otherwise be forgotten.
		const speaker = guest.replied ? undefined : seating.coming.find((g) => g.party === guest.party && g.replied);
		if (!speaker || group.includes(speaker)) return own;
		const forAll = answered(speaker, (q) => q.label);
		return forAll.length ? [...own, `${speaker.name} answered for the party: ${forAll.join('; ')}`] : own;
	}
	function answered(guest: Guest, label: (q: Question) => string): string[] {
		return seating.questions.filter((q) => !q.perPerson && guest.answers?.[q.id]).map((q) => `${label(q)} ${guest.answers?.[q.id]}`);
	}
	const each = $derived(seating.questions.filter((q) => q.perPerson));
	const withDiet = $derived(seating.coming.filter((g) => g.dietaryNotes).length);

	const persons = (people: Guest[]) => {
		const children = people.filter((g) => g.child).length;
		return `${people.length} ${people.length === 1 ? 'person' : 'people'}${children ? `, ${children} of them ${children === 1 ? 'a child' : 'children'}` : ''}`;
	};
	const today = new Date().toLocaleDateString('en-US', { year: 'numeric', month: 'long', day: 'numeric' });

	async function download() {
		try {
			await api.download(`/seating/event/${eventId}/export`, 'seating-plan.csv');
		} catch (err) {
			toast.error((err as ApiError).message || 'The list could not be downloaded.');
		}
	}
</script>

<svelte:head>
	<title>{sheets.find(([s]) => s === sheet)?.[1]}{event ? ` - ${event.title}` : ''}</title>
	{@html '<style>@page { margin: 12mm }</style>'}
</svelte:head>

<div class="min-h-screen bg-neutral-50 print:bg-white">
	<div class="no-print border-b border-neutral-200 bg-surface px-4 py-3">
		<div class="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-3">
			<a href="/events/{eventId}/seating" class="text-sm text-primary hover:text-primary-hover">&larr; Back to the seating plan</a>
			<div class="flex gap-2">
				<Button variant="outline" class="min-h-11" onclick={download}>Download as CSV</Button>
				<Button class="min-h-11" onclick={() => window.print()}>Print or save as PDF</Button>
			</div>
			<div class="grid w-full grid-cols-2 gap-1 rounded-lg border border-neutral-200 p-1 sm:grid-cols-4" role="group" aria-label="What to print">
				{#each sheets as [value, label]}
					<button type="button" aria-pressed={sheet === value} onclick={() => (sheet = value)} class="min-h-11 rounded-md px-3 text-sm font-medium focus:outline-none focus-visible:ring-2 focus-visible:ring-primary {sheet === value ? 'bg-primary-lighter text-primary' : 'text-neutral-600'}">{label}</button>
				{/each}
			</div>
		</div>
	</div>

	{#if seating.loading}
		<div class="flex justify-center py-16"><Spinner size="lg" class="text-primary" /></div>
	{:else if seating.error}
		<p class="py-16 text-center text-neutral-700">{seating.error}</p>
	{:else}
		<!-- Paper is white, whatever the theme of the page. -->
		<main class="paper mx-auto my-6 max-w-5xl bg-white p-5 shadow-md sm:p-10 print:m-0 print:max-w-none print:p-0 print:shadow-none">
			{#if sheet !== 'cards'}
				<header class="mb-5 border-b border-neutral-300 pb-3">
					<h1 class="font-display text-2xl font-bold">{event?.title ?? 'Seating plan'}</h1>
					<p class="text-sm text-neutral-600">{sheets.find(([s]) => s === sheet)?.[1]}{event ? ` · ${formatDateTime(event.eventDate, event.timezone)}` : ''} &middot; as of {today}</p>
				</header>
			{/if}

			{#if names.length === 0}
				<p class="py-8 text-center text-neutral-600">Nobody is coming yet.</p>
			{:else if sheet === 'chart'}
				<Room tables={seating.plan.tables} {count} still />
				<div class="mt-6 gap-6 [column-count:2] sm:[column-count:3]">
					{#each groups as group}
						<section class="mb-4 break-inside-avoid">
							<h2 class="border-b border-neutral-300 text-sm font-semibold">{group.name}</h2>
							<ul class="mt-1 text-sm leading-snug">
								{#each group.people as guest (guest.id)}<li>{guest.name}</li>{/each}
							</ul>
						</section>
					{/each}
				</div>
			{:else if sheet === 'names'}
				<ul class="gap-8 text-sm sm:[column-count:2]">
					{#each names as guest (guest.id)}
						<li class="flex break-inside-avoid items-baseline gap-2 py-0.5">
							<span>{guest.name}</span><span class="min-w-4 flex-1 border-b border-dotted border-neutral-400"></span><span class="font-medium">{tableName(guest)}</span>
						</li>
					{/each}
				</ul>
			{:else if sheet === 'cards'}
				<div class="grid grid-cols-1 sm:grid-cols-2 print:grid-cols-2">
					{#each cards as { guest, table } (guest.id)}
						<div class="card flex break-inside-avoid flex-col items-center justify-center border border-dashed border-neutral-300 px-4 text-center">
							<p class="font-display font-bold break-words max-w-full {guest.name.length > 24 ? 'text-xl' : 'text-3xl'}">{guest.name}</p>
							<p class="mt-2 text-sm text-neutral-600">{table}</p>
						</div>
					{/each}
				</div>
				<p class="no-print mt-4 text-center text-sm text-neutral-600">Ten cards on a page. Print on card stock and cut along the lines.</p>
			{:else}
				<section class="mb-6 rounded border border-neutral-300 p-4 text-sm">
					<h2 class="font-semibold">All tables: {persons(seating.coming)}</h2>
					{#each seating.questions as q}<p class="mt-1">{questionLabel(q)}: {tally(seating.coming, q)}</p>{/each}
					<p class="mt-1">{withDiet} {withDiet === 1 ? 'person has' : 'people have'} a diet note. Notes and answers can also be about others in the party.</p>
				</section>
				{#each groups as group}
					<section class="mb-6 break-inside-avoid">
						<h2 class="border-b border-neutral-400 pb-1 font-semibold">{group.name} <span class="font-normal text-neutral-600">&middot; {persons(group.people)}</span></h2>
						{#each each as q}<p class="mt-1 text-sm">{q.label}: {tally(group.people, q)}</p>{/each}
						<table class="mt-2 w-full text-left text-sm">
							<tbody>
								{#each group.people as guest (guest.id)}
									<tr class="border-b border-neutral-200 align-top">
										<td class="w-2/5 py-1 pr-3">{guest.name}{guest.child ? ' (child)' : ''}</td>
										{#each each as q}<td class="py-1 pr-3">{guest.answers?.[q.id] ?? ''}</td>{/each}
										<td class="w-2/5 py-1 font-semibold break-words">{#each notes(guest, group.people) as note}<p>{note}</p>{/each}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</section>
				{/each}
			{/if}
		</main>
	{/if}
</div>

<style>
	/* The light colours of the theme, also when the page is dark. */
	.paper {
		--color-primary: #e54666;
		--color-surface: #ffffff;
		--color-warning: #d97706;
		--color-warning-light: #fef3c7;
		--color-neutral-50: #fafaf9;
		--color-neutral-200: #e7e5e4;
		--color-neutral-300: #d6d3d1;
		--color-neutral-400: #a8a29e;
		--color-neutral-600: #57534e;
		--color-neutral-900: #1c1917;
		color: #1c1917;
	}
	.card {
		height: 54mm;
	}
	@media print {
		.no-print {
			display: none;
		}
		.paper {
			print-color-adjust: exact;
			-webkit-print-color-adjust: exact;
		}
	}
</style>
