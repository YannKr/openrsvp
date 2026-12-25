<script lang="ts">
	import { page } from '$app/state';
	import { beforeNavigate } from '$app/navigation';
	import { onMount, tick } from 'svelte';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import type { ApiError } from '#lib/types/index.js';
	import { SeatingPlan } from '#lib/seating/store.svelte.js';
	import { addRule, addTables, byParty, fix, listNames, questionLabel, removeRule, removeTable, seat, setNeed, tidyRoom, unseat, updateTable } from '#lib/seating/plan.js';
	import type { Guest, Issue, Need, Plan, Rule, SeatingTable, Suggestion } from '#lib/seating/types.js';
	import AppShell from '#lib/components/layout/AppShell.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import SeatingSetup from '#lib/components/seating/SeatingSetup.svelte';
	import IncludeReplies from '#lib/components/seating/IncludeReplies.svelte';
	import PersonChip from '#lib/components/seating/PersonChip.svelte';
	import PeoplePicker from '#lib/components/seating/PeoplePicker.svelte';
	import TableDrawing from '#lib/components/seating/TableDrawing.svelte';
	import TableForm from '#lib/components/seating/TableForm.svelte';
	import TableMarks from '#lib/components/seating/TableMarks.svelte';
	import Room from '#lib/components/seating/Room.svelte';

	const eventId = page.params.eventId ?? '';
	const seating = new SeatingPlan(eventId);

	type View = 'tables' | 'people' | 'room' | 'wishes';
	let view = $state<View>('tables');
	const views: [View, string][] = [['tables', 'Tables'], ['people', 'People'], ['room', 'Room'], ['wishes', 'Wishes']];

	onMount(() => {
		seating.load();
		// A phone may close the page at any time after this.
		const visible = () => (document.hidden ? seating.save() : seating.refresh());
		const leave = (e: BeforeUnloadEvent) => seating.unsaved && e.preventDefault();
		const online = () => seating.save();
		document.addEventListener('visibilitychange', visible);
		window.addEventListener('beforeunload', leave);
		window.addEventListener('online', online);
		return () => {
			document.removeEventListener('visibilitychange', visible);
			window.removeEventListener('beforeunload', leave);
			window.removeEventListener('online', online);
		};
	});
	beforeNavigate(() => void seating.save());

	// ----- Choosing somebody and a place for them -----

	let selected = $state<string | null>(null);
	let onlyOne = $state(false);
	const chosen = $derived(selected ? seating.guest.get(selected) : undefined);
	const place = $derived(selected ? seating.plan.places[selected] : undefined);
	/** The one who is selected and those of the party in the same place. */
	const group = $derived(selected ? sameplace(selected) : []);
	const movers = $derived(onlyOne ? group.filter((g) => g.id === selected) : group);

	function sameplace(id: string): Guest[] {
		return seating.party(id).filter((g) => seating.plan.places[g.id]?.table === seating.plan.places[id]?.table);
	}

	function select(id: string) {
		selected = selected === id ? null : id;
		onlyOne = false;
	}

	function put(people: Guest[], tableId: string) {
		const ids = people.map((g) => g.id);
		const names = listNames(people.map((g) => g.name));
		const table = seating.table.get(tableId);
		if (ids.every((id) => (seating.plan.places[id]?.table ?? '') === tableId)) {
			selected = null;
			return;
		}
		if (table) seating.change(`${names} to ${table.name}`, (plan) => seat(plan, ids, tableId));
		else seating.change(`${names} off the table`, (plan) => unseat(plan, ids));
		selected = null;
		const over = table ? -seating.free(table) : 0;
		say(table ? `${names} ${people.length === 1 ? 'sits' : 'sit'} at ${table.name} now.${over > 0 ? ` That is ${over} more than it has places.` : ''}` : `${names} ${people.length === 1 ? 'has' : 'have'} no place now.`);
	}

	/** A dragged person takes the others along who sit in the same place. */
	const drop = (guest: Guest, table: string) => put(selected === guest.id ? movers : sameplace(guest.id), table);
	const dragLabel = (guest: Guest) => {
		const others = (selected === guest.id ? movers : sameplace(guest.id)).length - 1;
		return others > 0 ? `${guest.name} + ${others}` : guest.name;
	};

	// ----- Telling what happened -----

	let message = $state('');
	let messageTimer: ReturnType<typeof setTimeout> | undefined;
	function say(text: string) {
		message = text;
		clearTimeout(messageTimer);
		messageTimer = setTimeout(() => (message = ''), 8000);
	}
	function undo() {
		const label = seating.past.at(-1)?.label;
		seating.undo();
		suggested = null;
		say(`Taken back: ${label}.`);
	}
	function redo() {
		const label = seating.future.at(-1)?.label;
		seating.redo();
		suggested = null;
		say(`Done again: ${label}.`);
	}
	function keys(e: KeyboardEvent) {
		if (dialogOpen) return;
		if (e.key === 'Escape') selected = null;
		const typing = (e.target as HTMLElement).closest('input, textarea, select');
		if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z' && !typing) {
			e.preventDefault();
			if (e.shiftKey) redo();
			else undo();
		}
	}

	// ----- The planner -----

	let planning = $state<'all' | 'repair' | null>(null);
	/** A suggestion and the plan it was made for. It is void once that changed. */
	let suggested = $state.raw<{ plan: Plan; result: Suggestion } | null>(null);
	const suggestion = $derived(suggested?.plan === seating.plan ? suggested.result : null);
	const fixedCount = $derived(Object.values(seating.plan.places).filter((p) => p.fixed).length);
	const seatedCount = $derived(seating.coming.length - seating.unseated.length);

	async function ask(repair: boolean): Promise<Suggestion | null> {
		planning = repair ? 'repair' : 'all';
		selected = null;
		suggested = null;
		const plan = seating.plan;
		try {
			const result = await seating.suggest(repair);
			if (seating.plan !== plan) {
				say('You changed the plan in the meantime. Please ask again.');
				return null;
			}
			return result;
		} catch (err) {
			toast.error((err as ApiError).message || 'The planner did not answer. Please try again.');
			return null;
		} finally {
			planning = null;
		}
	}

	async function planAll() {
		const result = await ask(false);
		if (!result) return;
		seating.change('Planned all places', (plan) => ({ ...plan, places: result.places }));
		view = view === 'wishes' || view === 'people' ? 'tables' : view;
		const n = result.issues.length;
		say(n === 0 ? 'Done. Everybody has a place.' : `Done. ${n === 1 ? 'One thing is' : `${n} things are`} left to look at.`);
	}

	async function suggestFew() {
		const result = await ask(true);
		if (!result) return;
		if (result.moves.length === 0) say('There is no better place for anybody with these tables and wishes.');
		else suggested = { plan: seating.plan, result };
	}

	function takeSuggestion() {
		if (!suggestion) return;
		const { places, moves } = suggestion;
		seating.change('Took the suggestion', (plan) => ({ ...plan, places }));
		suggested = null;
		say(moves.length === 1 ? 'One person has a new place.' : `${moves.length} people have a new place.`);
	}

	/** The suggested moves, one line for people of a party who go the same way. */
	const moveLines = $derived.by(() => {
		const lines = new Map<string, { names: string[]; from: string; to: string }>();
		for (const m of suggestion?.moves ?? []) {
			const guest = seating.guest.get(m.person);
			if (!guest) continue;
			const key = `${guest.party} ${m.from} ${m.to}`;
			const line = lines.get(key) ?? { names: [], from: seating.table.get(m.from ?? '')?.name ?? '', to: seating.table.get(m.to ?? '')?.name ?? '' };
			line.names.push(guest.name);
			lines.set(key, line);
		}
		return [...lines.values()].sort((a, b) => Number(!!a.from) - Number(!!b.from));
	});

	// ----- What is left to look at -----

	let allIssues = $state(false);
	const issues = $derived(allIssues ? seating.issues : seating.issues.slice(0, 3));
	const flagged = $derived(new Set(seating.issues.filter((i) => !['unseated', 'crowded', 'children'].includes(i.kind)).flatMap((i) => i.people)));

	async function show(issue: Issue) {
		const id = issue.people.find((p) => seating.plan.places[p]) ?? issue.people[0];
		const table = issue.table ?? seating.plan.places[id]?.table;
		view = table ? 'tables' : 'people';
		await tick();
		document.getElementById(table ? `table-${table}` : 'no-place')?.scrollIntoView({ behavior: 'smooth', block: 'center' });
		if (issue.kind !== 'crowded') {
			selected = id;
			onlyOne = false;
		}
	}

	// ----- Dialogs -----

	type Dialog =
		| { kind: 'table'; table: SeatingTable; add: boolean }
		| { kind: 'rule'; rule: Rule['kind']; people: string[] }
		| { kind: 'person'; id: string };
	let dialog = $state<Dialog | null>(null);
	let dialogOpen = $state(false);

	function open(next: Dialog) {
		dialog = next;
		dialogOpen = true;
	}

	function newTable() {
		const last = seating.plan.tables.filter((t) => !t.children).at(-1);
		const [table] = addTables({ ...seating.plan }, 1, { shape: last?.shape ?? 'round', seats: last?.seats ?? 8 }).tables.slice(-1);
		open({ kind: 'table', table, add: true });
	}

	function saveTable(table: SeatingTable, add: boolean) {
		const named = { ...table, name: table.name.trim() || 'Table' };
		if (add) seating.change(`Added ${named.name}`, (plan) => ({ ...plan, tables: [...plan.tables, named] }));
		else seating.change(`Changed ${named.name}`, (plan) => updateTable(plan, named));
		dialogOpen = false;
	}

	function dropTable(table: SeatingTable) {
		const people = seating.at.get(table.id)?.length ?? 0;
		seating.change(`Removed ${table.name}`, (plan) => removeTable(plan, table.id));
		dialogOpen = false;
		say(`${table.name} is gone.${people ? ` ${people === 1 ? 'One person has' : `${people} people have`} no place now.` : ''}`);
	}

	const kinds = { together: 'Sit together', apart: 'Keep apart' } as const;
	const ruleNames = (rule: Rule) => listNames(rule.people.map((id) => seating.guest.get(id)?.name ?? 'Somebody'), 5);

	function saveRule(kind: Rule['kind'], people: string[]) {
		seating.change(`${kinds[kind]}: ${listNames(people.map((id) => seating.guest.get(id)?.name ?? ''))}`, (plan) => addRule(plan, kind, people));
		dialogOpen = false;
		say('Noted.');
	}

	function toggleNeed(guest: Guest, need: keyof Need, on: boolean, label: string) {
		seating.change(`${guest.name}: ${label}`, (plan) => setNeed(plan, [guest.id], { [need]: on }));
	}
	const needs: [keyof Need, string][] = [['front', 'near the front'], ['accessible', 'a place that is easy to reach'], ['withFamily', 'with the family']];
	const needLines = $derived(
		needs.map(([need, label]) => ({ need, label, people: seating.guests.filter((g) => seating.plan.needs[g.id]?.[need]) })).filter((l) => l.people.length > 0)
	);
	const hasChildrensTable = $derived(seating.plan.tables.some((t) => t.children));

	// ----- Lists -----

	let search = $state('');
	const plain = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
	const found = $derived(
		seating.coming.filter((g) => plain(`${g.name} ${g.partyName}`).includes(plain(search.trim()))).toSorted((a, b) => a.name.localeCompare(b.name))
	);
	let listed = $state(100);

	const savingText = $derived({ saved: 'Saved', saving: 'Saving…', failed: 'Not saved' }[seating.saving]);
	const iconButton = 'inline-flex h-11 w-11 items-center justify-center rounded-md text-neutral-700 hover:bg-neutral-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-30 disabled:hover:bg-transparent';
