<script lang="ts" module>
	import type { Texts } from '#lib/designs/match.js';

	/** What a host picks from the gallery. */
	export interface Choice {
		templateId: string;
		colorway?: string;
		/** Chosen for a memorial or another hard occasion. */
		quiet?: boolean;
	}
</script>

<script lang="ts">
	import { catalog } from '#lib/designs/catalog.js';
	import { colorway } from '#lib/designs/index.js';
	import { createMatcher } from '#lib/designs/match.js';
	import DesignThumb from './DesignThumb.svelte';

	interface Props {
		selected: string;
		/** The words to show on the small cards. */
		heading: string;
		title: string;
		date: string;
		place: string;
		/** The designs without an illustration. */
		classics: { id: string; name: string; description: string; emoji: string }[];
		/** Colours the host chose before, by design. */
		chosen: Record<string, string>;
		/** True while the host looks for a memorial or another hard occasion. */
		quiet?: boolean;
		/** Words proposed for the sentence, for the page to use. */
		proposal?: Texts;
		onpick: (choice: Choice) => void;
	}

	let { selected, heading, title, date, place, classics, chosen, quiet = $bindable(false), proposal = $bindable({}), onpick }: Props = $props();

	const { match } = createMatcher(catalog);

	const occasionNames: Record<string, string> = {
		'kids-birthday': 'Kids’ birthday',
		birthday: 'Birthday',
		wedding: 'Wedding',
		'baby-shower': 'Baby shower',
		engagement: 'Engagement',
		anniversary: 'Anniversary',
		quinceanera: 'Quinceañera',
		graduation: 'Graduation',
		holiday: 'Holiday',
		dinner: 'Dinner',
		bbq: 'Barbecue',
		pool: 'Pool',
		housewarming: 'Housewarming',
		reunion: 'Reunion',
		games: 'Game night',
		sports: 'Sports',
		school: 'School',
		fundraiser: 'Fundraiser',
		'book-club': 'Book club',
		retirement: 'Retirement'
	};
	const CLASSIC = 'classic';
	const MEMORIAL = 'memorial';
	const chips = [
		['', 'All'],
		...Object.entries(occasionNames).filter(([id]) => catalog.some((d) => d.occasions.includes(id))),
		[MEMORIAL, 'Memorial'],
		[CLASSIC, 'Classic']
	];

	let sentence = $state('');
	let occasion = $state('');
	const PAGE = 12;
	let limit = $state(PAGE);
	let showAll = $state(false);

	// Typing stays smooth when the answer comes a moment later.
	let asked = $state('');
	$effect(() => {
		const next = sentence.trim();
		const timer = setTimeout(() => (asked = next), 200);
		return () => clearTimeout(timer);
	});

	const answer = $derived(asked ? match(asked) : null);
	const hushed = $derived(!!answer?.quiet || occasion === MEMORIAL);
	$effect(() => {
		quiet = hushed;
		proposal = (!hushed && answer?.wish.texts) || {};
	});
	$effect(() => {
		void [asked, occasion];
		limit = PAGE;
		showAll = false;
	});

	const results = $derived.by(() => {
		const all = answer?.ranked ?? catalog.map((design) => ({ design, colorway: design.colorways[0].name }));
		if (hushed && !showAll) {
			// Only the quiet ones, in their quiet colours unless the host named some.
			return all
				.filter(({ design }) => design.quiet)
				.map(({ design, colorway }) => ({ design, colorway: answer?.wish.colors.length ? colorway : design.quiet! }))
				.sort((a, b) => Number(b.design.words.includes('celebration of life')) - Number(a.design.words.includes('celebration of life')));
		}
		if (!occasion || occasion === MEMORIAL) return all;
		const chosen = all.filter(({ design }) => design.occasions.includes(occasion));
		// A design lists what it was made for first.
		return answer ? chosen : chosen.sort((a, b) => a.design.occasions.indexOf(occasion) - b.design.occasions.indexOf(occasion));
	});

	const quoted = (words: string[]) =>
		words.map((w) => `“${w}”`).join(words.length > 2 ? ', ' : ' or ');
	// Neither cheerful nor full of pity: the host has enough of both.
	const calm = 'These are our quietest designs. The words are yours to write.';
	const verdict = $derived.by(() => {
		if (hushed) return calm;
		if (!answer || occasion === CLASSIC) return '';
		if (!answer.wish.understood) return 'We found nothing in that to go by. Try the occasion, a theme or a color, such as “garden wedding, sage green”.';
		if (answer.fits && answer.missing.length) return `The best matches come first. No design shows ${quoted(answer.missing)} yet.`;
		if (answer.fits) return 'The best matches come first.';
		if (answer.missing.length) return `No design shows ${quoted(answer.missing)} yet. These come closest.`;
		return 'No design is made for exactly this. These come closest.';
	});
</script>

