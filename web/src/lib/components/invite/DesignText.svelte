<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { families } from '#lib/designs/fonts.js';
	import { colorway, declareFonts, type Colorway, type Design, type TextStyle } from '#lib/designs/index.js';
	import { readable } from '#lib/utils/contrast.js';

	interface Props {
		design: Design;
		colors?: Colorway;
		heading: string;
		title: string;
		date?: string;
		place?: string;
		/** Another box than the design's own, such as one that leaves room for a QR code. */
		box?: [number, number, number, number];
		/** A thumbnail's text is decoration: the button around it has a name. */
		plain?: boolean;
		/** The size of the smallest text, in CSS pixels, once it is known. */
		onsmallest?: (size: number) => void;
	}

	let { design, colors = colorway(design, ''), heading, title, date = '', place = '', box, plain = false, onsmallest }: Props = $props();

	const text = $derived(design.text);
	const [x, y, width, height] = $derived(box ?? text.box);
	const once = $derived(heading.trim() && heading.trim() !== title.trim() ? heading : '');

	// Lines break where a person would: after the weekday, before the time, and
	// after the commas of an address.
	const bindDate = (s: string) => s.replace(/^([^,]+, )(.*?)( at )(.*)$/, (_, weekday, day, at, clock) => weekday + day.replaceAll(' ', '\u00a0') + ' at\u00a0' + clock.replaceAll(' ', '\u00a0'));
	const bindPlace = (s: string) =>
		s
			.split(', ')
			.map((part) => (part.length <= 22 ? part.replaceAll(' ', '\u00a0') : part.replace(/\b(\d{1,5}) (?=\p{L})/gu, '$1\u00a0')))
			.join(', ');

	interface Part {
		role: 'heading' | 'title' | 'details';
		words: string;
		style: TextStyle;
	}
	const parts = $derived(
		(
			[
				{ role: 'heading', words: once, style: text.heading },
				{ role: 'title', words: title || heading, style: text.title },
				{ role: 'details', words: bindDate(date), style: text.details },
				{ role: 'details', words: bindPlace(place), style: text.details }
			] as Part[]
		).filter((part) => part.words.trim())
	);

	// Sizes are in units of the drawing, which is 500 wide. The style turns them
	// into cqw, so the text grows with the card, on paper too.
	let sizes = $state<number[]>([]);
	let broken = $state<boolean[]>([]);
	let ready = $state(false);

	let boxElement: HTMLElement;
	let content: HTMLElement;

	/** The largest value from 0 to 1 that passes, by halving. */
	function largest(passes: (t: number) => boolean): number {
		if (passes(1)) return 1;
		let [lo, hi] = [0, 1];
		for (let i = 0; i < 8; i++) {
			const mid = (lo + hi) / 2;
			if (passes(mid)) lo = mid;
			else hi = mid;
		}
		return lo;
	}

	/**
	 * Finds the sizes at which everything fits the box. First no word may be
	 * wider than the box, then the title and heading shrink until the whole fits
	 * its height, and only then the details do.
	 */
	function fit() {
		const elements = [...(content?.children ?? [])] as HTMLElement[];
		if (!elements.length || !boxElement.clientWidth || elements.length !== parts.length) return;
		const set = (i: number, size: number) => elements[i].style.setProperty('--size', String(size));
		const tooWide = (i: number) => elements[i].scrollWidth > elements[i].clientWidth;
		const fits = () => content.offsetHeight <= boxElement.clientHeight;

		const details = Math.min(text.details.max, ...parts.map((p) => p.style.max));
		const least = parts.map(({ role, style }) =>
			role === 'title' ? Math.min(style.max, details * 1.35) : role === 'heading' ? Math.min(style.max, details) : style.max * 0.8
		);
		const most = parts.map(({ style }, i) => {
			elements[i].classList.remove('broken');
			const size = (t: number) => least[i] + (style.max - least[i]) * t;
			const t = largest((t) => (set(i, size(t)), !tooWide(i)));
			set(i, size(t));
			// One endless word: rather broken than tiny.
			if (t === 0 && tooWide(i)) elements[i].classList.add('broken');
			return size(t);
		});
		const display = (t: number) => parts.map(({ role }, i) => (role === 'details' ? most[i] : least[i] + (most[i] - least[i]) * t));
		const apply = (all: number[]) => (all.forEach((size, i) => set(i, size)), fits());

		let result = display(largest((t) => apply(display(t))));
		if (!apply(result)) {
			const smallest = result;
			const k = largest((k) => apply(smallest.map((size) => size * (0.15 + 0.85 * k))));
			result = smallest.map((size) => size * (0.15 + 0.85 * k));
			apply(result);
		}
		sizes = result;
		broken = elements.map((el) => el.classList.contains('broken'));
		onsmallest?.((Math.min(...result) * boxElement.offsetWidth) / width);
	}

	const fontOf = ({ font, weight }: TextStyle) => `${weight} 40px ${families[font]}`;

	$effect(() => {
		declareFonts(design);
		void [parts, width, height];
		let current = true;
		// Measure in the real fonts, but do not hide the text for long when they
		// are slow: fit it in the spare fonts, and again when they arrive.
		const fonts = Promise.allSettled(parts.map((part) => document.fonts.load(fontOf(part.style), part.words)));
		const show = () => {
			if (!current) return;
			untrack(fit);
			ready = true;
		};
		const slow = setTimeout(show, untrack(() => ready) ? 0 : 1200);
		fonts.then(() => {
			clearTimeout(slow);
			show();
		});
		return () => {
			current = false;
			clearTimeout(slow);
		};
	});

	onMount(() => {
		// Rounding differs a little from width to width.
		const observer = new ResizeObserver(() => ready && fit());
		observer.observe(boxElement);
		return () => observer.disconnect();
	});

	// Scripts with marks above or below their letters need more room than Latin.
	const tall = (words: string) => /[^\u0000-\u024f\u2000-\u206f\u20a0-\u20cf\p{Extended_Pictographic}\ufe0f]/u.test(words);

	// The accent colour stands out enough for large text only.
	const accent = $derived.by(() => {
		const i = parts.findIndex((part) => part.role === 'title');
		return readable(colors.accent, [colors.paper], (sizes[i] ?? 99) >= 36 ? 3.05 : 4.6, colors.ink);
	});
