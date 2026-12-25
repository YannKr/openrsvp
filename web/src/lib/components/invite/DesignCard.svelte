<script lang="ts">
	import { untrack } from 'svelte';
	import { colorway, isDesign, loadDescription, loadDrawing, paint, type Design } from '#lib/designs/index.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import CardNote from './CardNote.svelte';
	import CardRoom from './CardRoom.svelte';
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

	let design = $state<Design | null>(null);
	let drawing = $state('');
	// The opening plays once for each invitation, and never for people who ask
	// for less motion.
	let closed = $state(false);

	const extra = $derived.by((): Record<string, unknown> => {
		try {
			return JSON.parse(customData || '{}') ?? {};
		} catch {
			return {};
		}
	});
	const colors = $derived(design && colorway(design, extra.colorway));
	// The host may put other words on the card than the event's name.
	const title = $derived((typeof extra.title === 'string' && extra.title.trim()) || eventTitle);
	const date = $derived(eventDate && !Number.isNaN(Date.parse(eventDate)) ? formatDateTime(eventDate, timezone) : '');

	// The words matter more than the drawing. They show on plain paper as soon as
	// the small description is here, and the drawing follows when it can.
	const PATIENCE = 250;
	$effect(() => {
		const id = templateId;
		if (!isDesign(id)) {
			onunknown?.(id);
			return;
		}
		let current = true;
		const art = loadDrawing(id).catch(() => '');
		loadDescription(id).then(
			async (description) => {
				// On a good connection both come together, without a flash of paper.
				const early = await Promise.race([art, new Promise<string>((done) => setTimeout(done, PATIENCE, ''))]);
				if (!current) return;
				if (early && untrack(() => !design && mayOpen())) closed = true;
				[design, drawing] = [description, early];
				if (!early) {
					const late = await art;
					if (current) drawing = late;
				}
			},
			() => current && onunknown?.(id)
		);
		return () => {
			current = false;
		};
	});

	/** Whether to play the opening. A memorial has none, and neither has a card that is late already. */
	function mayOpen(): boolean {
		if (!opening || extra.quiet === true || matchMedia('(prefers-reduced-motion: reduce)').matches) return false;
		const key = `opened:${opening}`;
		try {
			if (localStorage.getItem(key)) return false;
			localStorage.setItem(key, '1');
			return true;
		} catch {
			return false; // No storage, so no way to know: leave the opening out.
		}
	}
</script>

<div class="invite-card">
	{#if !design || !colors}
		<CardRoom {title} {date} place={eventLocation} />
	{:else}
		<Envelope {colors} playing={closed} onend={() => (closed = false)}>
			<div class="card" style="{paint(colors)}; background: {colors.paper}">
				{#if drawing}
					<div class="drawing" class:still={closed || extra.quiet === true} role="img" aria-label={design.look}>
						<!-- Our own file, checked by npm run check:designs. -->
						{@html drawing}
					</div>
				{/if}
				<DesignText {design} {colors} {heading} {title} {date} place={eventLocation} />
			</div>
		</Envelope>
	{/if}
	<CardNote {body} {footer} {heading} {title} {date} place={eventLocation} background={colors?.paper} color={colors?.ink} />
</div>

<style>
	/* Like the other cards, an object with its own colours: the same in the light
	   and the dark theme. */
	.invite-card {
		width: 100%;
		max-width: 32rem;
		margin: 0 auto;
	}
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
	.drawing {
		animation: arrive 250ms ease-out;
	}
	@keyframes arrive {
		from {
			opacity: 0;
		}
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
		.drawing,
		.drawing :global(*) {
			animation: none !important;
		}
	}
	@media print {
		.card {
			print-color-adjust: exact;
			-webkit-print-color-adjust: exact;
		}
	}
</style>
