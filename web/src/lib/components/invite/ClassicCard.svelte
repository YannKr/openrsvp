<script module lang="ts">
	const classic = [
		'balloon-party', 'confetti', 'unicorn-magic', 'superhero', 'garden-picnic',
		'elegant-affair', 'clean-minimal', 'tropical-vibes', 'vintage-retro', 'chalkboard'
	];

	/** Reports whether a template is one of the ten without an illustration. */
	export const isClassic = (templateId: string) => classic.includes(templateId);
</script>

<script lang="ts">
	import { hexColor, luminance, mix, readable } from '#lib/utils/contrast.js';

	interface Props {
		templateId: string;
		heading: string;
		body: string;
		footer: string;
		primaryColor: string;
		secondaryColor: string;
		font: string;
		eventTitle: string;
		eventDate: string;
		eventLocation: string;
		customData?: string;
		timezone?: string;
	}

	let {
		templateId,
		heading,
		body,
		footer,
		primaryColor,
		secondaryColor,
		font,
		eventTitle,
		eventDate,
		eventLocation,
		customData = '{}',
		timezone
	}: Props = $props();

	const parsedCustomData = $derived.by(() => {
		try {
			return JSON.parse(customData || '{}');
		} catch {
			return {};
		}
	});

	// Validate the background image URL before binding it to a CSS
	// background-image: url(...) attribute. Without this, an organizer could
	// craft customData.backgroundImage with javascript:, data:, or unclosed
	// url() syntax that escapes the property and injects arbitrary CSS into
	// the guest-facing page. We only permit http(s) origins or relative
	// paths that begin with /; everything else is dropped.
	function sanitizeBackgroundURL(raw: unknown): string {
		if (typeof raw !== 'string' || raw === '') return '';
		const trimmed = raw.trim();
		// Reject anything containing CSS-syntax breakout characters.
		if (/[()'"<>\\]/.test(trimmed)) return '';
		// Allow same-origin relative paths.
		if (trimmed.startsWith('/')) return trimmed;
		// Otherwise require a fully-qualified http(s) URL.
		try {
			const u = new URL(trimmed);
			if (u.protocol === 'http:' || u.protocol === 'https:') return trimmed;
		} catch {
			/* fall through */
		}
		return '';
	}
	const backgroundImage = $derived(sanitizeBackgroundURL(parsedCustomData?.backgroundImage));

	// Hosts can turn the emojis and other decorations off. Cards saved before
	// the switch existed keep them.
	const showDecorations = $derived(parsedCustomData?.decorations !== false);

	interface Look {
		// The template's own colours, for a card without colours of its own.
		primary: string;
		secondary: string;
		emojis?: [string, string];
		dark?: boolean;
		angle?: number;
		// Colours washed over the card from one side to the other, and how much.
		tints?: (p: string, s: string) => [color: string, amount: number][];
		heading?: (p: string, s: string) => string[];
		title?: string;
		details?: string;
		body?: string;
		footer?: string;
		icon?: string;
	}

	// An invitation is an object with its own colours, like one made of paper:
	// it looks the same in the light and the dark theme. So nothing here may
	// use the theme's --color-* variables or let the page shine through.
	const PAPER = '#ffffff';
	const SLATE = '#1c1917';

	const defaultLook: Look = {
		primary: '#E54666',
		secondary: '#f472b6',
		tints: (p, s) => [[p, 0.13], [s, 0.13]]
	};

	const looks: Record<string, Look> = {
		'balloon-party': {
			primary: '#ea580c',
			secondary: '#d97706',
			emojis: ['\u{1F388}', '\u{1F389}'],
			tints: (p, s) => [[p, 0.13], [s, 0.13]]
		},
		confetti: {
			primary: '#E54666',
			secondary: '#f472b6',
			emojis: ['\u{1F38A}', '\u{1F38A}'],
			tints: (p, s) => [[p, 0.07], [s, 0.07], [p, 0.07]],
			heading: (p, s) => [p, s]
		},
		'unicorn-magic': {
			primary: '#a855f7',
			secondary: '#ec4899',
			emojis: ['\u{2728}', '\u{1F984}'],
			tints: () => [['#a855f7', 0.13], ['#ec4899', 0.13], ['#c084fc', 0.13]],
			heading: () => ['#a855f7', '#ec4899', '#c084fc']
		},
		superhero: {
			primary: '#ef4444',
			secondary: '#3b82f6',
			emojis: ['\u{26A1}', '\u{1F4A5}'],
			tints: () => [['#ef4444', 0.07], ['#3b82f6', 0.07]]
		},
		'garden-picnic': {
			primary: '#22c55e',
			secondary: '#a3e635',
			emojis: ['\u{1F33F}', '\u{1F338}'],
			angle: 180,
			tints: () => [['#22c55e', 0.05], ['#a3e635', 0.07], ['#22c55e', 0.05]],
			heading: () => ['#166534']
		},
		'elegant-affair': {
			primary: '#E54666',
			secondary: '#d4a574',
			emojis: ['\u{1F48E}', '\u{1F48E}'],
			tints: (p, s) => [[p, 0.03], [s, 0.03]]
		},
		'clean-minimal': {
			primary: '#E7E5E4',
			secondary: '#E54666',
			heading: () => ['#1C1917'],
			details: '#78716C'
		},
		'tropical-vibes': {
			primary: '#f97316',
			secondary: '#fbbf24',
			emojis: ['\u{1F334}', '\u{1F334}'],
			tints: (p, s) => [[p, 0.08], [s, 0.08]]
		},
		'vintage-retro': {
			primary: '#92400e',
			secondary: '#d97706',
			emojis: ['\u{1F4F7}', '\u{1F4F7}'],
			tints: (p, s) => [[p, 0.04], [s, 0.04]],
			details: '#92400e',
			body: '#78350f'
		},
		chalkboard: {
			primary: '#44403C',
			secondary: '#A8A29E',
			emojis: ['\u{270D}', '\u{270D}'],
			dark: true,
			heading: () => ['#F5F5F4'],
			title: '#D6D3D1',
			details: '#A8A29E',
			body: '#E7E5E4',
			footer: '#A8A29E',
			icon: '#A8A29E'
		}
	};

	const look = $derived(Object.hasOwn(looks, templateId) ? looks[templateId] : defaultLook);
	const wrapperClass = $derived(look === defaultLook ? 'default-template' : templateId);

	// Small dots that can lie behind the text, at their most opaque.
	const confettiColors = ['#E54666', '#f472b6', '#f59e0b', '#10b981', '#3b82f6', '#ef4444'];
	const dots = $derived.by((): [colors: string[], opacity: number] => {
		if (!showDecorations) return [[], 0];
		if (templateId === 'confetti') return [confettiColors, 0.45];
		if (templateId === 'unicorn-magic') return [['#fbbf24'], 1];
		if (templateId === 'chalkboard') return [['#fafaf9'], 0.16];
		return [[], 0];
	});

	// A random place for dot i, each in its own cell of a grid: two dots on top of
	// each other would hide more of the paper than one may.
	function place(i: number, columns: number, rows: number): string {
		const left = ((i % columns) + Math.random() * 0.75) / columns;
		const top = (Math.floor(i / columns) + Math.random() * 0.75) / rows;
		return `left: ${left * 100}%; top: ${top * 100}%;`;
	}

	// WCAG AA asks 3:1 for large text and icons and 4.5:1 for other text. The
	// little extra covers the browser's rounding of gradients.
	const LARGE = 3.1;
	const SMALL = 4.6;

	// Hosts may pick any colour, a white heading on a white card included, and
	// any photo. A colour that cannot be read is moved towards black (white on
	// the chalkboard) just far enough. The server does the same for the picture
	// in link previews.
	const colors = $derived.by(() => {
		const primary = hexColor(primaryColor, look.primary);
		const secondary = hexColor(secondaryColor, look.secondary);
		const paper = look.dark ? SLATE : PAPER;
		const end = look.dark ? '#ffffff' : '#000000';

		const tints = look.tints?.(primary, secondary) ?? [[paper, 0], [paper, 0]];
		const wash = tints.map(([c, amount]) => mix(paper, c, amount));

		// The hardest photo to read on is a black one, or a white one on the
		// chalkboard, seen through the veil that lies over it.
		const veil = look.dark ? 0.88 : 0.85;
		const behind = backgroundImage ? [mix(look.dark ? '#ffffff' : '#000000', paper, veil)] : [...wash];
		const [dotColors, opacity] = dots;
		behind.push(...behind.flatMap((bg) => dotColors.map((c) => mix(bg, c, opacity))));
		// Only the hardest one matters: the darkest, or the lightest for light text.
		behind.sort((a, b) => (luminance(a) - luminance(b)) * (look.dark ? -1 : 1));
		const text = (c: string, ratio = SMALL) => readable(c, [behind[0]], ratio, end);

		const heading = (look.heading?.(primary, secondary) ?? [primary]).map((c) => text(c, LARGE));
		return {
			primary,
			secondary,
			background: `linear-gradient(${look.angle ?? 135}deg, ${wash.join(', ')})`,
			veil: `color-mix(in srgb, ${paper} ${veil * 100}%, transparent)`,
			heading: heading[0],
			headingGradient: heading.length > 1 ? `linear-gradient(135deg, ${heading.join(', ')})` : 'none',
			title: text(look.title ?? '#44403C'),
			details: text(look.details ?? '#44403C'),
			body: text(look.body ?? '#44403C'),
			footer: text(look.footer ?? '#78716C'),
			icon: text(look.icon ?? secondary, LARGE)
		};
	});

	function formatDate(dateStr: string): string {
		if (!dateStr) return '';
		try {
			const date = new Date(dateStr);
			const opts: Intl.DateTimeFormatOptions = {
				weekday: 'long',
				year: 'numeric',
				month: 'long',
				day: 'numeric',
				hour: 'numeric',
				minute: '2-digit'
			};
			if (timezone) opts.timeZone = timezone;
			return date.toLocaleDateString('en-US', opts);
		} catch {
			return dateStr;
		}
	}
</script>

<div
	class="invite-card {wrapperClass}"
	style="
		--primary: {colors.primary};
		--secondary: {colors.secondary};
		--card-bg: {colors.background};
		--veil: {colors.veil};
		--heading: {colors.heading};
		--heading-gradient: {colors.headingGradient};
		--title: {colors.title};
		--details: {colors.details};
		--body: {colors.body};
		--footer: {colors.footer};
		--icon: {colors.icon};
		--card-font: {font || 'inherit'};
	"
>
	<!-- Background image with readability overlay -->
	{#if backgroundImage}
		<div
			class="bg-image-layer"
			style="background-image: url({backgroundImage});"
			aria-hidden="true"
		></div>
		<div class="bg-image-overlay" aria-hidden="true"></div>
	{/if}

	<!-- Template decorations -->
	{#if showDecorations && templateId === 'confetti'}
		<div class="confetti-dots" aria-hidden="true">
			{#each Array(20) as _, i}
				<span
					class="confetti-dot"
					style="
						{place(i, 4, 5)}
						background: {confettiColors[i % 6]};
						animation-delay: {Math.random() * 2}s;
						width: {4 + Math.random() * 6}px;
						height: {4 + Math.random() * 6}px;
					"
				></span>
			{/each}
		</div>
	{/if}

	{#if showDecorations && templateId === 'unicorn-magic'}
		<div class="sparkle-container" aria-hidden="true">
			{#each Array(8) as _, i}
				<span
					class="sparkle"
					style="
						left: {10 + Math.random() * 80}%;
						top: {10 + Math.random() * 80}%;
						animation-delay: {Math.random() * 3}s;
					"
				></span>
			{/each}
		</div>
	{/if}

	{#if showDecorations && templateId === 'garden-picnic'}
		<div class="garden-decor-top" aria-hidden="true">
			<span class="leaf leaf-1">{'\u{1F33F}'}</span>
			<span class="leaf leaf-2">{'\u{1F340}'}</span>
			<span class="leaf leaf-3">{'\u{1F33F}'}</span>
		</div>
		<div class="garden-decor-bottom" aria-hidden="true">
			<span class="flower flower-1">{'\u{1F338}'}</span>
			<span class="flower flower-2">{'\u{1F33B}'}</span>
			<span class="flower flower-3">{'\u{1F338}'}</span>
		</div>
	{/if}

	{#if showDecorations && templateId === 'tropical-vibes'}
		<div class="wave-decor" aria-hidden="true">
			<span class="wave wave-1">{'\u{1F30A}'}</span>
			<span class="wave wave-2">{'\u{1F30A}'}</span>
			<span class="wave wave-3">{'\u{1F30A}'}</span>
		</div>
	{/if}

	{#if showDecorations && templateId === 'chalkboard'}
		<div class="chalk-dots" aria-hidden="true">
			{#each Array(12) as _, i}
				<span
					class="chalk-dot"
					style="
						{place(i, 3, 4)}
						width: {2 + Math.random() * 3}px;
						height: {2 + Math.random() * 3}px;
						opacity: {0.08 + Math.random() * 0.08};
					"
				></span>
			{/each}
		</div>
	{/if}

	<!-- Card header -->
	<div class="card-header">
		{#if showDecorations && look.emojis}
			<span class="decor-emoji decor-left" aria-hidden="true">{look.emojis[0]}</span>
		{/if}
		<h1 class="card-heading" style="font-family: {font || 'inherit'}">
			{heading || eventTitle}
		</h1>
		{#if showDecorations && look.emojis}
			<span class="decor-emoji decor-right" aria-hidden="true">{look.emojis[1]}</span>
		{/if}
	</div>

	<!-- Event details -->
	<div class="card-details">
		{#if eventTitle && heading && heading !== eventTitle}
			<p class="event-title">{eventTitle}</p>
		{/if}
		{#if eventDate}
			<div class="detail-row">
				<svg class="detail-icon" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
					<path stroke-linecap="round" stroke-linejoin="round" d="M8 7V3m8 4V3m-9 8h10M5 21h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z" />
				</svg>
				<span>{formatDate(eventDate)}</span>
			</div>
		{/if}
		{#if eventLocation}
			<div class="detail-row">
				<svg class="detail-icon" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
					<path stroke-linecap="round" stroke-linejoin="round" d="M17.657 16.657L13.414 20.9a1.998 1.998 0 01-2.827 0l-4.244-4.243a8 8 0 1111.314 0z" />
					<path stroke-linecap="round" stroke-linejoin="round" d="M15 11a3 3 0 11-6 0 3 3 0 016 0z" />
				</svg>
				<span>{eventLocation}</span>
			</div>
		{/if}
	</div>

	<!-- Card body -->
	{#if body}
		<div class="card-body">
			<p>{body}</p>
		</div>
	{/if}

	<!-- Card footer -->
	{#if footer}
		<div class="card-footer">
			<p>{footer}</p>
		</div>
	{/if}
</div>

<style>
	.invite-card {
		position: relative;
		overflow: hidden;
		background: var(--card-bg);
		border: 2px solid var(--primary);
		overflow-wrap: break-word;
		border-radius: 1.5rem;
		padding: 2.5rem 2rem;
		text-align: center;
		font-family: var(--card-font, var(--font-body));
		max-width: 32rem;
		width: 100%;
		margin: 0 auto;
	}

	/* Background image layers */
	.bg-image-layer {
		position: absolute;
		inset: 0;
		background-size: cover;
		background-position: center;
		z-index: 0;
	}
	.bg-image-overlay {
		position: absolute;
		inset: 0;
		background: var(--veil);
		z-index: 0;
	}

	/* Balloon Party */
	.balloon-party {
		border-style: dashed;
		border-width: 3px;
		border-radius: 2rem;
	}
	.balloon-party .card-heading {
		font-size: 2rem;
		font-weight: 800;
		letter-spacing: -0.025em;
	}
	.balloon-party .decor-emoji {
		font-size: 2rem;
	}

	/* Confetti */
	.confetti {
		border-width: 3px;
		border-style: solid;
		border-image: linear-gradient(135deg, #E54666, #f472b6, #f59e0b, #10b981) 1;
		border-radius: 0;
		overflow: hidden;
	}
	.confetti-dots {
		position: absolute;
		inset: 0;
		pointer-events: none;
	}
	.confetti-dot {
		position: absolute;
		border-radius: 50%;
		opacity: 0.3;
		animation: confetti-float 3s ease-in-out infinite;
	}
	@keyframes confetti-float {
		0%, 100% { transform: translateY(0) rotate(0deg); opacity: 0.3; }
		50% { transform: translateY(-8px) rotate(180deg); opacity: 0.45; }
	}
	.confetti .card-heading {
		font-size: 2rem;
		font-weight: 800;
		background: var(--heading-gradient);
		-webkit-background-clip: text;
		-webkit-text-fill-color: transparent;
		background-clip: text;
	}

	/* Unicorn Magic */
	.unicorn-magic {
		border-color: var(--primary);
		border-width: 2px;
		box-shadow: 0 0 30px #a855f733, 0 0 60px #ec489911;
	}
	.unicorn-magic .card-heading {
		font-size: 2rem;
		font-weight: 800;
		background: var(--heading-gradient);
		-webkit-background-clip: text;
		-webkit-text-fill-color: transparent;
		background-clip: text;
	}
	.sparkle-container {
		position: absolute;
		inset: 0;
		pointer-events: none;
	}
	.sparkle {
		position: absolute;
		width: 6px;
		height: 6px;
		background: #fbbf24;
		border-radius: 50%;
		animation: sparkle-twinkle 2s ease-in-out infinite;
	}
	@keyframes sparkle-twinkle {
		0%, 100% { opacity: 0.2; transform: scale(0.5); }
		50% { opacity: 1; transform: scale(1.2); }
	}

	/* Superhero */
	.superhero {
		border-width: 4px;
		border-color: var(--primary);
		border-radius: 0.5rem;
		box-shadow: 4px 4px 0 var(--secondary);
	}
	.superhero .card-heading {
		font-size: 2.25rem;
		font-weight: 900;
		text-transform: uppercase;
		letter-spacing: 0.05em;
		text-shadow: 2px 2px 0 var(--secondary);
	}
	.superhero .decor-emoji {
		font-size: 1.75rem;
	}

	/* Garden Picnic */
	.garden-picnic {
		border-color: var(--primary);
		border-width: 2px;
		border-radius: 2rem;
	}
	.garden-picnic .card-heading {
		font-size: 1.875rem;
		font-weight: 700;
	}
	.garden-decor-top, .garden-decor-bottom {
		display: flex;
		justify-content: center;
		gap: 1rem;
		font-size: 1.5rem;
		opacity: 0.6;
	}
	.garden-decor-top {
		margin-bottom: 0.5rem;
	}
	.garden-decor-bottom {
		margin-top: 0.5rem;
	}
	.leaf, .flower {
		display: inline-block;
		animation: sway 3s ease-in-out infinite;
	}
	.leaf-2, .flower-2 { animation-delay: 0.5s; }
	.leaf-3, .flower-3 { animation-delay: 1s; }
	@keyframes sway {
		0%, 100% { transform: rotate(-5deg); }
		50% { transform: rotate(5deg); }
	}

	/* Elegant Affair */
	.elegant-affair {
		border-width: 1px;
		border-radius: 1.5rem;
		box-shadow: 0 4px 24px rgba(0, 0, 0, 0.06);
	}
	.elegant-affair .card-heading {
		font-size: 2rem;
		font-weight: 400;
		font-style: italic;
		letter-spacing: 0.02em;
	}
	.elegant-affair .decor-emoji {
		font-size: 1.25rem;
		opacity: 0.7;
	}

	/* Clean Minimal */
	.clean-minimal {
		border-width: 1px;
		border-radius: 0.75rem;
	}
	.clean-minimal .card-heading {
		font-size: 1.75rem;
		font-weight: 600;
		font-family: var(--font-display);
	}

	/* Tropical Vibes */
	.tropical-vibes {
		border-style: dashed;
		border-width: 2px;
		border-radius: 1.5rem;
	}
	.tropical-vibes .card-heading {
		font-size: 2rem;
		font-weight: 800;
	}
	.tropical-vibes .decor-emoji {
		font-size: 1.75rem;
		animation: sway 4s ease-in-out infinite;
	}
	.wave-decor {
		display: flex;
		justify-content: center;
		gap: 0.5rem;
		font-size: 1.5rem;
		margin-top: 0.5rem;
		opacity: 0.5;
		position: relative;
		z-index: 1;
	}
	.wave {
		display: inline-block;
		animation: sway 3s ease-in-out infinite;
	}
	.wave-2 { animation-delay: 0.3s; }
	.wave-3 { animation-delay: 0.6s; }

	/* Vintage Retro */
	.vintage-retro {
		border-width: 3px;
		border-radius: 0.25rem;
		outline: 3px solid var(--primary);
		outline-offset: 4px;
	}
	.vintage-retro .card-heading {
		font-size: 1.75rem;
		font-weight: 800;
		text-transform: uppercase;
		letter-spacing: 0.08em;
	}
	.vintage-retro .decor-emoji {
		font-size: 1.25rem;
		opacity: 0.7;
	}

	/* Chalkboard */
	.chalkboard {
		border-style: dashed;
		border-width: 2px;
		border-radius: 0.5rem;
	}
	.chalkboard .card-heading {
		font-size: 2rem;
		font-weight: 700;
		font-family: var(--font-display);
	}
	.chalkboard .decor-emoji {
		font-size: 1.25rem;
	}
	.chalk-dots {
		position: absolute;
		inset: 0;
		pointer-events: none;
	}
	.chalk-dot {
		position: absolute;
		border-radius: 50%;
		background: #fafaf9;
	}

	/* Default template */
	.default-template .card-heading {
		font-size: 2rem;
		font-weight: 700;
	}

	/* Shared styles */
	.card-header {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.75rem;
		margin-bottom: 1.5rem;
		position: relative;
		z-index: 1;
	}

	.card-heading {
		line-height: 1.2;
		margin: 0;
		/* A word breaks only when the card itself is too narrow for it. */
		max-width: 100%;
		font-family: var(--font-display);
		color: var(--heading);
	}

	.decor-emoji {
		font-size: 1.5rem;
		flex-shrink: 0;
	}

	.card-details {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		margin-bottom: 1.5rem;
		position: relative;
		z-index: 1;
	}

	.event-title {
		font-size: 1.125rem;
		font-weight: 600;
		color: var(--title);
		margin: 0;
	}

	.detail-row {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		color: var(--details);
		font-size: 0.9375rem;
	}

	.detail-row span {
		min-width: 0;
	}

	.detail-icon {
		width: 1.125rem;
		height: 1.125rem;
		flex-shrink: 0;
		color: var(--icon);
	}

	.card-body {
		position: relative;
		z-index: 1;
		margin-bottom: 1.5rem;
		padding: 1rem 0;
		border-top: 1px solid color-mix(in srgb, var(--primary) 20%, transparent);
		border-bottom: 1px solid color-mix(in srgb, var(--primary) 20%, transparent);
	}

	.card-body p {
		color: var(--body);
		font-size: 1rem;
		line-height: 1.6;
		margin: 0;
		white-space: pre-line;
	}

	.card-footer {
		position: relative;
		z-index: 1;
	}

	.card-footer p {
		color: var(--footer);
		font-size: 0.875rem;
		font-style: italic;
		margin: 0;
	}
</style>
