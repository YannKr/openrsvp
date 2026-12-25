import { randomBytes } from 'node:crypto';

/** A place where something could be found, for example a file or one request. */
export interface Source {
	/** What the source belongs to: database, uploads, log, traffic, mail or webhooks. */
	kind: string;
	name: string;
	data: Buffer;
}

export interface Hit {
	marker: string;
	kind: string;
	name: string;
	form: string;
}

/** A random word that appears nowhere by accident. */
export function word(): string {
	return 'Mk' + randomBytes(9).toString('hex').replace(/[0-9]/g, (d) => 'ghijkmnpqr'[+d]);
}

/** Base64 without the characters at the edges, which depend on the neighbours. */
function base64Middle(data: Buffer, offset: number): string {
	const text = Buffer.concat([Buffer.alloc(offset), data]).toString('base64');
	const start = Math.ceil((offset * 8) / 6);
	const end = Math.floor(((offset + data.length) * 8) / 6);
	return text.slice(start, end);
}

const utf16be = (text: string) => Buffer.from(text, 'utf16le').swap16();
const urlSafe = (text: string) => text.replaceAll('+', '-').replaceAll('/', '_');

/** Every form of a word that the search knows. */
export function forms(marker: string): { name: string; bytes: Buffer; anyCase: boolean }[] {
	const plain: Buffer = Buffer.from(marker);
	const out: ReturnType<typeof forms> = [{ name: 'plain', bytes: plain, anyCase: true }];
	const encodings: [string, Buffer][] = [
		['', plain],
		['utf-16le ', Buffer.from(marker, 'utf16le')],
		['utf-16be ', utf16be(marker)]
	];
	for (const [name, bytes] of encodings) {
		if (name) out.push({ name: name.trim(), bytes, anyCase: false });
		out.push({ name: `${name}hex`, bytes: Buffer.from(bytes.toString('hex')), anyCase: true });
		out.push({
			name: `${name}percent`,
			bytes: Buffer.from(bytes.toString('hex').replace(/../g, '%$&')),
			anyCase: true
		});
		for (const offset of [0, 1, 2]) {
			const text = base64Middle(bytes, offset);
			out.push({ name: `${name}base64`, bytes: Buffer.from(text), anyCase: false });
			if (urlSafe(text) !== text) out.push({ name: `${name}base64url`, bytes: Buffer.from(urlSafe(text)), anyCase: false });
		}
	}
	return out;
}

const lower = (data: Buffer) => Buffer.from(data.toString('latin1').toLowerCase(), 'latin1');

/**
 * Looks for the markers in all sources. Mail breaks long lines, so a source is
 * also read with its line breaks taken out.
 */
export function search(sources: Source[], markers: Record<string, string>): Hit[] {
	const wanted = Object.entries(markers).flatMap(([marker, text]) =>
		forms(text).map((form) => ({ marker, ...form, lowered: lower(form.bytes) }))
	);
	const hits: Hit[] = [];
	for (const { kind, name, data } of sources) {
		const joined = Buffer.from(data.toString('latin1').replace(/=?\r?\n/g, ''), 'latin1');
		const variants = [data, joined].map((bytes) => ({ bytes, lowered: lower(bytes) }));
		const found = new Set<string>();
		for (const form of wanted) {
			const key = `${form.marker} ${form.name}`;
			if (found.has(key)) continue;
			if (variants.some((v) => (form.anyCase ? v.lowered.includes(form.lowered) : v.bytes.includes(form.bytes)))) {
				found.add(key);
				hits.push({ marker: form.marker, kind, name, form: form.name });
			}
		}
	}
	return hits;
}

/** Counts the hits for each kind of source, for the test report. */
export function summary(hits: Hit[]): Record<string, number> {
	const out: Record<string, number> = {};
	for (const hit of hits) out[hit.kind] = (out[hit.kind] ?? 0) + 1;
	return out;
}
