<script lang="ts">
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
</script>

{#if illustrated && unknown !== props.templateId}
	{#await import('./DesignCard.svelte')}
		<div class="room"></div>
	{:then { default: DesignCard }}
		<DesignCard {...props} onunknown={(id) => (unknown = id)} />
	{:catch}
		<ClassicCard {...props} />
	{/await}
{:else}
	<ClassicCard {...props} />
{/if}

<style>
	/* The room the card will take, so that nothing below it jumps. */
	.room {
		width: 100%;
		max-width: 32rem;
		margin: 0 auto;
		aspect-ratio: 5 / 7;
	}
</style>
