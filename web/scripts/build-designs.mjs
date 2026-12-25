// Makes what the server needs to draw link previews of the illustrated
// designs, because it can't draw SVG: a small picture of each wide drawing in
// each colourway, a list of the designs, and the fonts. The result is committed
// and becomes part of the binary. Run `npm run designs` after a design changed;
// `npm run designs -- --all` makes every picture again.
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { gzipSync, inflateSync } from 'node:zlib';
import { drawings, fingerprint, fonts, ids, launch, modules, output, paint, read, shipped } from './designs.mjs';

const WIDTH = 1200;
const HEIGHT = 630;
const BUDGET = 40 * 1024;

for (const dir of ['art', 'fonts']) mkdirSync(output + dir, { recursive: true });
const old = existsSync(`${output}designs.json`) ? JSON.parse(readFileSync(`${output}designs.json`, 'utf8')) : [];
const all = process.argv.includes('--all');

const browser = await launch();
const page = await browser.newPage({ viewport: { width: WIDTH, height: HEIGHT } });

/** Draws one picture as WebP, as sharp as the budget allows. */
async function picture(svg, colors) {
	await page.setContent(`<style>html,body{margin:0}svg{display:block;width:${WIDTH}px;height:${HEIGHT}px}</style><div style="${paint(colors)}">${svg}</div>`);
	const png = (await page.screenshot({ type: 'png' })).toString('base64');
	const [data, quality] = await page.evaluate(
		async ([png, budget]) => {
			const image = new Image();
			image.src = `data:image/png;base64,${png}`;
			await image.decode();
			const canvas = document.createElement('canvas');
			[canvas.width, canvas.height] = [image.width, image.height];
			canvas.getContext('2d').drawImage(image, 0, 0);
			const encode = (q) => new Promise((done) => canvas.toBlob(done, 'image/webp', q));
			let [lo, hi, best, used] = [0.05, 0.88, await encode(0.05), 0.05];
			for (let i = 0; i < 7; i++) {
				const q = i ? (lo + hi) / 2 : hi;
				const blob = await encode(q);
				if (blob.size <= budget) {
					[best, used, lo] = [blob, q, q];
					if (!i) break;
				} else hi = q;
			}
			const bytes = new Uint8Array(await best.arrayBuffer());
			let text = '';
			for (let i = 0; i < bytes.length; i += 4096) text += String.fromCharCode(...bytes.subarray(i, i + 4096));
			return [btoa(text), used];
		},
		[png, BUDGET]
	);
	return [Buffer.from(data, 'base64'), quality];
}

const list = [];
const files = new Set();
const needed = new Set();
for (const id of ids()) {
	const { name, look, colorways, text, wide } = read(id);
	const source = fingerprint(id);
	const names = colorways.map((_, i) => `${id}.${i}.webp`);
	names.forEach((file) => files.add(file));
	if (all || old.find((d) => d.id === id)?.source !== source || !names.every((file) => existsSync(`${output}art/${file}`))) {
		const svg = readFileSync(`${drawings}${id}.wide.svg`, 'utf8');
		const report = [];
		for (const [i, colors] of colorways.entries()) {
			const [data, quality] = await picture(svg, colors);
			writeFileSync(`${output}art/${names[i]}`, data);
			report.push(`${Math.round(data.length / 1024)} KB at ${Math.round(quality * 100)}`);
			if (data.length > BUDGET || quality < 0.08) console.warn(`${names[i]}: too much detail for a picture of ${BUDGET / 1024} KB`);
		}
		console.log(`${id}: ${report.join(', ')}`);
	}
	const style = ({ font, weight, case: letters, max }) => {
		weight = shipped(font, weight);
		if (fonts[font][0]) needed.add(`${font}-${weight}`);
		return { font, weight, upper: letters === 'upper', max };
	};
	list.push({
		id, name, look, source,
		colorways: colorways.map(({ name, ink, accent, paper }) => ({ name, ink, accent, paper })),
		heading: style(text.heading), title: style(text.title), details: style(text.details),
		box: wide.box, align: wide.align
	});
}
await browser.close();
for (const file of readdirSync(`${output}art`)) if (!files.has(file)) rmSync(`${output}art/${file}`);
writeFileSync(`${output}designs.json`, `[\n${list.map((d) => JSON.stringify(d)).join(',\n')}\n]\n`);

