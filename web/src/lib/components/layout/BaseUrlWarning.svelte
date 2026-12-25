<script lang="ts">
	import { isAdmin } from '#lib/stores/auth.js';
	import { baseUrl, loadBaseUrl } from '#lib/stores/config.js';

	// Links in emails and previews start with BASE_URL. If it is wrong, guests
	// cannot open them, and nobody notices until they complain. Several
	// addresses can be right, for example one at home and one on the internet,
	// so the admin can hide this for the address in use.
	const HIDE_KEY = 'openrsvp-base-url-ok';
	const here = window.location.origin;

	let hiddenFor = $state(readHidden());

	$effect(() => {
		if ($isAdmin) loadBaseUrl();
	});

	let expected = $derived(originOf($baseUrl));
	let show = $derived(
		$isAdmin && $baseUrl !== '' && expected !== here && hiddenFor !== `${$baseUrl} ${here}`
	);
	let onlyThisComputer = $derived(/^https?:\/\/(localhost|127\.0\.0\.1)(:|$)/.test(expected));

	function originOf(url: string): string {
		try {
			return new URL(url).origin;
		} catch {
			return url;
		}
	}

	function readHidden(): string {
		try {
			return localStorage.getItem(HIDE_KEY) ?? '';
		} catch {
			return '';
		}
	}

	function hide() {
		hiddenFor = `${$baseUrl} ${here}`;
		try {
			localStorage.setItem(HIDE_KEY, hiddenFor);
		} catch {
			// Hidden until the next page load.
		}
	}
</script>

{#if show}
	<div class="border-b border-warning bg-warning-light" role="status">
		<div
			class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-3 flex flex-col sm:flex-row sm:items-center gap-3 text-sm text-neutral-900"
		>
			<p class="flex-1 min-w-0 break-words">
				Links in emails start with <strong>{$baseUrl}</strong>{#if onlyThisComputer}, which only works
					on the server itself{/if}. You opened <strong>{here}</strong>. If your guests should use that
				address, change the setting <code class="font-mono">BASE_URL</code> to
				<code class="font-mono break-all">{here}</code> where you installed OpenRSVP, and restart it.
			</p>
			<button
				type="button"
				class="self-start sm:self-auto shrink-0 rounded-md border border-neutral-300 bg-surface px-3 py-1.5 text-sm font-medium text-neutral-900 hover:bg-neutral-50"
				onclick={hide}
			>
				The setting is right
			</button>
		</div>
	</div>
{/if}
