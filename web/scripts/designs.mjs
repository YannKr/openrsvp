// What the design scripts share. They run on a developer's computer, never in
// the app: `npm run designs` and `npm run check:designs`.
import { createHash } from 'node:crypto';
import { readdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';

const here = (path) => fileURLToPath(new URL(path, import.meta.url));

export const descriptions = here('../src/lib/designs/');
export const drawings = here('../static/designs/');
/** The Go package that holds what link previews need. */
export const output = here('../../internal/designs/');
export const modules = here('../node_modules/');

export const ids = () =>
	readdirSync(descriptions)
		.filter((name) => name.endsWith('.json'))
		.map((name) => name.slice(0, -5))
		.sort();
export const read = (id) => JSON.parse(readFileSync(`${descriptions}${id}.json`, 'utf8'));
export const paint = ({ d }) => d.map((color, i) => `--d${i + 1}: ${color}`).join('; ');

/** Raise this when the pictures must be made again although no design changed. */
const VERSION = 1;

/** Identifies everything a design's link preview is made of. */
export const fingerprint = (id) => {
	const { colorways } = read(id);
	return createHash('sha256')
		.update(JSON.stringify([VERSION, colorways.map((c) => c.d)]))
		.update(readFileSync(`${drawings}${id}.wide.svg`))
		.digest('hex')
		.slice(0, 16);
};

/** Fonts for link previews: the package, and the weights the web app ships. */
export const fonts = {
	fraunces: ['fraunces', [400, 600, 800]],
	playfair: ['playfair-display', [400, 600, 800]],
	baloo: ['baloo-2', [500, 700, 800]],
	fredoka: ['fredoka', [400, 500, 600, 700]],
	'lobster-two': ['lobster-two', [400, 700]],
	cormorant: ['cormorant', [500, 600, 700]],
	bebas: ['bebas-neue', [400]],
	special: ['special-elite', [400]],
	caveat: ['caveat', [500, 700]],
	'dm-serif': ['dm-serif-display', [400]],
	// The app's own fonts. The server has Jakarta, and uses it for Satoshi too,
	// whose license does not allow another file format.
	jakarta: [null, [300, 400, 500, 600, 700, 800]],
	satoshi: [null, [400, 500, 700, 900]]
};

/** The shipped weight that a browser would pick. */
export function shipped(font, weight) {
	const [, weights] = fonts[font];
	return weights.reduce((best, w) => (Math.abs(w - weight) < Math.abs(best - weight) ? w : best));
}

/** Starts a browser: Playwright's own, or the one that CHROMIUM names. */
export const launch = () => chromium.launch({ executablePath: process.env.CHROMIUM || undefined });