</script>

<svelte:head>
	<title>Seating plan -- OpenRSVP</title>
</svelte:head>
<svelte:window onkeydown={keys} />

{#snippet chip(guest: Guest)}
	<PersonChip
		{guest}
		selected={selected === guest.id}
		along={selected !== guest.id && movers.some((g) => g.id === guest.id)}
		fixed={seating.plan.places[guest.id]?.fixed}
		flagged={flagged.has(guest.id)}
		dragLabel={dragLabel(guest)}
		onselect={() => select(guest.id)}
		ondragstart={() => { if (selected !== guest.id) selected = null; }}
		ondrop={(table) => drop(guest, table)}
	/>
{/snippet}

{#snippet people()}
	<div id="no-place" data-drop="" class="no-place rounded-lg border border-dashed border-neutral-300 p-3">
		<h2 class="text-sm font-semibold text-neutral-900">No place yet{seating.unseated.length ? ` (${seating.unseated.length})` : ''}</h2>
		{#if seating.unseated.length}
			<div class="mt-2 space-y-2">
				{#each byParty(seating.unseated) as party (party[0].party)}
					<div class="flex flex-wrap gap-1.5">
						{#each party as guest (guest.id)}{@render chip(guest)}{/each}
					</div>
				{/each}
			</div>
		{:else}
			<p class="mt-1 text-sm text-neutral-500">Everybody has one. Drop people here to take them off a table.</p>
		{/if}
	</div>

	<div class="mt-4">
		<label for="find" class="sr-only">Find somebody</label>
		<input id="find" type="search" bind:value={search} placeholder="Find somebody" autocomplete="off" class="w-full rounded-md border border-neutral-300 bg-surface px-3 py-2.5 text-base text-neutral-900 placeholder:text-neutral-500 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary" />
		<ul class="mt-2 divide-y divide-neutral-200">
			{#each found.slice(0, listed) as guest (guest.id)}
				<li>
					<button type="button" aria-pressed={selected === guest.id} onclick={() => select(guest.id)} class="flex min-h-11 w-full items-center justify-between gap-3 px-2 py-1.5 text-left text-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-primary {selected === guest.id ? 'bg-primary-lighter' : 'hover:bg-neutral-100'}">
						<span class="min-w-0 break-words text-neutral-900">{guest.name}{#if guest.child}<span class="text-neutral-500">, child</span>{/if}</span>
						<span class="flex-shrink-0 text-neutral-500">{seating.table.get(seating.plan.places[guest.id]?.table)?.name ?? 'no place'}</span>
					</button>
				</li>
			{:else}
				<li class="py-4 text-center text-sm text-neutral-500">Nobody found.</li>
			{/each}
		</ul>
		{#if found.length > listed}
			<Button variant="ghost" class="w-full" onclick={() => (listed += 500)}>Show {found.length - listed} more</Button>
		{/if}
	</div>
	<div class="mt-6"><IncludeReplies {seating} /></div>
{/snippet}

<AppShell>
	{#if seating.loading}
		<div class="flex justify-center py-16"><Spinner size="lg" class="text-primary" /></div>
	{:else if seating.error}
		<div class="mx-auto max-w-md py-16 text-center">
			<p class="mb-4 text-neutral-700">{seating.error}</p>
			<Button onclick={() => seating.load()}>Try again</Button>
		</div>
	{:else}
		<div class="mb-4 flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
			<div>
				<a href="/events/{eventId}" class="text-sm text-primary hover:text-primary-hover">&larr; Back to the event</a>
				<h1 class="font-display text-2xl font-bold text-neutral-900">Seating plan</h1>
			</div>
			{#if seating.plan.tables.length > 0 || seating.past.length > 0}
				<div class="flex items-center gap-1">
					<span class="mr-1 text-xs {seating.saving === 'failed' ? 'font-medium text-error' : 'text-neutral-500'}" role="status">{savingText}</span>
					<button type="button" class={iconButton} aria-label="Undo" title={seating.past.at(-1) ? `Undo: ${seating.past.at(-1)?.label}` : 'Undo'} disabled={!seating.past.length} onclick={undo}>
						<svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M9 15L4 10l5-5M4 10h10a6 6 0 010 12h-2" /></svg>
					</button>
					<button type="button" class={iconButton} aria-label="Redo" title={seating.future.at(-1) ? `Redo: ${seating.future.at(-1)?.label}` : 'Redo'} disabled={!seating.future.length} onclick={redo}>
						<svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M15 15l5-5-5-5M20 10H10a6 6 0 000 12h2" /></svg>
					</button>
					<Button variant="outline" size="sm" class="h-11 lg:h-auto" href="/events/{eventId}/seating/print">Print</Button>
				</div>
			{/if}
		</div>

		{#if seating.saving === 'failed'}
			<div class="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-error/30 bg-error-light px-4 py-3 text-sm text-neutral-900" role="alert">
				{#if seating.refused}
					The server does not accept this plan: {seating.refused}. Undo your last change or make another one.
				{:else}
					Your last changes are only on this device. Keep this page open.
					<Button size="sm" variant="outline" onclick={() => seating.save()}>Save again</Button>
				{/if}
			</div>
		{/if}
		{#if seating.notice}
			<div class="mb-4 rounded-lg border border-info/30 bg-info-light px-4 py-3 text-sm text-neutral-900" role="status">{seating.notice}</div>
		{/if}

		{#if seating.plan.tables.length === 0}
			<SeatingSetup {seating} onready={(planNow) => { if (planNow) planAll(); }} />
		{:else}
			<!-- How it stands -->
			<section aria-label="How it stands" class="mb-4 rounded-lg border border-neutral-200 bg-surface p-4">
				<div class="flex flex-wrap items-center justify-between gap-3">
					<p class="text-sm font-medium text-neutral-900">
						{#if seating.coming.length === 0}
							Nobody is coming yet.
						{:else if seating.unseated.length === 0 && seating.issues.length === 0}
							<span class="text-success" aria-hidden="true">&#10003;</span> Everybody has a place{seating.plan.rules.length + needLines.length > 0 ? ', and every wish is met' : ''}.
						{:else}
							{seatedCount} of {seating.coming.length} people have a place.
						{/if}
					</p>
					<div class="flex flex-wrap gap-2">
						{#if seatedCount > 0 && seating.issues.length > 0 && !suggestion}
							<Button size="sm" class="min-h-11 lg:min-h-0" loading={planning === 'repair'} disabled={planning !== null} onclick={suggestFew}>Suggest changes</Button>
						{/if}
						<Button size="sm" class="min-h-11 lg:min-h-0" variant={seatedCount === 0 ? 'primary' : 'outline'} loading={planning === 'all'} disabled={planning !== null || seating.coming.length === 0} onclick={planAll}>
							{planning === 'all' ? 'Planning…' : seatedCount === 0 ? 'Seat everybody' : 'Plan again'}
						</Button>
					</div>
				</div>
				{#if fixedCount > 0}
					<p class="mt-1 text-xs text-neutral-500">
						{fixedCount === 1 ? 'The place you chose yourself stays' : `The ${fixedCount} places you chose yourself stay`} when you plan again.
						<button type="button" class="px-1 py-1.5 font-medium text-primary underline underline-offset-2" onclick={() => { seating.change('All may move', (plan) => fix(plan, Object.keys(plan.places), false)); say('Now the planner may move everybody.'); }}>Let {fixedCount === 1 ? 'it' : 'them'} change</button>
					</p>
				{/if}

				{#if suggestion}
					<div class="mt-3 rounded-md border border-primary/30 bg-primary-lighter p-3" role="region" aria-label="Suggestion">
						<p class="text-sm font-medium text-neutral-900">This would do it with the fewest moves:</p>
						<ul class="mt-2 max-h-60 space-y-1.5 overflow-y-auto text-sm text-neutral-800">
							{#each moveLines as line}
								<li><span class="font-medium">{listNames(line.names, 4)}</span>{line.from ? `: from ${line.from} to ${line.to || 'no place'}` : ` to ${line.to}`}</li>
							{/each}
						</ul>
						{#if suggestion.issues.length > 0}
							<p class="mt-2 text-xs text-neutral-600">{suggestion.issues.length === 1 ? 'One thing stays' : `${suggestion.issues.length} things stay`} as {suggestion.issues.length === 1 ? 'it is' : 'they are'}.</p>
						{/if}
						<div class="mt-3 flex gap-2">
							<Button size="sm" class="min-h-11 lg:min-h-0" onclick={takeSuggestion}>Do it</Button>
							<Button size="sm" class="min-h-11 lg:min-h-0" variant="ghost" onclick={() => (suggested = null)}>No, thanks</Button>
						</div>
					</div>
				{/if}

				{#if seating.issues.length > 0}
					<ul class="mt-3 divide-y divide-neutral-100 border-t border-neutral-100">
						{#each issues as issue}
							<li class="flex items-start justify-between gap-3 py-2 text-sm">
								<p class="min-w-0 text-neutral-800 break-words">{issue.text}{#if issue.reason}<span class="text-neutral-500">&nbsp;{issue.reason}</span>{/if}</p>
								<button type="button" onclick={() => show(issue)} class="-my-1 flex-shrink-0 px-2 py-2 text-sm font-medium text-primary hover:text-primary-hover focus:outline-none focus-visible:ring-2 focus-visible:ring-primary" aria-label="Show: {issue.text}">Show</button>
							</li>
						{/each}
					</ul>
					{#if seating.issues.length > 3}
						<button type="button" class="mt-1 py-1 text-sm font-medium text-primary" onclick={() => (allIssues = !allIssues)}>{allIssues ? 'Show fewer' : `Show all ${seating.issues.length}`}</button>
					{/if}
				{/if}
			</section>

			<div class="mb-4 grid grid-cols-4 rounded-lg border border-neutral-200 bg-surface p-1 lg:inline-flex" role="group" aria-label="View">
				{#each views as [value, label]}
					<button type="button" aria-pressed={view === value} onclick={() => (view = value)} class="min-h-11 rounded-md px-2 text-sm font-medium focus:outline-none focus-visible:ring-2 focus-visible:ring-primary lg:min-h-9 lg:px-5 {value === 'people' ? 'lg:hidden' : ''} {view === value ? 'bg-primary-lighter text-primary' : 'text-neutral-600'}">
						{label}{#if value === 'people' && seating.unseated.length}<span class="ml-1 rounded-full bg-warning-light px-1.5 text-xs text-warning">{seating.unseated.length}</span>{/if}
					</button>
				{/each}
			</div>

			<div class="lg:grid lg:grid-cols-[19rem_minmax(0,1fr)] lg:gap-6 {selected ? 'pb-56 lg:pb-32' : 'pb-24'}">
				<aside class="{view === 'people' ? '' : 'hidden'} lg:block" aria-label="People">{@render people()}</aside>

				<div class="{view === 'people' ? 'hidden' : ''} min-w-0 lg:block">
					{#if view === 'room'}
						<Room
							tables={seating.plan.tables}
							count={(t) => seating.at.get(t.id)?.length ?? 0}
							placing={selected !== null}
							onpick={(table) => (selected ? put(movers, table.id) : open({ kind: 'table', table, add: false }))}
							onmove={(table, x, y) => seating.change(`Moved ${table.name}`, (plan) => updateTable(plan, { ...table, x, y }))}
						/>
						<div class="mt-3 flex flex-wrap items-center justify-between gap-2">
							<p class="text-sm text-neutral-500">Drag the tables to where they stand. With the keyboard, use the arrow keys.</p>
							<div class="flex gap-2">
								<Button size="sm" variant="outline" class="min-h-11 lg:min-h-0" onclick={() => seating.change('Put the tables in rows', tidyRoom)}>In rows</Button>
								<Button size="sm" variant="outline" class="min-h-11 lg:min-h-0" onclick={newTable}>Add a table</Button>
							</div>
						</div>
					{:else if view === 'wishes'}
						<div class="space-y-6">
							{#each ['together', 'apart'] as const as kind}
								{@const rules = seating.plan.rules.filter((r) => r.kind === kind)}
								<section class="rounded-lg border border-neutral-200 bg-surface p-4">
									<div class="flex items-center justify-between gap-3">
										<h2 class="font-display text-lg font-semibold text-neutral-900">{kinds[kind]}</h2>
										<Button size="sm" variant="outline" class="min-h-11 lg:min-h-0" onclick={() => open({ kind: 'rule', rule: kind, people: [] })}>Add</Button>
									</div>
									{#if rules.length === 0}
										<p class="mt-1 text-sm text-neutral-500">
											{kind === 'together' ? 'Friends, colleagues, the band. A party that came with one reply sits together anyway.' : 'For people who should not share a table.'}
										</p>
									{:else}
										<ul class="mt-2 divide-y divide-neutral-100">
											{#each rules as rule (rule.id)}
												<li class="flex items-center justify-between gap-3 py-1.5 text-sm text-neutral-900">
													<span class="min-w-0 break-words">{ruleNames(rule)}</span>
													<button type="button" class={iconButton} aria-label="Remove: {ruleNames(rule)}" onclick={() => { seating.change(`Removed a wish of ${ruleNames(rule)}`, (plan) => removeRule(plan, rule.id)); say('The wish is gone.'); }}>
														<svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" d="M6 18L18 6M6 6l12 12" /></svg>
													</button>
												</li>
											{/each}
										</ul>
									{/if}
								</section>
							{/each}
							<section class="rounded-lg border border-neutral-200 bg-surface p-4">
								<h2 class="font-display text-lg font-semibold text-neutral-900">What one person needs</h2>
								<p class="mt-1 text-sm text-neutral-500">Tap a person and choose “Wishes” for a place near the front or one that is easy to reach.</p>
								{#each needLines as line}
									<p class="mt-3 text-sm font-medium text-neutral-700">{line.label[0].toUpperCase() + line.label.slice(1)}</p>
									<div class="mt-1.5 flex flex-wrap gap-1.5">
										{#each line.people as guest (guest.id)}
											<button type="button" onclick={() => open({ kind: 'person', id: guest.id })} class="min-h-9 rounded-full border border-neutral-200 px-3 py-1 text-sm text-neutral-800 hover:border-neutral-400 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary">{guest.name}</button>
										{/each}
									</div>
								{/each}
							</section>
						</div>
					{:else}
						<ul class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
							{#each seating.plan.tables as table (table.id)}
								{@const seated = seating.at.get(table.id) ?? []}
								{@const free = table.seats - seated.length}
								<li id="table-{table.id}" data-drop={table.id} class="table-card flex flex-col rounded-lg border bg-surface p-3 {free < 0 ? 'border-warning' : 'border-neutral-200'}">
									<div class="flex items-center gap-2">
										<TableDrawing shape={table.shape} seats={table.seats} taken={seated.length} class="h-12 w-12 flex-shrink-0" />
										<div class="min-w-0 flex-1">
											<h2 class="truncate text-sm font-semibold text-neutral-900">{table.name}</h2>
											<p class="text-xs {free < 0 ? 'font-medium text-warning' : 'text-neutral-500'}">{seated.length} of {table.seats}{free < 0 ? `, ${-free} too many` : ''}</p>
											<TableMarks {table} />
										</div>
										<button type="button" class={iconButton} aria-label="Change {table.name}" onclick={() => open({ kind: 'table', table: { ...table }, add: false })}>
											<svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M15.2 5.2l3.6 3.6M4 20h4L19 9a2.5 2.5 0 00-4-4L4 16v4z" /></svg>
										</button>
									</div>
									<div class="mt-2 flex-1 space-y-2">
										{#each byParty(seated) as party (party[0].party)}
											<div class="flex flex-wrap gap-1.5">
												{#each party as guest (guest.id)}{@render chip(guest)}{/each}
											</div>
										{:else}
											<p class="py-2 text-sm text-neutral-500">Nobody yet.</p>
										{/each}
									</div>
									{#if selected}
										{#if place?.table === table.id}
											<p class="mt-3 py-2.5 text-center text-sm text-neutral-500">{movers.length > 1 ? 'They sit here' : `${chosen?.name} sits here`}</p>
										{:else}
											<Button variant={free >= movers.length ? 'secondary' : 'outline'} class="mt-3 min-h-11 w-full" onclick={() => put(movers, table.id)}>
												<span aria-hidden="true">Seat here <span class="font-normal opacity-80">({free > 0 ? `${free} free` : 'full'})</span></span>
												<span class="sr-only">Seat here, at {table.name}, {free > 0 ? `${free} free` : 'full'}</span>
											</Button>
										{/if}
									{/if}
								</li>
							{/each}
							<li>
								<button type="button" onclick={newTable} class="flex h-full min-h-20 w-full items-center justify-center rounded-lg border border-dashed border-neutral-300 text-sm font-medium text-primary hover:border-primary hover:bg-primary-lighter focus:outline-none focus-visible:ring-2 focus-visible:ring-primary">+ Add a table</button>
							</li>
						</ul>
					{/if}
				</div>
			</div>
		{/if}
	{/if}

	<!-- What to do with the one who is selected, or what just happened -->
	{#if chosen && !dialogOpen}
		<div class="fixed inset-x-0 bottom-0 z-50 border-t border-neutral-200 bg-surface-raised p-3 shadow-xl sm:inset-x-auto sm:left-1/2 sm:bottom-4 sm:w-[34rem] sm:-translate-x-1/2 sm:rounded-xl sm:border" role="region" aria-label="{chosen.name} is selected">
			<div class="flex items-start justify-between gap-2">
				<p class="min-w-0 py-2 text-sm text-neutral-900 break-words">
					<span class="font-semibold">{listNames([chosen, ...movers.filter((g) => g.id !== selected)].map((g) => g.name), 4)}</span>
					<span class="text-neutral-500">&middot; {seating.table.get(place?.table ?? '')?.name ?? 'no place yet'}</span>
					{#if movers.length === 1 && chosen.dietaryNotes}<span class="block text-xs text-neutral-600">{chosen.dietaryNotes}</span>{/if}
				</p>
				<button type="button" class={iconButton} aria-label="Close" onclick={() => (selected = null)}>
					<svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" d="M6 18L18 6M6 6l12 12" /></svg>
				</button>
			</div>
			{#if group.length > 1}
				<div class="mb-2 grid grid-cols-2 rounded-md border border-neutral-300 p-0.5" role="radiogroup" aria-label="Who moves">
					{#each [false, true] as one}
						<label class="flex min-h-10 cursor-pointer items-center justify-center truncate rounded px-2 text-sm font-medium focus-within:ring-2 focus-within:ring-primary/40 {onlyOne === one ? 'bg-primary-lighter text-primary' : 'text-neutral-600'}">
							<input type="radio" name="movers" value={one} bind:group={onlyOne} class="sr-only" />
							<span class="truncate">{one ? `Only ${chosen.name}` : group.length === 2 ? 'Both together' : `All ${group.length} together`}</span>
						</label>
					{/each}
				</div>
			{/if}
			<div class="flex flex-wrap gap-2">
				<select aria-label="Move to a table" class="min-h-11 min-w-0 flex-1 rounded-md border border-neutral-300 bg-surface px-3 text-base text-neutral-900 focus:outline-none focus:ring-2 focus:ring-primary/40 sm:text-sm" onchange={(e) => { const to = e.currentTarget.value; e.currentTarget.value = ''; if (to) put(movers, to === '-' ? '' : to); }}>
					<option value="">Move to&hellip;</option>
					{#each seating.plan.tables as table (table.id)}
						{@const free = seating.free(table)}
						{#if table.id !== place?.table}<option value={table.id}>{table.name} ({free > 0 ? `${free} free` : 'full'})</option>{/if}
					{/each}
					{#if place}<option value="-">Take off the table</option>{/if}
				</select>
				{#if place}
					<Button variant="outline" class="min-h-11" onclick={() => { const fixed = !place?.fixed; seating.change(fixed ? `${chosen?.name} stays` : `${chosen?.name} may move`, (plan) => fix(plan, movers.map((g) => g.id), fixed)); }}>
						{place.fixed ? 'May move' : 'Stays here'}
					</Button>
				{/if}
				<Button variant="outline" class="min-h-11" onclick={() => open({ kind: 'person', id: chosen.id })}>Wishes</Button>
			</div>
			{#if place?.fixed}<p class="mt-2 text-xs text-neutral-500">You chose this place, so the planner leaves it.</p>{/if}
		</div>
	{/if}
	<div class="pointer-events-none fixed inset-x-0 bottom-4 z-50 flex justify-center px-4" aria-live="polite">
		{#if message && !chosen}
			<div class="pointer-events-auto flex max-w-full items-center gap-3 rounded-lg bg-neutral-900 px-4 py-2 text-sm text-neutral-50 shadow-lg">
				<span class="min-w-0 break-words">{message}</span>
				{#if seating.past.length && !message.startsWith('Taken back')}
					<button type="button" onclick={undo} class="flex-shrink-0 px-2 py-2 font-semibold underline underline-offset-2">Undo</button>
				{/if}
			</div>
		{/if}
	</div>
</AppShell>

{#if dialog?.kind === 'table'}
	{@const { table, add } = dialog}
	<Modal bind:open={dialogOpen} title={add ? 'Add a table' : table.name}>
		<TableForm bind:table={dialog.table} />
		{#if table.shape === 'long'}
			<label class="mt-3 flex cursor-pointer items-center gap-3">
				<input type="checkbox" bind:checked={dialog.table.turned} class="h-5 w-5 rounded border-neutral-300 text-primary focus:ring-primary/40" />
				<span class="text-sm text-neutral-900">Stands upright in the room drawing</span>
			</label>
		{/if}
		{#snippet actions()}
			{#if !add}<Button variant="ghost" class="mr-auto text-error" onclick={() => dropTable(table)}>Remove</Button>{/if}
			<Button variant="outline" onclick={() => (dialogOpen = false)}>Cancel</Button>
			<Button onclick={() => dialog?.kind === 'table' && saveTable($state.snapshot(dialog.table), add)}>{add ? 'Add' : 'Save'}</Button>
		{/snippet}
	</Modal>
{:else if dialog?.kind === 'rule'}
	<Modal bind:open={dialogOpen} title={kinds[dialog.rule]}>
		<p class="mb-3 text-sm text-neutral-600">
			{dialog.people.length ? listNames(dialog.people.map((id) => seating.guest.get(id)?.name ?? ''), 6) : 'Choose two people or more. Their parties come along.'}
		</p>
		<PeoplePicker id="rule-people" guests={seating.guests.filter((g) => g.status !== 'declined')} bind:picked={dialog.people} />
		{#snippet actions()}
			<Button variant="outline" onclick={() => (dialogOpen = false)}>Cancel</Button>
			<Button disabled={dialog?.kind !== 'rule' || dialog.people.length < 2} onclick={() => dialog?.kind === 'rule' && saveRule(dialog.rule, $state.snapshot(dialog.people))}>Save</Button>
		{/snippet}
	</Modal>
{:else if dialog?.kind === 'person'}
	{@const guest = seating.guest.get(dialog.id)}
	{#if guest}
		<Modal bind:open={dialogOpen} title={guest.name}>
			<div class="space-y-4">
				{#if guest.dietaryNotes || guest.answers}
					<div class="text-sm text-neutral-700">
						{#if guest.dietaryNotes}<p>Diet: {guest.dietaryNotes}</p>{/if}
						{#each seating.questions as q}
							{#if guest.answers?.[q.id]}<p>{questionLabel(q)}: {guest.answers[q.id]}</p>{/if}
						{/each}
					</div>
				{/if}
				{#each needs as [need, label]}
					{#if need !== 'withFamily' || (guest.child && (hasChildrensTable || seating.plan.needs[guest.id]?.withFamily))}
						<label class="flex cursor-pointer items-center gap-3">
							<input type="checkbox" checked={seating.plan.needs[guest.id]?.[need] ?? false} onchange={(e) => toggleNeed(guest, need, e.currentTarget.checked, label)} class="h-5 w-5 rounded border-neutral-300 text-primary focus:ring-primary/40" />
							<span class="text-sm text-neutral-900">{{ front: 'Likes to sit near the front', accessible: 'Needs a place that is easy to reach', withFamily: "Sits with the family, not at the children's table" }[need]}</span>
						</label>
					{/if}
				{/each}
				{#each seating.plan.rules.filter((r) => r.people.includes(guest.id)) as rule (rule.id)}
					<div class="flex items-center justify-between gap-3 text-sm text-neutral-900">
						<span class="min-w-0 break-words">{kinds[rule.kind]}: {ruleNames(rule)}</span>
						<button type="button" class={iconButton} aria-label="Remove this wish" onclick={() => seating.change(`Removed a wish of ${guest.name}`, (plan) => removeRule(plan, rule.id))}>
							<svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" d="M6 18L18 6M6 6l12 12" /></svg>
						</button>
					</div>
				{/each}
				<div class="flex flex-wrap gap-2">
					{#each ['together', 'apart'] as const as kind}
						<Button variant="outline" class="min-h-11 flex-1" onclick={() => (dialog = { kind: 'rule', rule: kind, people: [guest.id] })}>{kind === 'together' ? 'Sit together with…' : 'Keep apart from…'}</Button>
					{/each}
				</div>
			</div>
			{#snippet actions()}<Button onclick={() => (dialogOpen = false)}>Done</Button>{/snippet}
		</Modal>
	{/if}
{/if}

<style>
	.table-card:global([data-over]),
	.no-place:global([data-over]) {
		border-color: var(--color-primary);
		background: var(--color-primary-lighter);
	}
</style>
