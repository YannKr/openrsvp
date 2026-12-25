<script lang="ts">
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import QRCode from 'qrcode';
	import { api } from '#lib/api/client.js';
	import type { Event, InviteCard } from '#lib/types/index.js';
	import { colorway, isDesign, loadDescription, loadDrawing, paint, type Design } from '#lib/designs/index.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import Button from '#lib/components/ui/Button.svelte';
	import DesignText from '#lib/components/invite/DesignText.svelte';

	// A 5 x 7 inch card with 1/8 inch of bleed and crop marks. The browser's
	// print dialog does the rest, "Save as PDF" included.

	const eventId = $derived(page.params.eventId);

	let loading = $state(true);
	let problem = $state('');
	let event = $state<Event | null>(null);
	let card = $state<InviteCard | null>(null);
	let design = $state<Design | null>(null);
	let drawing = $state('');
	let qr = $state('');

	let paper = $state<'home' | 'shop'>('home');
	let qrPlace = $state<'front' | 'back' | 'none'>('front');
	let messageOnBack = $state(false);
	const hasMessage = $derived(!!(card?.body?.trim() || card?.footer?.trim()));
	const hasBack = $derived((messageOnBack && hasMessage) || qrPlace === 'back');

	// The message on the back shrinks until it fits its own part of the card. The
	// QR code has a place that no text can take.
	let messageArea = $state<HTMLElement>();
	let messageSize = $state(13);
	$effect(() => {
		void [card, qrPlace, messageOnBack];
		const area = messageArea;
		if (!area) return;
		const text = area.firstElementChild as HTMLElement;
		const fits = (points: number) => {
			area.style.setProperty('--points', String(points));
			return text.scrollHeight <= area.clientHeight && text.scrollWidth <= area.clientWidth;
		};
		let [lo, hi] = [1, 13];
		if (fits(hi)) lo = hi;
		else
			for (let i = 0; i < 9; i++) {
				const mid = (lo + hi) / 2;
				if (fits(mid)) lo = mid;
				else hi = mid;
			}
		fits(lo);
		messageSize = lo;
	});

	onMount(async () => {
		try {
			const [e, i] = await Promise.all([
				api.get<{ data: Event }>(`/events/${eventId}`),
				api.get<{ data: InviteCard }>(`/invite/event/${eventId}`).catch(() => null)
			]);
			event = e.data;
			card = i?.data ?? null;
			if (!card || !isDesign(card.templateId)) {
				problem = 'Only the illustrated designs can be printed as a card. Choose one in the invite designer first.';
				return;
			}
			[design, drawing] = await Promise.all([loadDescription(card.templateId), loadDrawing(card.templateId)]);
			// Vector, so that it is sharp on paper.
			qr = await QRCode.toString(`${window.location.origin}/i/${event.shareToken}`, {
				type: 'svg',
				margin: 0,
				errorCorrectionLevel: 'M',
				color: { dark: '#111111', light: '#ffffff' }
			});
		} catch (err: unknown) {
			problem = (err as { message?: string }).message || 'Failed to load the invitation';
		} finally {
			loading = false;
		}
	});

	const extra = $derived.by((): Record<string, unknown> => {
		const data: unknown = card?.customData;
		try {
			return (typeof data === 'string' ? JSON.parse(data || '{}') : data) ?? {};
		} catch {
			return {};
		}
	});
	const colors = $derived(design && colorway(design, extra.colorway));
	const title = $derived((typeof extra.title === 'string' && extra.title.trim()) || event?.title || '');
	const date = $derived(event?.eventDate ? formatDateTime(event.eventDate, event.timezone) : '');

	// The card is 500 units wide, so 100 units are an inch. A code of 0.8 inch
	// with a white rim can be read by every phone. It takes a part of the text's
	// own box, the only place where a design has room for sure.
	const CODE = 80;
	const RIM = 7;
	const layout = $derived.by(() => {
		if (!design) return null;
		const [x, y, w, h] = design.text.box;
		const side = CODE + 2 * RIM;
		if (qrPlace !== 'front') return { text: design.text.box, code: null };
		if (w >= 330 || w > h * 1.2) return { text: [x, y, w - side - 12, h] as typeof design.text.box, code: [x + w - side, y + (h - side) / 2] };
		return { text: [x, y, w, h - side - 12] as typeof design.text.box, code: [x + (w - side) / 2, y + h - side] };
	});

	const marks = [
		'M37.5 50H12.5', 'M50 37.5V12.5', 'M550 37.5V12.5', 'M562.5 50H587.5',
		'M37.5 750H12.5', 'M50 762.5V787.5', 'M550 762.5V787.5', 'M562.5 750H587.5'
	].join('');
