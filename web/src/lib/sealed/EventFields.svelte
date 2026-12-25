<script lang="ts" module>
	import type { Details } from './protocol.js';
	import { datetimeLocalToUTC, utcToDatetimeLocal } from '#lib/utils/dates.js';

	/** The form of a sealed event. Dates are as in the inputs, in the event's time zone. */
	export interface EventForm {
		title: string;
		eventDate: string;
		endDate: string;
		timezone: string;
		rsvpDeadline: string;
		location: string;
		description: string;
		retentionDays: string;
	}

	export function emptyForm(): EventForm {
		// From the browser: the time zone of the account comes from the server, and
		// the host signs this form.
		const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
		return { title: '', eventDate: '', endDate: '', timezone, rsvpDeadline: '', location: '', description: '', retentionDays: '30' };
	}

	const toUTC = (value: string, timezone: string) => (value ? datetimeLocalToUTC(value, timezone) : '');

	export function toDetails(form: EventForm, rev: number, cancelled: boolean): Details {
		return {
			rev,
			title: form.title.trim(),
			eventDate: toUTC(form.eventDate, form.timezone),
			endDate: toUTC(form.endDate, form.timezone),
			timezone: form.timezone,
			rsvpDeadline: toUTC(form.rsvpDeadline, form.timezone),
			location: form.location.trim(),
			description: form.description.trim(),
			retentionDays: Number(form.retentionDays),
			cancelled
		};
	}

	export function toForm(details: Details): EventForm {
		const local = (value: string) => (value ? utcToDatetimeLocal(value, details.timezone) : '');
		return {
			title: details.title,
			eventDate: local(details.eventDate),
			endDate: local(details.endDate),
			timezone: details.timezone,
			rsvpDeadline: local(details.rsvpDeadline),
			location: details.location,
			description: details.description,
			retentionDays: String(details.retentionDays)
		};
	}

	/** The part of an event that the server can read, taken from what the host signs. */
	export function toPublic(details: Details, locked: string) {
		return {
			title: details.title,
			eventDate: details.eventDate,
			timezone: details.timezone,
			rsvpDeadline: details.rsvpDeadline || undefined,
			retentionDays: details.retentionDays,
			cancelled: details.cancelled,
			details: locked,
			rev: details.rev
		};
	}

	export function formErrors(form: EventForm): Record<string, string> {
		const errors: Record<string, string> = {};
		if (!form.title.trim()) errors.title = 'Title is required';
		// The server counts bytes.
		else if (new TextEncoder().encode(form.title.trim()).length > 200) errors.title = 'Please choose a shorter title';
		if (!form.eventDate) errors.eventDate = 'Event date is required';
		if (!form.timezone) errors.timezone = 'Timezone is required';
		if (form.endDate && form.endDate < form.eventDate) errors.endDate = 'The end must be after the start';
		if (form.rsvpDeadline && form.rsvpDeadline > form.eventDate) errors.rsvpDeadline = 'The deadline must be before the event';
		if (form.location.length > 500) errors.location = 'Please use at most 500 characters';
		if (form.description.length > 5000) errors.description = 'Please use at most 5000 characters';
		const days = Number(form.retentionDays);
		if (!Number.isInteger(days) || days < 1 || days > 365) errors.retentionDays = 'Please enter 1 to 365 days';
		else if (form.eventDate && form.timezone && Date.parse(toUTC(form.eventDate, form.timezone)) + days * 86_400_000 < Date.now()) {
			errors.retentionDays = 'With this date, the event and all answers would be deleted at once';
		}
		return errors;
	}
</script>

<script lang="ts">
	import Input from '#lib/components/ui/Input.svelte';
	import Textarea from '#lib/components/ui/Textarea.svelte';
	import DateTimePicker from '#lib/components/ui/DateTimePicker.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import { getTimezoneOptions } from '#lib/utils/timezones.js';

	interface Props {
		form: EventForm;
		errors: Record<string, string>;
	}

	let { form = $bindable(), errors }: Props = $props();

	// svelte-ignore state_referenced_locally
	const timezones = getTimezoneOptions(form.timezone);
</script>

<div class="space-y-6">
	<fieldset class="space-y-6">
		<legend class="mb-4 text-sm font-semibold text-neutral-900">Readable for this server</legend>
		<Input
			label="Event Title"
			name="title"
			bind:value={form.title}
			error={errors.title}
			helper="Choose one that gives nothing away, such as “Saturday at ours”."
			required
		/>
		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<DateTimePicker label="Event Date" name="eventDate" bind:value={form.eventDate} error={errors.eventDate} required />
			<DateTimePicker
				label="RSVP Deadline (optional)"
				name="rsvpDeadline"
				bind:value={form.rsvpDeadline}
				max={form.eventDate || undefined}
				error={errors.rsvpDeadline}
				helper="After this, the server takes no new or changed answers."
			/>
		</div>
		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Select label="Timezone" name="timezone" bind:value={form.timezone} options={timezones} error={errors.timezone} required />
			<Input
				label="Delete everything after (days)"
				name="retentionDays"
				type="number"
				bind:value={form.retentionDays}
				error={errors.retentionDays}
				helper="Counted from the event. You get no email before it."
			/>
		</div>
	</fieldset>
	<fieldset class="space-y-6 border-t border-neutral-200 pt-6">
		<legend class="float-left mb-4 w-full text-sm font-semibold text-neutral-900">Locked: only for you and those with the link</legend>
		<div class="clear-both">
			<Input label="Location" name="location" bind:value={form.location} error={errors.location} placeholder="123 Main St, New York, NY" />
		</div>
		<DateTimePicker label="End Date (optional)" name="endDate" bind:value={form.endDate} min={form.eventDate || undefined} error={errors.endDate} />
		<Textarea
			label="Description"
			name="description"
			bind:value={form.description}
			error={errors.description}
			placeholder="Tell your guests what the event is about..."
			rows={5}
		/>
	</fieldset>
</div>
