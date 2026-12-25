import { toast } from '#lib/stores/toast.js';
import type { MovedTasks } from '#lib/types/index.js';

/** Tells the host that the times on the sign-up lists went along with the event. */
export function sayMoved(tasks?: MovedTasks) {
	if (!tasks) return;
	const { minutes, moved, check } = tasks;
	const [hours, rest] = [Math.trunc(Math.abs(minutes) / 60), Math.abs(minutes) % 60];
	const by = [hours && `${hours} ${hours === 1 ? 'hour' : 'hours'}`, rest && `${rest} minutes`].filter(Boolean).join(' ');
	if (moved) toast.info(`The times on your sign-up lists moved ${by} ${minutes > 0 ? 'later' : 'earlier'} too.`, 10_000);
	// This stays until the host closes it.
	if (check) toast.warning(`Please check your sign-up lists. This time did not move along, because it would be on another day: ${check.join(', ')}.`, 0);
}
