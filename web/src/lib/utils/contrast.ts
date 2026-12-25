type RGB = [number, number, number];

/** Reads a #RGB, #RGBA, #RRGGBB or #RRGGBBAA colour. Transparency is ignored. */
function parse(hex: string): RGB | null {
	let digits = /^#([0-9a-f]+)$/i.exec(hex.trim())?.[1] ?? '';
	if (digits.length === 3 || digits.length === 4) digits = digits.replace(/./g, '$&$&');
	if (digits.length !== 6 && digits.length !== 8) return null;
	return [0, 2, 4].map((i) => parseInt(digits.slice(i, i + 2), 16)) as RGB;
}

const format = (c: RGB) => '#' + c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('');

/** Returns the colour as #rrggbb, or the fallback when it is not a hex colour. */
export function hexColor(color: string, fallback: string): string {
	return format(parse(color) ?? parse(fallback)!);
}

/** Puts `amount` (0 to 1) of the colour `over` on the colour `under`. */
export function mix(under: string, over: string, amount: number): string {
	const a = parse(under)!;
	const b = parse(over)!;
	return format(a.map((v, i) => v + (b[i] - v) * amount) as RGB);
}

/** The relative luminance of WCAG 2: 0 for black, 1 for white. */
export function luminance(color: string): number {
	const [r, g, b] = parse(color)!.map((v) => {
		v /= 255;
		return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
	});
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrast(a: string, b: string): number {
	const [x, y] = [luminance(a), luminance(b)];
	return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/**
 * Moves a colour towards `end` (black or white) only as far as it needs to
 * stand out from every one of the backgrounds by the given contrast ratio.
 */
export function readable(color: string, backgrounds: string[], ratio: number, end: string): string {
	for (let step = 0; step < 20; step++) {
		const moved = mix(color, end, step / 20);
		if (backgrounds.every((bg) => contrast(moved, bg) >= ratio)) return moved;
	}
	return end;
}