</script>

<svelte:head>
	<title>Print the invitation -- OpenRSVP</title>
	{#if paper === 'shop'}
		<!-- The page is the sheet itself: the card with its bleed and marks. -->
		{@html '<style>@page { size: 6in 8in; margin: 0 }</style>'}
	{:else}
		{@html '<style>@page { size: auto; margin: 0 }</style>'}
	{/if}
</svelte:head>

{#snippet sheet(content: import('svelte').Snippet)}
	<div class="sheet">
		<div class="bleed">
			{@render content()}
		</div>
		<svg class="marks" viewBox="0 0 600 800" aria-hidden="true">
			<path d={marks} fill="none" stroke="#000" stroke-width=".7" />
		</svg>
	</div>
{/snippet}

{#snippet front()}
	{#if design && colors && layout && event}
		<!-- The card itself is printed at exactly 5 x 7 inches. Around it the same
		     drawing continues in mirror image, so that a cut that is a little off
		     shows no white edge. The copies reach a hair under the card, which comes
		     last, or a fine line would show between them. -->
		{#each [-1, 1, 0] as row}
			{#each [-1, 1, 0] as column}
				<div class="tile" aria-hidden={row || column ? 'true' : undefined} style="left: {0.125 + column * 4.99}in; top: {0.125 + row * 6.99}in; transform: scale({column ? -1 : 1}, {row ? -1 : 1}); {paint(colors)}">
					{@html drawing}
				</div>
			{/each}
		{/each}
		<div class="card">
			<DesignText {design} {colors} heading={card?.heading ?? ''} {title} {date} place={event.location} box={layout.text} />
			{#if layout.code}
				<div class="code" style="left: {layout.code[0] / 5}%; top: {layout.code[1] / 7}%; width: {(CODE + 2 * RIM) / 5}%; padding: {RIM / 5}%">
					{@html qr}
				</div>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet back()}
	{#if design && colors && event}
		<div class="back" style="background: {colors.paper}; color: {colors.ink}">
			{#if messageOnBack && hasMessage}
				<div class="message" class:alone={qrPlace !== 'back'} bind:this={messageArea}>
					<div>
						{#if card?.body?.trim()}<p class="body" dir="auto">{card.body}</p>{/if}
						{#if card?.footer?.trim()}<p class="footer" dir="auto">{card.footer}</p>{/if}
					</div>
				</div>
			{/if}
			{#if qrPlace === 'back'}
				<div class="scan">
					<div class="code large">{@html qr}</div>
					<p>Scan to reply</p>
				</div>
			{/if}
		</div>
	{/if}
{/snippet}

<div class="toolbar border-b border-neutral-200 bg-surface">
	<div class="mx-auto flex max-w-5xl flex-wrap items-end gap-x-8 gap-y-4 px-4 py-4">
		<div class="mr-auto">
			<a href="/events/{eventId}/invite" class="text-sm text-primary hover:text-primary-hover">&larr; Back to the designer</a>
			<h1 class="mt-1 text-xl font-bold font-display text-neutral-900">Print the invitation</h1>
		</div>
		{#if design}
			<label class="text-sm font-medium text-neutral-700">
				Paper
				<select bind:value={paper} class="mt-1 block rounded-md border border-neutral-300 bg-surface px-3 py-2 text-sm text-neutral-900">
					<option value="home">My printer (Letter or A4)</option>
					<option value="shop">Print shop (6 × 8 inch PDF)</option>
				</select>
			</label>
			<label class="text-sm font-medium text-neutral-700">
				QR code
				<select bind:value={qrPlace} class="mt-1 block rounded-md border border-neutral-300 bg-surface px-3 py-2 text-sm text-neutral-900">
					<option value="front">On the front</option>
					<option value="back">On the back</option>
					<option value="none">None</option>
				</select>
			</label>
			{#if hasMessage}
				<label class="flex items-center gap-2 py-2 text-sm font-medium text-neutral-700">
					<input type="checkbox" bind:checked={messageOnBack} class="rounded border-neutral-300 text-primary focus:ring-primary/40" />
					Message on the back
				</label>
			{/if}
			<Button onclick={() => window.print()}>Print</Button>
		{/if}
	</div>
	{#if design}
		<p class="mx-auto max-w-5xl px-4 pb-4 text-sm text-neutral-600">
			Print at 100% or “actual size”, then cut along the marks for a card of 5 × 7 inches.
			{#if hasBack}The back is a second page: turn the sheet and print it, or let your printer use both sides.{/if}
			{#if paper === 'shop'}Choose “Save as PDF” in the print dialog and send that file.{/if}
			{#if event?.status === 'draft' && qrPlace !== 'none'}
				<strong class="text-neutral-900">The QR code works once you publish the event.</strong>
			{/if}
		</p>
		{#if hasMessage && !messageOnBack}
			<p class="mx-auto max-w-5xl px-4 pb-4 text-sm text-neutral-900" role="status">
				Your message (“{(card?.body?.trim() || card?.footer?.trim() || '').slice(0, 60)}{(card?.body?.trim() || card?.footer?.trim() || '').length > 60 ? '…' : ''}”) is not printed.
				<button type="button" class="font-medium underline" onclick={() => (messageOnBack = true)}>Print it on the back</button>
			</p>
		{:else if messageOnBack && messageSize < 7}
			<p class="mx-auto max-w-5xl px-4 pb-4 text-sm text-neutral-900" role="status">
				Your message is long, so its letters are only {messageSize.toFixed(1)} points large. A shorter one is easier to read.
			</p>
		{/if}
	{/if}
</div>

{#if loading}
	<div class="flex justify-center py-16"><div class="loading-spinner"></div></div>
{:else if problem}
	<div class="mx-auto max-w-md px-4 py-16 text-center text-neutral-700">
		<p>{problem}</p>
		<Button href="/events/{eventId}/invite" class="mt-4">Open the invite designer</Button>
	</div>
{:else}
	<div class="desk" class:home={paper === 'home'}>
		<div class="pages">
			{@render sheet(front)}
			{#if hasBack}{@render sheet(back)}{/if}
		</div>
	</div>
{/if}

<style>
	.desk {
		overflow-x: auto;
		padding: 2rem 1rem;
	}
	.pages {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: 2rem;
	}
	/* The bleed, and half an inch around the card for the marks. White, for the
	   paper is. */
	.sheet {
		position: relative;
		flex: none;
		width: 6in;
		height: 8in;
		background: #ffffff;
		box-shadow: 0 1px 4px rgba(28, 25, 23, 0.2);
		print-color-adjust: exact;
		-webkit-print-color-adjust: exact;
	}
	.bleed {
		position: absolute;
		inset: 0.375in;
		overflow: hidden;
	}
	.marks {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}
	.tile,
	.card {
		position: absolute;
		width: 5in;
		height: 7in;
	}
	.tile {
		overflow: hidden;
	}
	.tile :global(> svg) {
		display: block;
		width: 100%;
		height: 100%;
	}
	.card {
		left: 0.125in;
		top: 0.125in;
		container-type: inline-size;
	}
	.code {
		position: absolute;
		box-sizing: border-box;
		background: #ffffff;
		border-radius: 0.06in;
	}
	.code :global(svg) {
		display: block;
		width: 100%;
		height: auto;
	}
	.back {
		position: absolute;
		inset: 0;
		text-align: center;
		overflow-wrap: anywhere;
	}
	.back p {
		margin: 0;
	}
	/* Everything keeps half an inch from the cut. */
	.message {
		position: absolute;
		inset: 0.625in 0.625in 3.05in;
		display: flex;
		flex-direction: column;
		justify-content: center;
		font-size: calc(var(--points, 13) * 1pt);
	}
	.message.alone {
		bottom: 0.625in;
	}
	.body {
		line-height: 1.45;
		white-space: pre-line;
	}
	.footer {
		font-size: 0.85em;
		font-style: italic;
	}
	.body + .footer {
		margin-top: 1em;
	}
	.scan {
		position: absolute;
		left: 0;
		right: 0;
		bottom: 0.625in;
		font-size: 10pt;
		font-weight: 600;
	}
	.large {
		position: static;
		width: 1.6in;
		margin: 0 auto 0.1in;
		padding: 0.12in;
	}

	@media print {
		.toolbar {
			display: none;
		}
		.desk {
			padding: 0;
			overflow: visible;
		}
		.pages {
			display: block;
		}
		.sheet {
			box-shadow: none;
			break-after: page;
			break-inside: avoid;
		}
		.sheet:last-child {
			break-after: auto;
		}
		.home .sheet {
			margin: 0.6in auto 0;
		}
		:global(body),
		:global(body .min-h-screen) {
			background: #ffffff !important;
			min-height: 0 !important;
		}
	}
</style>
