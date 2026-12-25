<script lang="ts">
	// What a guest sees until an illustrated card is here: a sheet of its size
	// with the words. Nobody has to wait for paint to learn where the party is.
	let { title, date, place }: { title: string; date: string; place: string } = $props();
</script>

<div class="room">
	<p class="title" dir="auto">{title}</p>
	{#if date}<p>{date}</p>{/if}
	{#if place}<p dir="auto">{place}</p>{/if}
</div>

<style>
	.room {
		box-sizing: border-box;
		width: 100%;
		max-width: 32rem;
		aspect-ratio: 5 / 7;
		margin: 0 auto;
		padding: 2rem;
		display: flex;
		flex-direction: column;
		justify-content: center;
		gap: 0.25rem;
		overflow: hidden;
		border-radius: 0.5rem;
		background: #ffffff;
		color: #44403c;
		text-align: center;
		overflow-wrap: anywhere;
	}
	p {
		margin: 0;
	}
	.title {
		font-size: 1.5rem;
		font-weight: 700;
	}
</style>
