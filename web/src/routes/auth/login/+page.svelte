<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { currentUser } from '#lib/stores/auth.js';
	import type { ApiResponse, Organizer } from '#lib/types/index.js';
	import { api } from '#lib/api/client.js';
	import { toast } from '#lib/stores/toast.js';
	import { isValidEmail } from '#lib/utils/validation.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';

	let email = $state('');
	let loading = $state(false);
	let sent = $state('');
	let failed = $state('');
	let emailError = $state('');
	let operatorHelp = $state(false);

	// An instance without an owner waits for the person with the setup code. The
	// form for it comes first until somebody uses the instance. After that most
	// visitors want the email form, and a link leads to the other one.
	let hasNoOwner = $state(false);
	let setup = $state(false);
	let code = $state('');
	let codeError = $state('');

	onMount(async () => {
		try {
			const { data } =
				await api.get<ApiResponse<{ needsCode: boolean; inUse: boolean }>>('/auth/setup');
			hasNoOwner = data.needsCode;
			setup = data.needsCode && !data.inUse;
		} catch {
			// The email form still works.
		}
	});

	async function handleSetup(e: SubmitEvent) {
		e.preventDefault();
		codeError = '';
		emailError = '';
		if (!isValidEmail(email)) {
			emailError = 'Please enter a valid email address';
			return;
		}
		loading = true;
		try {
			const result = await api.post<{ organizer: Organizer }>('/auth/setup', { code, email });
			$currentUser = result.organizer;
			goto(result.organizer.isAdmin ? '/setup' : '/events');
		} catch (err: unknown) {
			const apiErr = err as { error?: string; message?: string };
			if (apiErr.error === 'setup_closed') setup = hasNoOwner = false;
			if (['invalid_email', 'account_exists'].includes(apiErr.error ?? '')) emailError = apiErr.message ?? '';
			else if (setup) codeError = apiErr.message || 'This did not work. Please try again.';
			else toast.error(apiErr.message ?? '');
		} finally {
			loading = false;
		}
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		emailError = '';

		if (!email.trim()) {
			emailError = 'Email is required';
			return;
		}

		if (!isValidEmail(email)) {
			emailError = 'Please enter a valid email address';
			return;
		}

		loading = true;
		try {
			const result = await api.post<{ message: string }>('/auth/magic-link', { email });
			sent = result.message;
		} catch (err: unknown) {
			const apiErr = err as { error?: string; message?: string };
			// These need more time to read than a toast gives.
			if (apiErr.message && ['email_not_sent', 'email_refused'].includes(apiErr.error ?? '')) {
				failed = apiErr.message;
				operatorHelp = apiErr.error === 'email_not_sent';
				return;
			}
			toast.error(apiErr.message || 'Failed to send magic link. Please try again.');
		} finally {
			loading = false;
		}
	}
</script>

<svelte:head>
	<title>Sign In -- OpenRSVP</title>
</svelte:head>

<div class="min-h-screen flex items-center justify-center px-4">
	<div class="w-full max-w-md">
		<div class="text-center mb-8">
			<a href="/" class="text-2xl font-bold text-primary">OpenRSVP</a>
			<h1 class="font-display mt-4 text-2xl font-semibold text-neutral-900">
				{setup ? 'Welcome! Let’s set up your site' : 'Sign in to your account'}
			</h1>
			<p class="mt-2 text-neutral-600">
				{setup ? 'Whoever has the setup code becomes the admin' : 'Enter your email to receive a magic link'}
			</p>
		</div>

		<div class="bg-surface rounded-lg shadow-sm border border-neutral-200 p-8">
			{#if setup}
				<form onsubmit={handleSetup} class="space-y-6">
					<Input
						label="Setup code"
						name="code"
						bind:value={code}
						placeholder="ABCDE-12345"
						error={codeError}
						helper="Your app store shows it, or the log of OpenRSVP does. In Docker: docker logs openrsvp"
						required
					/>
					<Input
						label="Your email address"
						name="email"
						type="email"
						bind:value={email}
						placeholder="you@example.com"
						error={emailError}
						helper={$currentUser
							? `You are signed in as ${$currentUser.email}. Is that you? Then enter that address to keep this account. If not, enter your own.`
							: 'This becomes your account.'}
						required
					/>
					<Button type="submit" {loading} class="w-full">Start</Button>
				</form>

				<div class="mt-6 text-center">
					<button
						type="button"
						class="text-sm text-primary hover:text-primary-hover"
						onclick={() => (setup = false)}
					>
						Sign in with an email link instead
					</button>
				</div>
			{:else if sent}
				<!-- Success state -->
				<div class="text-center">
					<div
						class="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-success-light mb-4"
					>
						<svg
							class="h-6 w-6 text-success"
							fill="none"
							viewBox="0 0 24 24"
							stroke="currentColor"
						>
							<path
								stroke-linecap="round"
								stroke-linejoin="round"
								stroke-width="2"
								d="M3 8l7.89 5.26a2 2 0 002.22 0L21 8M5 19h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z"
							/>
						</svg>
					</div>
					<h2 class="text-lg font-semibold text-neutral-900 mb-2">Check your email</h2>
					<p class="text-sm text-neutral-600 mb-4">
						<strong class="break-all">{email}</strong><br />
						{sent}
					</p>
					<p class="text-xs text-neutral-500 mb-6">
						Did not receive the email? Check your spam folder or try again.
					</p>
					<Button
						variant="outline"
						onclick={() => {
							sent = '';
							email = '';
						}}
					>
						Try a different email
					</Button>
				</div>
			{:else if failed}
				<!-- The email did not go out: nothing to wait for -->
				<div class="text-center" role="alert">
					<div
						class="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-error-light mb-4"
					>
						<svg class="h-6 w-6 text-error" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path
								stroke-linecap="round"
								stroke-linejoin="round"
								stroke-width="2"
								d="M12 9v4m0 4h.01M10.3 3.9L1.8 18a2 2 0 001.7 3h17a2 2 0 001.7-3L13.7 3.9a2 2 0 00-3.4 0z"
							/>
						</svg>
					</div>
					<h2 class="text-lg font-semibold text-neutral-900 mb-2">No email was sent</h2>
					<p class="text-sm text-neutral-600 mb-4">
						<strong class="break-all">{email}</strong><br />
						{failed}
					</p>
					{#if operatorHelp}
						<p class="text-sm text-neutral-600 mb-6">
							Do you run this site? The server log says what is wrong and how to sign in without
							email.
						</p>
					{/if}
					<Button variant="outline" onclick={() => (failed = '')}>Try again</Button>
				</div>
			{:else}
				<!-- Login form -->
				<form onsubmit={handleSubmit} class="space-y-6">
					<Input
						label="Email address"
						name="email"
						type="email"
						bind:value={email}
						placeholder="you@example.com"
						error={emailError}
						required
					/>

					<Button type="submit" {loading} class="w-full">
						{loading ? 'Sending...' : 'Send Magic Link'}
					</Button>
				</form>

				<div class="mt-6 text-center">
					{#if hasNoOwner}
						<button
							type="button"
							class="mb-3 text-sm text-primary hover:text-primary-hover"
							onclick={() => (setup = true)}
						>
							Is this your site? Enter the setup code
						</button><br />
					{/if}
					<a href="/" class="text-sm text-primary hover:text-primary-hover">
						Back to home
					</a>
				</div>
			{/if}
		</div>
	</div>
</div>
