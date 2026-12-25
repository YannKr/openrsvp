<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import type { InviteCard, Event } from '#lib/types/index.js';
	import AppShell from '#lib/components/layout/AppShell.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Textarea from '#lib/components/ui/Textarea.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Card from '#lib/components/ui/Card.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import InviteCardPreview from '#lib/components/invite/InviteCardPreview.svelte';
	import DesignGallery, { type Choice } from '#lib/components/invite/DesignGallery.svelte';
	import DesignThumb from '#lib/components/invite/DesignThumb.svelte';
	import { catalog } from '#lib/designs/catalog.js';
	import { colorway } from '#lib/designs/index.js';
	import type { Texts } from '#lib/designs/match.js';
	import { formatDateTime } from '#lib/utils/dates.js';
	import { onMount } from 'svelte';

	const eventId = $derived(page.params.eventId);

	let loading = $state(true);
	let saving = $state(false);
	let saved = $state(false);
	let event: Event | null = $state(null);

	// Template selection
	let selectedTemplate = $state('balloon-party');

	// Customization fields
	const DEFAULT_HEADING = "You're Invited!";
	let heading = $state(DEFAULT_HEADING);
	const DEFAULT_BODY = 'Join us for a wonderful celebration.';
	const DEFAULT_FOOTER = 'We hope to see you there!';
	let body = $state(DEFAULT_BODY);
	let footer = $state(DEFAULT_FOOTER);
	let primaryColor = $state('#4F46E5');
	let secondaryColor = $state('#EC4899');
	let font = $state('Inter');

	// An illustrated design has its own colours and fonts. The choices for the
	// other templates stay saved, for a host who goes back to one.
	const design = $derived(catalog.find((d) => d.id === selectedTemplate));
	let colorwayName = $state('');
	let cardTitle = $state('');
	// The colours a host chose by hand, by design: they survive a look at another.
	let chosenColors = $state<Record<string, string>>({});
	const colors = $derived(design && colorway(design, colorwayName));

	// Words proposed for the sentence in the gallery. They replace only words
	// that the host did not write: the default ones, or an earlier proposal.
	let proposal = $state<Texts>({});
	let used = $state<Texts>({});
	// The host's own words, from the first replacement until they are put back or
	// given up for good.
	let before = $state<{ heading: string; title: string } | null>(null);

	// For a memorial and the like: no words of ours, and a card without the opening.
	let quiet = $state(false);
	let quietCard = $state(false);
	const untouched = $derived(
		(!heading.trim() || heading === DEFAULT_HEADING || heading === used.heading) && (!cardTitle.trim() || cardTitle === used.title)
	);
	const proposed = $derived(!!(proposal.heading || proposal.title));
	const inUse = $derived(
		(proposal.heading ?? heading) === heading && (proposal.title ?? cardTitle) === cardTitle
	);
	const shown = $derived(quiet && untouched ? { heading: '', title: '' } : proposed && untouched ? { heading: proposal.heading ?? heading, title: proposal.title ?? '' } : { heading, title: cardTitle });

	function useProposal() {
		if (!untouched && !before) before = { heading, title: cardTitle };
		used = { heading: proposal.heading, title: proposal.title };
		if (proposal.heading) heading = proposal.heading;
		cardTitle = proposal.title ?? (untouched ? '' : cardTitle);
	}

	function undoProposal() {
		if (!before) return;
		heading = before.heading;
		cardTitle = before.title;
		before = null;
		used = {};
	}

	function chooseColor(name: string) {
		colorwayName = name;
		if (design) chosenColors[design.id] = name;
	}

	function pick(choice: Choice) {
		selectedTemplate = choice.templateId;
		if (choice.colorway) colorwayName = choice.colorway;
		quietCard = !!choice.quiet;
		if (choice.quiet) {
			// "A wonderful celebration" has no place here.
			if (untouched) [heading, cardTitle] = ['', ''];
			if (body === DEFAULT_BODY) body = '';
			if (footer === DEFAULT_FOOTER) footer = '';
		} else if (choice.colorway && proposed && untouched) useProposal();
		saved = false;
	}

	let previewElement = $state<HTMLElement>();
	const cardDate = $derived.by(() => {
		const e = event as Event | null;
		return e?.eventDate ? formatDateTime(e.eventDate, e.timezone) : '';
	});

	// The bar at the bottom of a phone pushes the feedback button up.
	onMount(() => {
		const root = document.documentElement.style;
		root.setProperty('--bottom-bar', matchMedia('(min-width: 64rem)').matches ? '0px' : '4rem');
		return () => root.removeProperty('--bottom-bar');
	});

	// Background image
	let backgroundImageUrl = $state('');
	let uploading = $state(false);

	const templates = [
		{
			id: 'balloon-party',
			name: 'Balloon Party',
			description: 'Colorful balloons and confetti',
			emoji: '\u{1F388}'
		},
		{
			id: 'confetti',
			name: 'Confetti',
			description: 'Colorful and celebratory',
			emoji: '\u{1F38A}'
		},
		{
			id: 'unicorn-magic',
			name: 'Unicorn Magic',
			description: 'Purple and pink dreamscape',
			emoji: '\u{1F984}'
		},
		{
			id: 'superhero',
			name: 'Superhero',
			description: 'Bold and action-packed',
			emoji: '\u{26A1}'
		},
		{
			id: 'garden-picnic',
			name: 'Garden Picnic',
			description: 'Green and floral',
			emoji: '\u{1F33F}'
		},
		{
			id: 'elegant-affair',
			name: 'Elegant Affair',
			description: 'Refined and sophisticated',
			emoji: '\u{1F48E}'
		},
		{
			id: 'clean-minimal',
			name: 'Clean Minimal',
			description: 'Simple and modern',
			emoji: '\u{25FE}'
		},
		{
			id: 'tropical-vibes',
			name: 'Tropical Vibes',
			description: 'Warm and beachy',
			emoji: '\u{1F334}'
		},
		{
			id: 'vintage-retro',
			name: 'Vintage Retro',
			description: 'Classic sepia tones',
			emoji: '\u{1F4F7}'
		},
		{
			id: 'chalkboard',
			name: 'Chalkboard',
			description: 'Dark and handwritten',
			emoji: '\u{270D}'
		}
	];

	const fontOptions = [
		{ value: 'Inter', label: 'Inter (Modern)' },
		{ value: 'Georgia', label: 'Georgia (Serif)' },
		{ value: 'Courier New', label: 'Courier New (Mono)' },
		{ value: 'Comic Sans MS', label: 'Comic Sans (Fun)' },
		{ value: 'Arial', label: 'Arial (Clean)' }
	];

	// Emojis, confetti and the like. On unless the host turned them off.
	let showDecorations = $state(true);

	// Values this page does not know, saved through the API, are kept.
	let otherCustomData: Record<string, unknown> = $state({});

	// JSON.stringify leaves out undefined values.
	const customDataJSON = $derived(
		JSON.stringify({
			...otherCustomData,
			colorway: colorwayName || undefined,
			title: cardTitle.trim() || undefined,
			quiet: quietCard || undefined,
			backgroundImage: backgroundImageUrl || undefined,
			decorations: showDecorations ? undefined : false
		})
	);

	onMount(async () => {
		try {
			const [eventResult, inviteResult] = await Promise.all([
				api.get<{ data: Event }>(`/events/${eventId}`),
				api.get<{ data: InviteCard }>(`/invite/event/${eventId}`).catch(() => null)
			]);
			event = eventResult.data;

			if (inviteResult) {
				const invite = inviteResult.data;
				selectedTemplate = invite.templateId || 'balloon-party';
				heading = invite.heading ?? heading;
				body = invite.body ?? body;
				footer = invite.footer ?? footer;
				primaryColor = invite.primaryColor || primaryColor;
				secondaryColor = invite.secondaryColor || secondaryColor;
				font = invite.font || font;

				// Load the background image and the decorations switch from customData
				try {
					const cd = typeof invite.customData === 'string'
						? JSON.parse(invite.customData || '{}')
						: invite.customData || {};
					const { backgroundImage, decorations, colorway: savedColorway, title, quiet: savedQuiet, ...others } = cd;
					if (backgroundImage) {
						backgroundImageUrl = backgroundImage;
					}
					showDecorations = decorations !== false;
					if (typeof savedColorway === 'string') {
						colorwayName = savedColorway;
						chosenColors[selectedTemplate] = savedColorway;
					}
					quietCard = savedQuiet === true;
					if (typeof title === 'string') cardTitle = title;
					otherCustomData = others;
				} catch {
					// ignore parse errors
				}
			}
		} catch (err: unknown) {
			const apiErr = err as { message?: string };
			toast.error(apiErr.message || 'Failed to load invite data');
		} finally {
			loading = false;
		}
	});

	async function handleSave() {
		saving = true;
		saved = false;
		try {
			await api.put(`/invite/event/${eventId}`, {
				templateId: selectedTemplate,
				heading,
				body,
				footer,
				primaryColor,
				secondaryColor,
				font,
				customData: customDataJSON
			});
			saved = true;
			toast.success('Invite design saved!');
		} catch (err: unknown) {
			const apiErr = err as { message?: string };
			toast.error(apiErr.message || 'Failed to save invite design');
		} finally {
			saving = false;
		}
	}

	async function printCard() {
		await handleSave();
		if (saved) goto(`/events/${eventId}/invite/print`);
	}

	async function handleImageUpload(e: globalThis.Event & { currentTarget: HTMLInputElement }) {
		const file = (e.currentTarget as HTMLInputElement).files?.[0];
		if (!file) return;

		if (file.size > 2 * 1024 * 1024) {
			toast.error('Image must be under 2MB');
			return;
		}

		uploading = true;
		try {
			const result = await api.upload<{ data: { url: string } }>(`/invite/event/${eventId}/image`, file);
			backgroundImageUrl = result.data.url;
			toast.success('Background image uploaded!');
		} catch (err: unknown) {
			const apiErr = err as { message?: string };
			toast.error(apiErr.message || 'Failed to upload image');
		} finally {
			uploading = false;
		}
	}

	let publishing = $state(false);

	async function publishAndGo(destination: 'share' | 'dashboard') {
		if (event && event.status === 'draft') {
			publishing = true;
			try {
				const result = await api.post<{ data: Event }>(`/events/${eventId}/publish`);
				event = result.data;
				toast.success('Event published!');
			} catch (err: unknown) {
				const apiErr = err as { message?: string };
				toast.error(apiErr.message || 'Failed to publish event');
				publishing = false;
				return;
			}
			publishing = false;
		}
		if (destination === 'share') {
			goto(`/events/${eventId}/share`);
		} else {
			goto(`/events/${eventId}`);
		}
	}

	function removeBackgroundImage() {
		backgroundImageUrl = '';
	}

	function handleDrop(e: DragEvent) {
		e.preventDefault();
		const file = e.dataTransfer?.files?.[0];
		if (!file || !file.type.startsWith('image/')) return;
		// Trigger the same upload flow
		const dt = new DataTransfer();
		dt.items.add(file);
		const input = document.getElementById('bg-image-input') as HTMLInputElement;
		if (input) {
			input.files = dt.files;
			input.dispatchEvent(new window.Event('change', { bubbles: true }));
		}
	}
