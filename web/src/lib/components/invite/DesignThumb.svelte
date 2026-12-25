<script lang="ts">
	import { drawingURL, loadDrawing, type Colorway, type Design } from '#lib/designs/index.js';
	import DesignText from './DesignText.svelte';

	// A small card for the gallery. The drawing is a plain picture here: a
	// hundred of them inline would make the page slow.
	interface Props {
		design: Design;
		colors: Colorway;
		heading: string;
		title: string;
		date: string;
		place: string;
	}
	let { design, colors, heading, title, date, place }: Props = $props();

	let frame: HTMLElement;
	let visible = $state(false);
	let recoloured = $state('');

	$effect(() => {
		const observer = new IntersectionObserver(([entry]) => entry.isIntersecting && ((visible = true), observer.disconnect()), { rootMargin: '300px' });
		observer.observe(frame);
		return () => observer.disconnect();
	});

	// A picture knows nothing of the page's CSS variables, so other colours than
	// the drawing's own are written into it.
	$effect(() => {
		recoloured = '';
		if (!visible || colors === design.colorways[0]) return;
		const { d } = colors;
		let url = '';
		let current = true;
		loadDrawing(design.id).then(
			(svg) => {
				if (!current) return;
				svg = svg.replace(/var\(--d(\d)\s*,[^)]*\)/g, (whole, i) => d[i - 1] ?? whole);
				recoloured = url = URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml' }));
			},
			() => {}
		);
		return () => {
			current = false;
			URL.revokeObjectURL(url);
		};
	});
	const source = $derived(colors === design.colorways[0] ? drawingURL(design.id) : recoloured);
</script>

<div class="frame" style="background: {colors.paper}" bind:this={frame}>
	{#if visible}
		{#if source}<img src={source} alt={design.look} />{/if}
		<DesignText {design} {colors} {heading} {title} {date} {place} plain />
	{/if}
</div>

<style>
	.frame {
		position: relative;
		width: 100%;
		aspect-ratio: 5 / 7;
		overflow: hidden;
		container-type: inline-size;
	}
	img {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}
</style>
