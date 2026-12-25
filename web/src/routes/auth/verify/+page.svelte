<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '#lib/api/client.js';
	import { currentUser } from '#lib/stores/auth.js';
	import { toast } from '#lib/stores/toast.js';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import type { Organizer } from '#lib/types/index.js';
	import { onMount } from 'svelte';

	let verifying = $state(true);
	let error = $state('');
	let title = $state('Verification failed');

	onMount(async () => {
		const token = page.url.searchParams.get('token');

		if (!token) {
			error = 'No verification token found. Please request a new magic link.';
			verifying = false;
			return;
		}

		// Strip the raw token from the URL/history before doing anything else,
		// so it does not linger in browser history.
		window.history.replaceState(window.history.state, '', '/auth/verify');

		try {
			const result = await api.post<{ organizer: Organizer }>('/auth/verify', { token });
			// Make sure that the browser kept the session cookie. Without it, every
			// page after this one fails with no explanation.
			let user = result.organizer;
			try {
				user = await api.get<Organizer>('/auth/me');
			} catch (err: unknown) {
				if ((err as { status?: number }).status === 401) {
					title = 'You are not signed in';
					error =
						window.location.protocol === 'http:'
							? 'Your browser did not keep the sign-in, because this page was opened over http:// and not over https://. Some browsers, such as Safari, do that even on localhost. Open this site at its https:// address and ask for a new link.'
							: 'Your browser did not keep the sign-in cookie. Allow cookies for this site and ask for a new link.';
					verifying = false;
					return;
				}
				// Any other problem says nothing about the cookie.
			}
			$currentUser = user;
			toast.success('Successfully signed in!');
			goto('/events');
		} catch (err: unknown) {
			const apiErr = err as { message?: string };
			error = apiErr.message || 'Verification failed. The link may have expired.';
			verifying = false;
		}
	});
</script>

<svelte:head>
	<title>Verify -- OpenRSVP</title>
</svelte:head>

<div class="min-h-screen flex items-center justify-center px-4">
	<div class="w-full max-w-md text-center">
		<a href="/" class="text-2xl font-bold text-primary">OpenRSVP</a>

		{#if verifying}
			<h1 class="font-display mt-4 text-2xl font-semibold text-neutral-900">Verifying your login</h1>
			<div class="mt-6 flex flex-col items-center">
				<Spinner size="md" class="text-primary" />
				<p class="mt-4 text-neutral-600">Please wait while we verify your magic link...</p>
			</div>
		{:else if error}
			<div class="mt-6">
				<div
					class="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-error-light mb-4"
				>
					<svg class="h-6 w-6 text-error" fill="none" viewBox="0 0 24 24" stroke="currentColor">
						<path
							stroke-linecap="round"
							stroke-linejoin="round"
							stroke-width="2"
							d="M6 18L18 6M6 6l12 12"
						/>
					</svg>
				</div>
				<h2 class="font-display text-lg font-semibold text-neutral-900 mb-2">{title}</h2>
				<p class="text-sm text-neutral-600 mb-6">{error}</p>
				<Button href="/auth/login">Try again</Button>
			</div>
		{/if}
	</div>
</div>