</script>

<svelte:head>
	<title>Invite Designer -- OpenRSVP</title>
</svelte:head>

<AppShell>
	<div class="mb-6">
		<a href="/events/{eventId}" class="text-sm text-primary hover:text-primary-hover">&larr; Back to event</a>
		<h1 class="mt-2 text-2xl font-bold font-display text-neutral-900">Invite Designer</h1>
		{#if event}
			<p class="text-sm text-neutral-500">{event.title}</p>
		{/if}
	</div>

	{#if loading}
		<div class="flex items-center justify-center py-16">
			<Spinner size="lg" class="text-primary" />
		</div>
	{:else}
		<div class="grid grid-cols-1 gap-8 pb-20 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)] lg:gap-10 lg:pb-0">
			<DesignGallery
				selected={selectedTemplate}
				heading={shown.heading}
				title={shown.title || event?.title || ''}
				date={cardDate}
				place={event?.location || ''}
				classics={templates}
				chosen={chosenColors}
				bind:quiet
				bind:proposal
				onpick={pick}
			/>

			<!-- Live preview -->
			<div class="scroll-mt-4 lg:col-start-2 lg:row-span-2 lg:row-start-1" bind:this={previewElement}>
				<div class="lg:sticky lg:top-8">
					<h2 class="text-lg font-semibold font-display text-neutral-900 mb-4">Preview</h2>
					<InviteCardPreview
						templateId={selectedTemplate}
						{heading}
						{body}
						{footer}
						{primaryColor}
						{secondaryColor}
						{font}
						eventTitle={event?.title || ''}
						eventDate={event?.eventDate || ''}
						eventLocation={event?.location || ''}
						customData={customDataJSON}
						timezone={event?.timezone}
					/>
				</div>
			</div>

			<div class="space-y-6">
				<!-- Customization form -->
				<Card>
					{#snippet header()}
						<h2 class="text-lg font-semibold font-display text-neutral-900">Customize</h2>
					{/snippet}

					<div class="space-y-4">
						{#if design}
							<fieldset>
								<legend class="block text-sm font-medium text-neutral-700">Colors</legend>
								<div class="mt-2 grid grid-cols-2 gap-2">
									{#each design.colorways as option (option.name)}
										<button
											type="button"
											aria-pressed={option === colors}
											onclick={() => chooseColor(option.name)}
											class="flex items-center gap-3 rounded-md border-2 p-2 text-left text-sm text-neutral-900 transition-colors {option === colors
												? 'border-primary'
												: 'border-neutral-200 hover:border-neutral-400'}"
										>
											<span class="flex h-7 w-14 shrink-0 overflow-hidden rounded" aria-hidden="true">
												{#each option.d.slice(0, 5) as color}<span class="flex-1" style="background: {color}"></span>{/each}
											</span>
											{option.name}
										</button>
									{/each}
								</div>
							</fieldset>
						{/if}

						{#if design && proposed && !inUse}
							<div class="rounded-md bg-neutral-100 p-3 text-sm text-neutral-700">
								<p>From your description: {[proposal.heading, proposal.title].filter(Boolean).join(' · ')}</p>
								<button type="button" class="mt-1 font-medium text-neutral-900 underline" onclick={useProposal}>Use these words</button>
							</div>
						{/if}
						{#if design && before}
							<p class="text-sm text-neutral-700">
								Your own words were {[before.heading, before.title].filter(Boolean).map((words) => `“${words}”`).join(' and ')}.
								<button type="button" class="font-medium text-neutral-900 underline" onclick={undoProposal}>Put them back</button>
								or
								<button type="button" class="font-medium text-neutral-900 underline" onclick={() => (before = null)}>forget them</button>
							</p>
						{/if}

						<Input label="Heading" name="heading" bind:value={heading} placeholder={quietCard ? '' : "You're Invited!"} />

						{#if design}
							<Input
								label="Title on the card"
								name="cardTitle"
								bind:value={cardTitle}
								placeholder={event?.title || ''}
								helper="Leave this empty to use the event's own name."
							/>
						{/if}

						<Textarea
							label="Body Text"
							name="body"
							bind:value={body}
							placeholder={quietCard ? '' : 'Join us for a wonderful celebration...'}
							rows={3}
						/>

						<Input label="Footer Text" name="footer" bind:value={footer} placeholder={quietCard ? '' : 'We hope to see you there!'} />

						{#if design && backgroundImageUrl}
							<p class="rounded-md bg-neutral-100 p-3 text-sm text-neutral-700">
								Your photo is not shown with an illustrated design. It stays saved: choose a Classic design to see it.
							</p>
						{/if}

						{#if !design}
							<div class="grid grid-cols-2 gap-4">
								<div class="space-y-1">
									<label for="primaryColor" class="block text-sm font-medium text-neutral-700">Primary Color</label>
									<input
										id="primaryColor"
										type="color"
										bind:value={primaryColor}
										class="h-10 w-full rounded-lg border border-neutral-300 cursor-pointer"
									/>
								</div>
								<div class="space-y-1">
									<label for="secondaryColor" class="block text-sm font-medium text-neutral-700">Secondary Color</label>
									<input
										id="secondaryColor"
										type="color"
										bind:value={secondaryColor}
										class="h-10 w-full rounded-lg border border-neutral-300 cursor-pointer"
									/>
								</div>
							</div>

							<Select label="Font" name="font" bind:value={font} options={fontOptions} />

							<label class="flex items-center gap-3 cursor-pointer">
								<input
									type="checkbox"
									name="showDecorations"
									bind:checked={showDecorations}
									class="rounded border-neutral-300 text-primary focus:ring-primary/40"
								/>
								<span class="text-sm text-neutral-700">Show decorations (emojis, confetti)</span>
							</label>

							<!-- Background Image Upload -->
							<div class="space-y-2">
								<label for="bg-image-input" class="block text-sm font-medium text-neutral-700">Background Image</label>
								{#if backgroundImageUrl}
									<div class="relative rounded-lg border border-neutral-200 overflow-hidden">
										<img src={backgroundImageUrl} alt="Background preview" class="w-full h-24 object-cover" />
										<button
											type="button"
											onclick={removeBackgroundImage}
											class="absolute top-1 right-1 rounded-full bg-surface/90 p-1 text-neutral-500 hover:text-error shadow-sm transition-colors"
											aria-label="Remove background image"
										>
											<svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
												<path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
											</svg>
										</button>
									</div>
								{:else}
									<!-- svelte-ignore a11y_no_static_element_interactions -->
									<div
										class="rounded-lg border-2 border-dashed border-neutral-300 p-4 text-center hover:border-primary-light transition-colors cursor-pointer"
										ondragover={(e) => e.preventDefault()}
										ondrop={handleDrop}
									>
										<input
											id="bg-image-input"
											type="file"
											accept="image/jpeg,image/png,image/webp"
											class="hidden"
											onchange={handleImageUpload}
										/>
										<label for="bg-image-input" class="cursor-pointer">
											{#if uploading}
												<div class="flex items-center justify-center gap-2 text-primary">
													<Spinner size="sm" />
													<span class="text-sm">Uploading...</span>
												</div>
											{:else}
												<svg class="w-8 h-8 mx-auto text-neutral-400 mb-1" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
													<path stroke-linecap="round" stroke-linejoin="round" d="M2.25 15.75l5.159-5.159a2.25 2.25 0 013.182 0l5.159 5.159m-1.5-1.5l1.409-1.409a2.25 2.25 0 013.182 0l2.909 2.909M3.75 21h16.5A2.25 2.25 0 0022.5 18.75V5.25A2.25 2.25 0 0020.25 3H3.75A2.25 2.25 0 001.5 5.25v13.5A2.25 2.25 0 003.75 21z" />
												</svg>
												<p class="text-xs text-neutral-500">Drop an image or click to upload</p>
												<p class="text-xs text-neutral-400 mt-0.5">JPEG, PNG, or WebP (max 2MB)</p>
											{/if}
										</label>
									</div>
								{/if}
							</div>
						{/if}
					</div>
				</Card>

				<Button onclick={handleSave} loading={saving} class="w-full">Save Invite Design</Button>
				{#if design}
					<Button onclick={printCard} variant="outline" class="w-full">Save and print</Button>
				{/if}

				{#if saved}
					<Card class="mt-4">
						<div class="text-center space-y-3">
							<div class="flex items-center justify-center gap-2 text-success">
								<svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
									<path stroke-linecap="round" stroke-linejoin="round" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z" />
								</svg>
								<span class="text-sm font-medium">Design saved</span>
							</div>
							<p class="text-xs text-neutral-500">What would you like to do next?</p>
							<div class="flex flex-col gap-2">
								{#if event && event.status === 'draft'}
									<Button onclick={() => publishAndGo('share')} loading={publishing} variant="primary" size="sm" class="w-full">Publish & Share</Button>
									<Button onclick={() => publishAndGo('dashboard')} variant="outline" size="sm" class="w-full">Publish & View Dashboard</Button>
								{:else}
									<Button href="/events/{eventId}/share" variant="primary" size="sm" class="w-full">Share & Get QR Code</Button>
									<Button href="/events/{eventId}" variant="outline" size="sm" class="w-full">View Event Dashboard</Button>
								{/if}
							</div>
						</div>
					</Card>
				{/if}
			</div>
		</div>

		<!-- On a phone the preview is out of sight while choosing: keep a small one at hand. -->
		<div class="fixed inset-x-0 bottom-0 z-30 border-t border-neutral-200 bg-surface px-4 py-2.5 lg:hidden">
			<div class="mx-auto flex max-w-xl items-center gap-3">
				<button type="button" class="flex min-w-0 flex-1 items-center gap-3 text-left" onclick={() => previewElement?.scrollIntoView({ behavior: 'smooth' })}>
					{#if design && colors}
						<span class="block w-9 shrink-0 overflow-hidden rounded shadow-sm">
							<DesignThumb {design} {colors} {heading} title={cardTitle || event?.title || ''} date={cardDate} place={event?.location || ''} />
						</span>
					{/if}
					<span class="min-w-0">
						<span class="block truncate text-sm font-medium text-neutral-900">{design?.name ?? templates.find((t) => t.id === selectedTemplate)?.name ?? ''}</span>
						<span class="block text-xs text-neutral-600 underline">See the preview</span>
					</span>
				</button>
				<Button onclick={handleSave} loading={saving}>Save</Button>
			</div>
		</div>
	{/if}
</AppShell>
