<script lang="ts">
	import type { Snippet } from 'svelte';
	import Navbar from './Navbar.svelte';
	import BaseUrlWarning from './BaseUrlWarning.svelte';
	import FeedbackModal from './FeedbackModal.svelte';
	import { currentUser } from '#lib/stores/auth.js';

	interface Props {
		children: Snippet;
	}

	let { children }: Props = $props();
</script>

<div class="min-h-screen bg-neutral-50">
	<Navbar />
	<BaseUrlWarning />
	<main class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-8">
		{@render children()}
	</main>
	{#if $currentUser}
		<FeedbackModal />
	{/if}
</div>