{#snippet plain(classic: Props['classics'][number])}
	<button
		type="button"
		aria-pressed={selected === classic.id}
		onclick={() => onpick({ templateId: classic.id, quiet: hushed })}
		class="rounded-lg border-2 p-3 text-center transition-colors {selected === classic.id
			? 'border-primary ring-2 ring-primary-light'
			: 'border-neutral-200 bg-surface hover:border-neutral-400'}"
	>
		<span class="mb-1 block text-2xl" aria-hidden="true">{classic.emoji}</span>
		<span class="block text-sm font-medium text-neutral-900">{classic.name}</span>
		<span class="mt-0.5 block text-xs text-neutral-600">{classic.description}</span>
	</button>
{/snippet}

<section aria-labelledby="gallery-title">
	<h2 id="gallery-title" class="text-lg font-semibold font-display text-neutral-900">Choose a design</h2>

	<label for="sentence" class="mt-3 block text-sm font-medium text-neutral-700">Describe your event, or search</label>
	<div class="relative mt-1">
		<input
			id="sentence"
			type="text"
			bind:value={sentence}
			maxlength="400"
			autocomplete="off"
			enterkeyhint="search"
			placeholder="Dinosaur tea party for Maya, turning 5, mint and gold"
			class="block w-full rounded-md border border-neutral-300 bg-surface py-3 pl-4 pr-12 text-base text-neutral-900 shadow-sm placeholder:text-neutral-500 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/40"
		/>
		{#if sentence}
			<button type="button" class="absolute inset-y-0 right-0 flex w-12 items-center justify-center text-neutral-500 hover:text-neutral-900" aria-label="Clear" onclick={() => (sentence = '')}>
				<svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" d="M6 18L18 6M6 6l12 12" /></svg>
			</button>
		{/if}
	</div>
	<p class="mt-2 text-sm text-neutral-600" class:sr-only={!verdict} aria-live="polite">{verdict}</p>

	<div class="chips -mx-4 mt-3 flex gap-2 overflow-x-auto px-4 py-1 sm:mx-0 sm:flex-wrap sm:px-0" role="group" aria-label="Occasion">
		{#each chips as [id, name] (id)}
			<button
				type="button"
				aria-pressed={occasion === id}
				onclick={() => (occasion = id)}
				class="shrink-0 rounded-full border px-3.5 py-1.5 text-sm font-medium transition-colors {occasion === id
					? 'border-neutral-900 bg-neutral-900 text-neutral-50'
					: 'border-neutral-300 bg-surface text-neutral-700 hover:border-neutral-500'}"
			>{name}</button>
		{/each}
	</div>

	<div class="mt-4 grid grid-cols-2 gap-x-4 gap-y-5 sm:grid-cols-3 xl:grid-cols-4">
		{#if occasion === CLASSIC}
			{#each classics as classic (classic.id)}
				{@render plain(classic)}
			{/each}
		{:else}
			{#each results.slice(0, limit) as { design, colorway: name } (design.id)}
				{@const color = chosen[design.id] ?? name}
				<button type="button" aria-pressed={selected === design.id} aria-label={design.name} class="thumb group text-left" onclick={() => onpick({ templateId: design.id, colorway: color, quiet: hushed })}>
					<span class="picture">
						<DesignThumb {design} colors={colorway(design, color)} {heading} {title} {date} {place} />
					</span>
					<span class="mt-2 block text-sm font-medium text-neutral-900">{design.name}</span>
				</button>
			{/each}
			{#if hushed && !showAll}
				{#each classics.filter(({ id }) => id === 'clean-minimal') as classic (classic.id)}
					{@render plain(classic)}
				{/each}
			{/if}
		{/if}
	</div>

	{#if occasion !== CLASSIC && results.length > limit}
		<button type="button" class="mt-5 w-full rounded-md border border-neutral-300 bg-surface py-2.5 text-sm font-medium text-neutral-700 hover:bg-neutral-100" onclick={() => (limit += PAGE)}>
			Show more designs
		</button>
	{:else if hushed && !showAll}
		<button type="button" class="mt-5 w-full rounded-md border border-neutral-300 bg-surface py-2.5 text-sm font-medium text-neutral-700 hover:bg-neutral-100" onclick={() => (showAll = true)}>
			Show all designs
		</button>
	{/if}
</section>

<style>
	.chips {
		scrollbar-width: none;
	}
	.thumb {
		border-radius: 0.5rem;
		outline: none;
	}
	.picture {
		display: block;
		border-radius: 0.5rem;
		overflow: hidden;
		box-shadow:
			0 1px 2px rgba(28, 25, 23, 0.14),
			0 6px 16px -6px rgba(28, 25, 23, 0.28);
		transition: translate 200ms cubic-bezier(0.16, 1, 0.3, 1);
	}
	.thumb:hover .picture {
		translate: 0 -3px;
	}
	.thumb[aria-pressed='true'] .picture,
	.thumb:focus-visible .picture {
		outline: 3px solid var(--color-primary);
		outline-offset: 3px;
	}
	@media (prefers-reduced-motion: reduce) {
		.picture {
			transition: none;
		}
	}
</style>
