import { writable } from 'svelte/store';
import { api } from '#lib/api/client.js';

export const smsEnabled = writable(false);

let loaded = false;

export async function loadAppConfig() {
	if (loaded) return;
	try {
		const result = await api.get<{ data: { smsEnabled: boolean } }>('/config');
		smsEnabled.set(result.data.smsEnabled);
		loaded = true;
	} catch {
		smsEnabled.set(false);
	}
}

// The BASE_URL of the server. Only admins can read it, so it stays empty for
// everybody else.
export const baseUrl = writable('');

let baseUrlLoaded = false;

export async function loadBaseUrl() {
	if (baseUrlLoaded) return;
	baseUrlLoaded = true;
	try {
		const result = await api.get<{ data: { baseUrl?: string } }>('/setup/config');
		baseUrl.set(result.data.baseUrl ?? '');
	} catch {
		// Without it there is nothing to compare.
	}
}
