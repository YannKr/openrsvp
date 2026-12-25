<script lang="ts">
	import { formatDateTime } from '#lib/utils/dates.js';
	import CardNote from './CardNote.svelte';
	import CardRoom from './CardRoom.svelte';
	import ClassicCard, { isClassic } from './ClassicCard.svelte';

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
		/** Plays the opening once for this key, on an illustrated card. */
		opening?: string;
	}

	let props: Props = $props();

	// Only cards with an illustration download the code for it.
	const illustrated = $derived(!isClassic(props.templateId));
	let unknown = $state('');

	const title = $derived.by(() => {
		try {
			const own: unknown = JSON.parse(props.customData || '{}')?.title;
			if (typeof own === 'string' && own.trim()) return own.trim();
		} catch {
			// The event's own name, then.
		}
		return props.eventTitle;
	});
	const date = $derived(Number.isNaN(Date.parse(props.eventDate)) ? '' : formatDateTime(props.eventDate, props.timezone));
</script>

{#if illustrated && unknown !== props.templateId}
	{#await import('./DesignCard.svelte')}
		<!-- The words are here already: do not make anybody wait for the paint. -->
		<CardRoom {title} {date} place={props.eventLocation} />
		<div class="note"><CardNote body={props.body} footer={props.footer} heading={props.heading} {title} {date} place={props.eventLocation} /></div>
	{:then { default: DesignCard }}
		<DesignCard {...props} onunknown={(id) => (unknown = id)} />
	{:catch}
		<ClassicCard {...props} />
	{/await}
{:else}
	<ClassicCard {...props} />
{/if}

<style>
	.note {
		width: 100%;
		max-width: 32rem;
		margin: 0 auto;
	}
</style>
