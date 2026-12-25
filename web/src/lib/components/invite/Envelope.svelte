<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { Colorway } from '#lib/designs/index.js';
	import { mix } from '#lib/utils/contrast.js';

	// The card slides out of an envelope. The stage is exactly as large as the
	// card, so nothing on the page moves, and only decoration covers the card:
	// the page below can be used from the first moment.
	let { colors, playing, onend, children }: { colors: Colorway; playing: boolean; onend: () => void; children: Snippet } = $props();

	const skip = () => playing && onend();

	const paper = $derived(mix(colors.accent, '#ffffff', 0.12));
	const shade = $derived(mix(colors.accent, '#000000', 0.14));
	const deep = $derived(mix(colors.accent, '#000000', 0.32));
	const seal = $derived(mix(colors.paper, '#ffffff', 0.2));
</script>

<!-- Any tap, key or scroll shows the card at once. The event goes on to whatever it was for. -->
<svelte:window onpointerdown={skip} onkeydown={skip} onwheel={skip} ontouchmove={skip} />

<div class="stage" class:playing onanimationend={(e) => e.animationName.endsWith('leave') && skip()}>
	{#if playing}
		<svg class="envelope back" viewBox="0 0 500 355" aria-hidden="true">
			<rect x="4" y="4" width="492" height="352" rx="12" fill={deep} />
		</svg>
		<svg class="envelope lining" viewBox="0 0 500 355" aria-hidden="true">
			<path class="open" d="M6 4L232 -186Q250 -200 268 -186L494 4Z" fill={colors.paper} stroke={shade} stroke-width="8" stroke-linejoin="round" />
		</svg>
	{/if}
	<div class="card">{@render children()}</div>
	{#if playing}
		<svg class="envelope pocket" viewBox="0 0 500 355" aria-hidden="true">
			<path d="M4 14L214 186Q250 214 286 186L496 14V344Q496 356 484 356H16Q4 356 4 344Z" fill={shade} />
			<path d="M7 351L222 178Q250 156 278 178L493 351Q489 356 484 356H16Q11 356 7 351Z" fill={paper} stroke={deep} stroke-opacity=".3" stroke-width="2" />
			<g class="closed">
				<path d="M6 10Q8 4 16 4H484Q492 4 494 10L268 204Q250 218 232 204Z" fill={paper} stroke={deep} stroke-opacity=".35" stroke-width="2" />
				<circle cx="250" cy="196" r="30" fill={seal} />
				<path d="M250 212c-18-12-20-20-18-26 3-8 14-8 18 1 4-9 15-9 18-1 2 6 0 14-18 26Z" fill={colors.accent} />
			</g>
		</svg>
	{/if}
</div>

<style>
	/* All together 2.3 seconds. */
	.stage {
		position: relative;
		width: 100%;
	}
	.playing {
		aspect-ratio: 5 / 7;
		/* The envelope ends at the lower edge and hides the card below it. */
		clip-path: inset(-3rem -3rem 0);
		pointer-events: none;
	}
	.envelope {
		position: absolute;
		left: -2%;
		bottom: 0;
		width: 104%;
		overflow: visible;
	}
	.back,
	.lining,
	.pocket {
		animation:
			arrive 350ms cubic-bezier(0.16, 1, 0.3, 1) backwards,
			leave 550ms 1700ms cubic-bezier(0.7, 0, 0.84, 0) forwards;
	}
	.closed {
		transform-origin: 0 4px;
		animation: lift 220ms 450ms cubic-bezier(0.7, 0, 0.84, 0) forwards;
	}
	.open {
		transform-origin: 0 4px;
		transform: scaleY(0);
		animation: unfold 260ms 670ms cubic-bezier(0.16, 1, 0.3, 1) forwards;
	}
	.playing .card {
		position: absolute;
		inset: 0;
		animation: slide 950ms 850ms cubic-bezier(0.3, 0.7, 0.2, 1) both;
	}
	@keyframes arrive {
		from {
			opacity: 0;
			translate: 0 6%;
		}
	}
	@keyframes lift {
		to {
			transform: scaleY(0);
		}
	}
	@keyframes unfold {
		to {
			transform: scaleY(1);
		}
	}
	@keyframes slide {
		from {
			transform: translateY(52%) scale(0.92);
			visibility: hidden;
		}
		1% {
			visibility: visible;
		}
		to {
			transform: none;
		}
	}
	@keyframes leave {
		to {
			translate: 0 104%;
		}
	}
</style>
