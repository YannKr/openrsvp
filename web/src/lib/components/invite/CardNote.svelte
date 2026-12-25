<script lang="ts">
	// The host's message, on a slip of paper under an illustrated card. It is on
	// the page from the first moment, so that nothing below it moves when the
	// card arrives.
	interface Props {
		body: string;
		footer: string;
		heading: string;
		title: string;
		date: string;
		place: string;
		background?: string;
		color?: string;
	}
	let { body, footer, heading, title, date, place, background = '#ffffff', color = '#44403c' }: Props = $props();

	// On a phone, and with long texts, the date on the card is small print.
	let width = $state(0);
	const repeat = $derived((date || place) && ((width > 0 && width < 440) || heading.length + title.length + place.length > 140));
</script>

<div bind:clientWidth={width}>
	{#if body || footer || repeat}
		<div class="note" style="background: {background}; color: {color}">
			{#if repeat}
				<div class="facts" aria-hidden="true">
					{#if date}<p>{date}</p>{/if}
					{#if place}<p dir="auto">{place}</p>{/if}
				</div>
			{/if}
			{#if body}<p class="body" dir="auto">{body}</p>{/if}
			{#if footer}<p class="footer" dir="auto">{footer}</p>{/if}
		</div>
	{/if}
</div>

<style>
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
	p {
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
	@media print {
		.note {
			print-color-adjust: exact;
			-webkit-print-color-adjust: exact;
		}
	}
</style>
