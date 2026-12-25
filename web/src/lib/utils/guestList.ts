export interface GuestEntry {
	name: string;
	email: string;
	phone: string;
}

// Loose on purpose: a mistyped address must reach the server as it is and be
// refused there, not be cut down to the part that looks valid.
const EMAIL = /[^\s<>()[\]",;:]+@[^\s<>()[\]",;:]+/g;
const PHONE = /[+(]?\d[\d\s().\/-]{5,}\d/;
const HEADER = /^(full |guest )?name$|^e-?mail( address)?$|^(phone|mobile)( number)?$/i;

/** Remove what surrounds a name in a list: brackets, quotes and dashes. */
function cleanName(text: string): string {
	const name = text
		.replace(/mailto:/gi, ' ')
		.replace(/[<>"]/g, ' ')
		.replace(/\s+/g, ' ')
		.trim()
		.replace(/^\((.*)\)$/, '$1')
		.replace(/^[\s):–-]+|[\s(:–-]+$/g, '');
	return /[\p{L}\p{N}]/u.test(name) ? name : '';
}

/** Read one field, such as "Ana Ruiz <ana@example.com>" or "+1 415 555 2671". */
function parseField(field: string): GuestEntry[] {
	const parts: GuestEntry[] = [];
	let end = 0;
	for (const match of field.matchAll(EMAIL)) {
		const email = match[0].replace(/\.+$/, '');
		parts.push({ name: field.slice(end, match.index), email, phone: '' });
		end = match.index + match[0].length;
	}

	const rest = field.slice(end);
	const last = parts.at(-1);
	if (cleanName(rest)) {
		// "ana@example.com (Ana Ruiz)" has the name behind the address.
		if (last && !cleanName(last.name)) last.name = rest;
		else parts.push({ name: rest, email: '', phone: '' });
	}

	for (const part of parts) {
		const phone = part.name.match(PHONE)?.[0];
		if (phone) {
			part.phone = phone.trim();
			part.name = part.name.replace(phone, ' ');
		}
		part.name = cleanName(part.name);
	}
	return parts;
}

/**
 * Read guests from pasted text: one per line, separated by commas, semicolons
 * or tabs, with any of a name, an email address and a phone number. The result
 * goes into the form for the organizer to check, so nothing is left out.
 */
export function parseGuestList(text: string): GuestEntry[] {
	const guests: GuestEntry[] = [];
	const lines = text.split(/[\r\n]+/).filter((line) => line.trim());

	lines.forEach((line, index) => {
		const fields = (line.replace(/^\s*(?:[-*•]|\d{1,3}[.)])\s+/, '').match(/(?:"[^"]*"|[^",;\t])+/g) ?? [])
			.map((field) => field.trim())
			.filter(Boolean);
		// The first line of a copied table names its columns.
		if (index === 0 && fields.every((field) => HEADER.test(field))) return;

		let current: GuestEntry | null = null;
		for (const part of fields.flatMap(parseField)) {
			// "Ana Ruiz, ana@example.com" is one guest. A second name, address or
			// number starts the next one.
			if (
				current &&
				!(current.name && part.name) &&
				!(current.email && part.email) &&
				!(current.phone && part.phone)
			) {
				current.name ||= part.name;
				current.email ||= part.email;
				current.phone ||= part.phone;
			} else {
				current = part;
				guests.push(current);
			}
		}
	});

	return guests;
}
