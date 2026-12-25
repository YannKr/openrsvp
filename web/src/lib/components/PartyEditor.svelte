<script lang="ts">
	import { tick } from 'svelte';
	import type { EventQuestion } from '#lib/types/index.js';
	import { maxPartySize, newMember, partyLabel, questionsFor, type PartyMember } from '#lib/utils/party.js';
	import QuestionRenderer from '#lib/components/questions/QuestionRenderer.svelte';

	interface Props {
		/** The guest who replies comes first. */
		members: PartyMember[];
		guestName: string;
		/** The diet note and the answers of the first person are those of the RSVP. */
		dietaryNotes: string;
		answers?: Record<string, string>;
		/** The questions that are asked for each person. */
		questions?: EventQuestion[];
		countChildren: boolean;
		/** The host edits the party of a guest. */
		host?: boolean;
		idPrefix: string;
		/** Turned off by a page that checks the lengths itself: a field with a limit cuts what is pasted. */
		limited?: boolean;
	}

	let {
		members = $bindable(),
		guestName,
		dietaryNotes = $bindable(),
		answers = $bindable({}),
		questions = [],
		countChildren,
		host = false,
		idPrefix,
		limited = true
	}: Props = $props();

	// Another name in the first place is somebody who comes instead of the guest.
	// svelte-ignore state_referenced_locally
	let somebodyElse = $state(members[0].name !== '');

	const children = $derived(members.filter((m) => m.child).length);
	const summary = $derived(
		countChildren
			? partyLabel(members.length - children, children)
			: `${members.length} ${members.length === 1 ? 'person' : 'people'}`
	);

	let root: HTMLElement;

	async function add(child: boolean) {
		const member = newMember({ child });
		members = [...members, member];
		await tick();
		document.getElementById(`${idPrefix}-name-${member.key}`)?.focus();
	}

	async function remove(member: PartyMember) {
		members = members.filter((m) => m !== member);
		await tick();
		root.querySelector<HTMLElement>('[data-add]')?.focus();
	}

	async function setSomebodyElse(value: boolean) {
		somebodyElse = value;
		members[0].name = '';
		await tick();
		document.getElementById(`${idPrefix}-${value ? 'name' : 'instead'}-${members[0].key}`)?.focus();
	}

	const inputClass =
		'w-full rounded-md border border-neutral-300 px-3 py-2.5 text-neutral-900 placeholder:text-neutral-400 focus:outline-none focus:ring-2 focus:ring-primary/40 focus:border-primary transition-colors';
	const linkClass = 'text-sm text-primary hover:text-primary-hover underline underline-offset-2 transition-colors py-1';
</script>

<fieldset bind:this={root} class="min-w-0">
	<legend class="block text-sm font-medium text-neutral-700 mb-1.5">Who is coming?</legend>
	<ul class="space-y-3">
		{#each members as member, i (member.key)}
			{@const self = i === 0 && !somebodyElse}
			{@const title = self ? guestName.trim() || (host ? 'Guest' : 'You') : member.name.trim() || `Guest ${i + 1}`}
			<li class="rounded-lg border border-neutral-200 p-3 space-y-3 {host ? 'sm:flex sm:flex-wrap sm:items-center sm:gap-3 sm:space-y-0' : 'sm:p-4'}">
				<div class="flex items-start gap-2 {host ? 'sm:flex-1 sm:min-w-52' : ''}">
					{#if self}
						<p class="flex-1 min-w-0 py-2 text-sm font-medium text-neutral-900 break-words">
							{title}{#if !host && guestName.trim()}<span class="font-normal text-neutral-500">&nbsp;(you)</span>{/if}
						</p>
					{:else}
						<div class="flex-1 min-w-0">
							<label for="{idPrefix}-name-{member.key}" class="sr-only">Name of guest {i + 1}</label>
							<input
								id="{idPrefix}-name-{member.key}"
								type="text"
								maxlength={limited ? 200 : undefined}
								autocomplete="off"
								bind:value={member.name}
								placeholder={i === 0 ? 'Who comes instead?' : 'Name, if you know it'}
								class={inputClass}
							/>
						</div>
					{/if}
					{#if i > 0}
						<button
							type="button"
							onclick={() => remove(member)}
							aria-label="Remove {title}"
							class="flex-shrink-0 inline-flex h-11 w-11 items-center justify-center rounded-md text-neutral-500 hover:text-error hover:bg-neutral-100 focus:outline-none focus:ring-2 focus:ring-primary/40 transition-colors"
						>
							<svg class="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true">
								<path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
							</svg>
						</button>
					{/if}
				</div>

				{#if countChildren}
					<div class="flex gap-2 {host ? 'sm:w-40' : ''}" role="radiogroup" aria-label="{title}: adult or child">
						{#each [false, true] as child}
							<label
								class="flex-1 cursor-pointer rounded-md border px-3 py-2 text-center text-sm font-medium transition-colors focus-within:ring-2 focus-within:ring-primary/40 {member.child === child
									? 'border-primary bg-primary-lighter text-primary'
									: 'border-neutral-300 text-neutral-600 hover:bg-neutral-50'}"
							>
								<input type="radio" name="{idPrefix}-child-{member.key}" value={child} bind:group={member.child} class="sr-only" />
								{child ? 'Child' : 'Adult'}
							</label>
						{/each}
					</div>
				{/if}

				<div class={host ? 'sm:flex-1 sm:min-w-52' : ''}>
					<label for="{idPrefix}-diet-{member.key}" class="sr-only">Diet or allergies of {title}</label>
					{#if i === 0}
						<input id="{idPrefix}-diet-{member.key}" type="text" maxlength={limited ? 500 : undefined} bind:value={dietaryNotes} placeholder="Diet or allergies (optional)" class={inputClass} />
					{:else}
						<input id="{idPrefix}-diet-{member.key}" type="text" maxlength={limited ? 500 : undefined} bind:value={member.dietaryNotes} placeholder="Diet or allergies (optional)" class={inputClass} />
					{/if}
				</div>

				{#if questions.length > 0}
					{#if i === 0}
						<QuestionRenderer {questions} bind:answers idPrefix="{idPrefix}-{member.key}" />
					{:else}
						<QuestionRenderer questions={questionsFor(member, questions)} bind:answers={member.answers} idPrefix="{idPrefix}-{member.key}" />
					{/if}
				{/if}

				{#if i === 0}
					<button type="button" id="{idPrefix}-instead-{member.key}" onclick={() => setSomebodyElse(!somebodyElse)} class="{linkClass} {host ? 'sm:w-full sm:text-left' : ''}">
						{#if somebodyElse}
							{host ? `${guestName.trim() || 'The guest'} is coming` : 'I am coming myself'}
						{:else}
							{host ? 'Somebody else comes instead' : 'Somebody else is coming instead of me'}
						{/if}
					</button>
				{/if}
			</li>
		{/each}
	</ul>

	{#if members.length < maxPartySize}
		<div class="mt-3 flex flex-wrap gap-2">
			{#each countChildren ? [false, true] : [false] as child}
				<button
					type="button"
					data-add
					onclick={() => add(child)}
					class="flex-1 rounded-md border border-dashed border-neutral-300 px-3 py-2.5 text-sm font-medium text-primary hover:border-primary hover:bg-primary-lighter focus:outline-none focus:ring-2 focus:ring-primary/40 transition-colors"
				>
					+ {!countChildren ? 'Add a guest' : child ? 'Add a child' : 'Add an adult'}
				</button>
			{/each}
		</div>
	{/if}
	<p class="mt-1.5 text-xs text-neutral-500" aria-live="polite">{summary}</p>
</fieldset>
