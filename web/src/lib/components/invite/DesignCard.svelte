<script lang="ts">
	import { onMount } from 'svelte';
	import { colorway, isDesign, loadDesign, paint, type Design } from '#lib/designs/index.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import DesignText from './DesignText.svelte';
	import Envelope from './Envelope.svelte';

	interface Props {
		templateId: string;
		heading: string;
		body: string;
		footer: string;
		eventTitle: string;
		eventDate: string;
		eventLocation: string;
		customData?: string;
		timezone?: string;
		opening?: string;
		/** Called when there is no such design, for example after going back to an older version. */
		onunknown?: (templateId: string) => void;
	}

	let { templateId, heading, body, footer, eventTitle, eventDate, eventLocation, customData = '{}', timezone, opening = '', onunknown }: Props = $props();

	let loaded = $state<{ design: Design; drawing: string } | null>(null);

	$effect(() => {
		const id = templateId;
		if (!isDesign(id)) {
			onunknown?.(id);
			return;
		}
		loadDesign(id).then(
			(result) => id === templateId && (loaded = result),
			() => id === templateId && onunknown?.(id)
		);
	});

	const extra = $derived.by((): Record<string, unknown> => {
		try {
			return JSON.parse(customData || '{}') ?? {};
		} catch {
			return {};
		}
	});
	const colors = $derived(loaded && colorway(loaded.design, extra.colorway));
	// The host may put other words on the card than the event's name.
	const title = $derived((typeof extra.title === 'string' && extra.title.trim()) || eventTitle);
	const date = $derived(eventDate && !Number.isNaN(Date.parse(eventDate)) ? formatDateTime(eventDate, timezone) : '');

	// On a phone the smallest text on the card is small print. Repeat it below.
	let smallest = $state(99);
	const repeat = $derived(smallest < 12.5 && (date || eventLocation));

	// The opening plays once for each invitation, and never for people who ask
	// for less motion.
	let closed = $state(false);
	onMount(() => {
		if (!opening || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		const key = `opened:${opening}`;
		try {
			closed = !localStorage.getItem(key);
			localStorage.setItem(key, '1');
		} catch {
			// No storage, so no way to know: leave the opening out.
		}
	});
</script>

<div class="invite-card">
	{#if !loaded || !colors}
		<div class="room"></div>
	{:else}
		<Envelope {colors} playing={closed} onend={() => (closed = false)}>
			<div class="card" style="{paint(colors)}; background: {colors.paper}">
				<div class="drawing" class:still={closed} role="img" aria-label={loaded.design.look}>
					<!-- Our own file, checked by npm run check:designs. -->
					{@html loaded.drawing}
				</div>
				<DesignText design={loaded.design} {colors} {heading} {title} {date} place={eventLocation} onsmallest={(size) => (smallest = size)} />
			</div>
		</Envelope>
	{/if}
	{#if loaded && colors && (body || footer || repeat)}
		<div class="note" style="background: {colors.paper}; color: {colors.ink}">
			{#if repeat}
				<div class="facts" aria-hidden="true">
					{#if date}<p>{date}</p>{/if}
					{#if eventLocation}<p dir="auto">{eventLocation}</p>{/if}
				</div>
			{/if}
			{#if body}<p class="body" dir="auto">{body}</p>{/if}
			{#if footer}<p class="footer" dir="auto">{footer}</p>{/if}
		</div>
	{/if}
</div>

<style>
	/* Like the other cards, an object with its own colours: the same in the light
	   and the dark theme. */
	.invite-card {
		width: 100%;
		max-width: 32rem;
		margin: 0 auto;
	}
	.room,
	.card {
		position: relative;
		width: 100%;
		aspect-ratio: 5 / 7;
	}
	.card {
		container-type: inline-size;
		overflow: hidden;
		border-radius: 0.5rem;
		box-shadow:
			0 1px 2px rgba(28, 25, 23, 0.12),
			0 12px 28px -8px rgba(28, 25, 23, 0.28);
	}
	.drawing,
	.drawing :global(> svg) {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}
	.note {
		margin-top: 1rem;
		padding: 1.5rem;
		border-radius: 0.5rem;
		text-align: center;
		overflow-wrap: anywhere;
		box-shadow:
			0 1px 2px rgba(28, 25, 23, 0.12),
			0 6px 16px -6px rgba(28, 25, 23, 0.2);
	}
	.note p {
		margin: 0;
	}
	.facts {
		font-weight: 600;
	}
	.facts + p,
	.body + p {
		margin-top: 0.75rem;
	}
	.body {
		line-height: 1.6;
		white-space: pre-line;
	}
	.footer {
		font-size: 0.875rem;
		font-style: italic;
	}

	/* A few gentle movements after the card appears, for five seconds at most:
	   whatever moves longer needs a button to stop it, and costs battery. The
	   separate properties leave an element's own transform alone. */
	.drawing :global(:is(.float, .sway, .twinkle, .drift)) {
		transform-box: fill-box;
		animation: 2400ms ease-in-out 200ms 2 both;
	}
	.drawing :global(.float) {
		animation-name: float;
	}
	.drawing :global(.sway) {
		transform-origin: 50% 100%;
		animation-name: sway;
	}
	.drawing :global(.twinkle) {
		animation-name: twinkle;
	}
	.drawing :global(.drift) {
		animation-name: drift;
	}
	.still :global(*) {
		animation: none !important;
	}
	@keyframes float {
		50% {
			translate: 0 -5px;
		}
	}
	@keyframes sway {
		25% {
			rotate: -1.6deg;
		}
		75% {
			rotate: 1.6deg;
		}
	}
	@keyframes twinkle {
		50% {
			opacity: 0.35;
		}
	}
	@keyframes drift {
		50% {
			translate: 7px 0;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.drawing :global(*) {
			animation: none !important;
		}
	}
	@media print {
		.card,
		.note {
			print-color-adjust: exact;
			-webkit-print-color-adjust: exact;
		}
	}
</style>