/** Unpacks a WOFF font to the TrueType font it was made from, byte for byte: some licenses allow no other change. */
function unpack(woff) {
	const count = woff.readUInt16BE(12);
	const tables = [];
	for (let i = 0; i < count; i++) {
		const at = 44 + i * 20;
		const [offset, packed, length, sum] = [4, 8, 12, 16].map((n) => woff.readUInt32BE(at + n));
		const tag = woff.toString('latin1', at, at + 4);
		const data = woff.subarray(offset, offset + packed);
		tables.push({ tag, sum, data: packed < length ? inflateSync(data) : data });
	}
	const head = Buffer.alloc(12 + tables.length * 16);
	woff.copy(head, 0, 4, 8);
	head.writeUInt16BE(tables.length, 4);
	const power = 2 ** Math.floor(Math.log2(tables.length));
	head.writeUInt16BE(power * 16, 6);
	head.writeUInt16BE(Math.log2(power), 8);
	head.writeUInt16BE((tables.length - power) * 16, 10);
	let offset = head.length;
	const parts = [head];
	tables.forEach(({ tag, sum, data }, i) => {
		const at = 12 + i * 16;
		head.write(tag, at, 'latin1');
		head.writeUInt32BE(sum, at + 4);
		head.writeUInt32BE(offset, at + 8);
		head.writeUInt32BE(data.length, at + 12);
		const padding = Buffer.alloc((4 - (data.length % 4)) % 4);
		parts.push(data, padding);
		offset += data.length + padding.length;
	});
	return Buffer.concat(parts);
}

const wanted = new Set();
for (const key of needed) {
	const [, font, weight] = /^(.+)-(\d+)$/.exec(key);
	const [name] = fonts[font];
	for (const subset of ['latin', 'latin-ext']) {
		const woff = `${modules}@fontsource/${name}/files/${name}-${subset}-${weight}-normal.woff`;
		if (!existsSync(woff)) continue;
		const file = `${key}.${subset}.ttf.gz`;
		wanted.add(file);
		// Without the time of day in it, the same font gives the same file.
		writeFileSync(`${output}fonts/${file}`, gzipSync(unpack(readFileSync(woff)), { level: 9 }));
	}
}
for (const file of readdirSync(`${output}fonts`)) if (file.endsWith('.gz') && !wanted.has(file)) rmSync(`${output}fonts/${file}`);

// Every font comes with its copyright and its license.
const licenses = new Map();
for (const [name] of Object.values(fonts)) {
	if (!name) continue;
	const text = readFileSync(`${modules}@fontsource/${name}/LICENSE`, 'utf8').trim();
	const own = text.startsWith('Copyright') ? text.indexOf('\n') : 0;
	const terms = text.slice(own).trim();
	licenses.set(terms, [...(licenses.get(terms) ?? []), `${name}: ${text.slice(0, own) || 'see the license'}`]);
}
const notice = [...licenses].map(([terms, names]) => `${names.join('\n')}\n\n${terms}\n`).join(`\n${'='.repeat(70)}\n\n`);
writeFileSync(`${output}fonts/LICENSES.txt`, notice);
writeFileSync(`${drawings}../fonts/LICENSES.txt`, notice);

const size = (dir) => readdirSync(output + dir).reduce((sum, file) => sum + statSync(`${output}${dir}/${file}`).size, 0);
console.log(`${list.length} designs, ${files.size} pictures: ${Math.round(size('art') / 1024)} KB. Fonts: ${Math.round(size('fonts') / 1024)} KB.`);
