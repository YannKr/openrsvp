<script lang="ts">
	import type { Snippet } from 'svelte';

	// The frame of the host's pages. The one of the app shows an address, a
	// warning and a menu that come from the server, which a dishonest one could
	// use to ask for the passphrase.
	let { children }: { children: Snippet } = $props();
</script>

<div class="min-h-screen bg-neutral-50">
	<nav class="border-b border-neutral-200">
		<div class="mx-auto flex h-16 max-w-7xl items-center justify-between px-4 sm:px-6 lg:px-8">
			<a href="/" class="font-display text-xl font-bold text-primary">OpenRSVP</a>
			<a href="/events" class="rounded-md px-3 py-2 text-sm font-medium text-neutral-600 hover:bg-neutral-100 hover:text-neutral-900">My events</a>
		</div>
	</nav>
	<main class="mx-auto max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
		{@render children()}
	</main>
</div>
