import type { ApiError } from '#lib/types/index.js';

const BASE_URL = '/api/v1';
const CSRF_COOKIE = 'csrf_token';
const CSRF_HEADER = 'X-CSRF-Token';

/** Read a cookie value by name. Returns empty string if not found. */
function getCookie(name: string): string {
	if (typeof document === 'undefined') return '';
	const match = document.cookie.match(new RegExp('(?:^|;\\s*)' + name + '=([^;]*)'));
	return match ? decodeURIComponent(match[1]) : '';
}

/** Methods that mutate state and require CSRF protection. */
const MUTATION_METHODS = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);

class ApiClient {
	async request<T>(path: string, options: RequestInit = {}): Promise<T> {
		const url = `${BASE_URL}${path}`;
		const method = (options.method || 'GET').toUpperCase();
		const headers: Record<string, string> = {
			'Content-Type': 'application/json',
			...((options.headers as Record<string, string>) || {})
		};

		if (MUTATION_METHODS.has(method)) {
			const csrfToken = getCookie(CSRF_COOKIE);
			if (csrfToken) {
				headers[CSRF_HEADER] = csrfToken;
			}
		}

		const response = await fetch(url, {
			...options,
			credentials: 'include',
			headers
		});

		if (!response.ok) {
			if (response.status === 429) {
				const retryAfter = response.headers.get('Retry-After');
				const error: ApiError = {
					error: 'rate_limited',
					message: retryAfter
						? `Too many requests. Please wait ${retryAfter} seconds and try again.`
						: 'Too many requests. Please wait a moment and try again.',
					status: 429
				};
				throw error;
			}
			const error: ApiError = await response.json().catch(() => ({
				error: 'unknown',
				message: response.statusText,
				status: response.status
			}));
			// The server's JSON does not repeat the status, and callers ask for it.
			throw { ...error, status: response.status };
		}

		if (response.status === 204) {
			return undefined as T;
		}

		return response.json();
	}

	get<T>(path: string) {
		return this.request<T>(path, { method: 'GET' });
	}

	post<T>(path: string, body?: unknown) {
		return this.request<T>(path, {
			method: 'POST',
			body: body ? JSON.stringify(body) : undefined
		});
	}

	put<T>(path: string, body?: unknown) {
		return this.request<T>(path, {
			method: 'PUT',
			body: body ? JSON.stringify(body) : undefined
		});
	}

	patch<T>(path: string, body?: unknown) {
		return this.request<T>(path, {
			method: 'PATCH',
			body: body ? JSON.stringify(body) : undefined
		});
	}

	delete<T>(path: string) {
		return this.request<T>(path, { method: 'DELETE' });
	}

	async uploadCSV<T>(path: string, file: File): Promise<T> {
		const url = `${BASE_URL}${path}`;
		const formData = new FormData();
		formData.append('file', file);

		const headers: Record<string, string> = {};

		const csrfToken = getCookie(CSRF_COOKIE);
		if (csrfToken) {
			headers[CSRF_HEADER] = csrfToken;
		}

		const response = await fetch(url, {
			method: 'POST',
			credentials: 'include',
			headers,
			body: formData
		});

		if (!response.ok) {
			if (response.status === 429) {
				const retryAfter = response.headers.get('Retry-After');
				const error: ApiError = {
					error: 'rate_limited',
					message: retryAfter
						? `Too many requests. Please wait ${retryAfter} seconds and try again.`
						: 'Too many requests. Please wait a moment and try again.',
					status: 429
				};
				throw error;
			}
			const error: ApiError = await response.json().catch(() => ({
				error: 'unknown',
				message: response.statusText,
				status: response.status
			}));
			throw error;
		}

		return response.json();
	}

	async upload<T>(path: string, file: File): Promise<T> {
		const url = `${BASE_URL}${path}`;
		const formData = new FormData();
		formData.append('image', file);

		const headers: Record<string, string> = {};
		// Do NOT set Content-Type — browser sets multipart boundary automatically.

		// Upload is always a POST (mutation) — include CSRF token.
		const csrfToken = getCookie(CSRF_COOKIE);
		if (csrfToken) {
			headers[CSRF_HEADER] = csrfToken;
		}

		const response = await fetch(url, {
			method: 'POST',
			credentials: 'include',
			headers,
			body: formData
		});

		if (!response.ok) {
			if (response.status === 429) {
				const retryAfter = response.headers.get('Retry-After');
				const error: ApiError = {
					error: 'rate_limited',
					message: retryAfter
						? `Too many requests. Please wait ${retryAfter} seconds and try again.`
						: 'Too many requests. Please wait a moment and try again.',
					status: 429
				};
				throw error;
			}
			const error: ApiError = await response.json().catch(() => ({
				error: 'unknown',
				message: response.statusText,
				status: response.status
			}));
			throw error;
		}

		return response.json();
	}

	/**
	 * Fetch a file and trigger a browser download. Used for data exports where
	 * the response is a file attachment rather than JSON.
	 */
	async download(path: string, fallbackName: string): Promise<void> {
		const url = `${BASE_URL}${path}`;
		const response = await fetch(url, { method: 'GET', credentials: 'include' });

		if (!response.ok) {
			const error: ApiError = await response.json().catch(() => ({
				error: 'unknown',
				message: response.statusText,
				status: response.status
			}));
			throw error;
		}

		const disposition = response.headers.get('Content-Disposition') || '';
		const match = disposition.match(/filename="?([^"]+)"?/);
		const filename = match ? match[1] : fallbackName;

		const blob = await response.blob();
		const objectURL = URL.createObjectURL(blob);
		const anchor = document.createElement('a');
		anchor.href = objectURL;
		anchor.download = filename;
		document.body.appendChild(anchor);
		anchor.click();
		anchor.remove();
		URL.revokeObjectURL(objectURL);
	}
}

export const api = new ApiClient();