</script>

<div
	class="box"
	class:ready
	style="left: {x / 5}%; top: {y / 7}%; width: {width / 5}%; height: {height / 7}%; text-align: {text.align}"
	bind:this={boxElement}
>
	<div class="content" bind:this={content}>
		{#each parts as { role, words, style }, i}
			<svelte:element
				this={role === 'title' && !plain ? 'h1' : 'p'}
				class="{role} {broken[i] ? 'broken' : ''}"
				dir="auto"
				style="--size: {sizes[i] ?? style.max}; font-family: {families[style.font]}; font-weight: {style.weight}; text-transform: {style.case === 'upper' ? 'uppercase' : 'none'}; color: {role === 'title' ? accent : colors.ink}; line-height: {tall(words) ? 1.35 : role === 'title' ? 1.06 : 1.25}"
			>{words}</svelte:element>
		{/each}
	</div>
</div>

<style>
	.box {
		position: absolute;
		display: flex;
		flex-direction: column;
		justify-content: center;
		opacity: 0;
	}
	.ready {
		opacity: 1;
		transition: opacity 200ms;
	}
	.content {
		width: 100%;
	}
	.content > * {
		/* The card's own width is 100cqw and 500 units. */
		font-size: calc(var(--size) * 0.2cqw);
		margin: 0;
		letter-spacing: normal;
		text-wrap: balance;
		overflow-wrap: normal;
		word-break: normal;
		hyphens: none;
	}
	.content > .broken {
		overflow-wrap: anywhere;
	}
	.title {
		margin-block: 0.12em 0.22em;
	}
	.details {
		margin-top: 0.15em;
	}
	@media (prefers-reduced-motion: reduce) {
		.ready {
			transition: none;
		}
	}
</style>
