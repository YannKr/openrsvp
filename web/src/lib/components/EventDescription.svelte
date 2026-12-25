<script lang="ts">
	import { linkify } from '#lib/utils/linkify.js';

	interface Props {
		text?: string;
		class?: string;
	}

	let { text = '', class: className = '' }: Props = $props();

	// A long description would push the RSVP form far down the page, so it
	// starts folded.
	const MAX_CHARS = 600;
	const MAX_LINES = 12;

	const full = $derived(text.replace(/\r\n?/g, '\n').trim());
	const short = $derived.by(() => {
		const lines = full.split('\n').slice(0, MAX_LINES).join('\n');
		// Cut after a whole word, which also keeps links whole.
		const cut = lines.length <= MAX_CHARS ? lines : lines.slice(0, MAX_CHARS) + (/^\S*/.exec(lines.slice(MAX_CHARS)) ?? [''])[0];
		// Not worth a button for the last few words.
		return full.length - cut.length > 100 || full.split('\n').length > MAX_LINES + 3 ? cut.trimEnd() : full;
	});
	let expanded = $state(false);
</script>

{#if full}
	<section class={className} aria-labelledby="event-description-title">
		<div class="bg-surface rounded-xl shadow border border-neutral-200 p-5">
			<h2 id="event-description-title" class="font-display text-base font-semibold text-neutral-900 mb-2">About this event</h2>
			<!-- noreferrer: this page's address can be a guest's personal link. -->
			<p dir="auto" class="text-sm leading-relaxed text-neutral-700 whitespace-pre-wrap wrap-anywhere"
				>{#each linkify(expanded ? full : short) as part}{#if part.href}<a
							href={part.href}
							target="_blank"
							rel="noopener noreferrer nofollow ugc"
							class="text-secondary underline hover:text-secondary-hover">{part.text}</a
						>{:else}{part.text}{/if}{/each}{#if !expanded && short !== full}…{/if}</p
			>
			{#if short !== full}
				<button
					type="button"
					class="mt-2 text-sm font-medium text-secondary underline hover:text-secondary-hover"
					aria-expanded={expanded}
					onclick={() => (expanded = !expanded)}
				>
					{expanded ? 'Show less' : 'Show more'}
				</button>
			{/if}
		</div>
	</section>
{/if}
