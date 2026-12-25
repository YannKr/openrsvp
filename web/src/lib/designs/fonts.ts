// The fonts of the illustrated invitations, all free: Special Elite
// under the Apache License, the others under the SIL Open Font License. A page downloads only the ones its text needs.

const jakarta = `'Plus Jakarta Sans', ui-sans-serif, system-ui, sans-serif`;
const serif = 'ui-serif, Georgia, serif';
const round = 'ui-rounded, system-ui, sans-serif';
const script = `'Snell Roundhand', 'Segoe Script', cursive`;

/** The CSS font-family of each font key a design may use. */
export const families = {
	// These two are the app's own fonts, declared in app.css.
	jakarta,
	satoshi: `'Satoshi', ui-sans-serif, system-ui, sans-serif`,
	fraunces: `'Fraunces', ${serif}`,
	playfair: `'Playfair Display', ${serif}`,
	baloo: `'Baloo 2', ${round}`,
	fredoka: `'Fredoka', ${round}`,
	'lobster-two': `'Lobster Two', ${script}`,
	cormorant: `'Cormorant', ${serif}`,
	bebas: `'Bebas Neue', 'Arial Narrow', system-ui, sans-serif`,
	special: `'Special Elite', 'Courier New', monospace`,
	caveat: `'Caveat', ${script}`,
	'dm-serif': `'DM Serif Display', ${serif}`
} as const;

export type FontKey = keyof typeof families;

const packages: Partial<Record<FontKey, string>> = {
	fraunces: 'fraunces',
	playfair: 'playfair-display',
	baloo: 'baloo-2',
	fredoka: 'fredoka',
	'lobster-two': 'lobster-two',
	cormorant: 'cormorant',
	bebas: 'bebas-neue',
	special: 'special-elite',
	caveat: 'caveat',
	'dm-serif': 'dm-serif-display'
};

// Only the weights that designs use. scripts/designs.mjs has the same list.
const files = import.meta.glob<string>(
	[
		'/node_modules/@fontsource/{bebas-neue,special-elite,dm-serif-display}/files/*-{latin,latin-ext}-400-normal.woff2',
		'/node_modules/@fontsource/{caveat,lobster-two}/files/*-{latin,latin-ext}-700-normal.woff2',
		'/node_modules/@fontsource/{baloo-2,cormorant,fredoka,playfair-display}/files/*-{latin,latin-ext}-700-normal.woff2',
		'/node_modules/@fontsource/{cormorant,fraunces,fredoka}/files/*-{latin,latin-ext}-600-normal.woff2',
		'/node_modules/@fontsource/baloo-2/files/*-{latin,latin-ext}-800-normal.woff2',
		'/node_modules/@fontsource/fraunces/files/*-{latin,latin-ext}-{300,900}-normal.woff2',
		'/node_modules/@fontsource/{fredoka,playfair-display}/files/*-{latin,latin-ext}-500-normal.woff2'
	],
	{ query: '?url&no-inline', import: 'default', eager: true }
);

const ranges: Record<string, string> = {
	latin:
		'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD',
	'latin-ext':
		'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF'
};

const declared = new Set<string>();

/** Declares a font. The browser downloads its files when text needs them. */
export function declareFont(key: FontKey) {
	const name = packages[key];
	if (!name || declared.has(key)) return;
	declared.add(key);
	for (const [path, url] of Object.entries(files)) {
		const [, subset, weight] = path.match(new RegExp(`/${name}-(latin|latin-ext)-(\\d+)-normal`)) ?? [];
		if (!subset) continue;
		const family = families[key].split(',')[0].replaceAll("'", '');
		document.fonts.add(
			new FontFace(family, `url(${url}) format('woff2')`, { weight, unicodeRange: ranges[subset], display: 'swap' })
		);
	}
}
