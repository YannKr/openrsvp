export interface TextPart {
	text: string;
	href?: string;
}

// A web address: no spaces, quotes or angle brackets, and no invisible or
// direction-changing characters, which can make a link look like another one.
const address = /(?:https?:\/\/|www\.)[^\s<>"\u200B-\u200F\u202A-\u202E\u2060-\u2069\uFEFF]+/gi;

/**
 * Splits text a host typed into plain text and web links. Only http and https
 * addresses become links; anything else, such as javascript:, stays text.
 */
export function linkify(text: string): TextPart[] {
	const parts: TextPart[] = [];
	let last = 0;
	for (const match of text.matchAll(address)) {
		if (/[\w@/.-]/.test(text[match.index - 1] ?? '')) continue; // Inside another word.
		const shown = trimEnd(match[0]);
		const href = safeURL(shown);
		if (!href) continue;
		if (match.index > last) parts.push({ text: text.slice(last, match.index) });
		parts.push({ text: shown, href });
		last = match.index + shown.length;
	}
	if (last < text.length) parts.push({ text: text.slice(last) });
	return parts;
}

/** Leaves out punctuation that ends the sentence rather than the address. */
function trimEnd(url: string): string {
	for (;;) {
		const end = url[url.length - 1];
		const open = { ')': '(', ']': '[' }[end];
		// A closing bracket stays when it was opened inside the address.
		if (!/[.,:;!?'*…”’)\]]/.test(end ?? '') || (open && url.split(end).length <= url.split(open).length)) return url;
		url = url.slice(0, -1);
	}
}

function safeURL(shown: string): string {
	try {
		const url = new URL(/^www\./i.test(shown) ? `https://${shown}` : shown);
		// https://bank.example@evil.example goes to evil.example.
		if (url.username || url.password) return '';
		return url.protocol === 'http:' || url.protocol === 'https:' ? url.href : '';
	} catch {
		return '';
	}
}
