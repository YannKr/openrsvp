// Checks every illustrated design: `npm run check:designs`, or with ids for
// only those. It needs a browser (`npx playwright install chromium`), because
// only a browser tells how a drawing and its text really look.
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs';
import { createServer } from 'vite';
import { descriptions, drawings, fingerprint, fonts, ids, launch, output, paint, read, shipped } from './designs.mjs';

const KB = 1024;
const occasions = 'birthday, kids-birthday, baby-shower, wedding, engagement, anniversary, quinceanera, graduation, holiday, school, fundraiser, dinner, bbq, housewarming, reunion, pool, games, sports, book-club, retirement, any'.split(', ');
const classic = 'balloon-party, confetti, unicorn-magic, superhero, garden-picnic, elegant-affair, clean-minimal, tropical-vibes, vintage-retro, chalkboard'.split(', ');
const motions = ['float', 'sway', 'twinkle', 'drift'];

const problems = [];
const remarks = [];
const all = ids();
const asked = process.argv.slice(2);
const checked = asked.length ? all.filter((id) => asked.includes(id)) : all;
for (const id of asked) if (!all.includes(id)) problems.push([id, 'there is no such design']);

const HEX = /^#[0-9a-f]{6}$/i;
const luminance = (hex) => {
	const [r, g, b] = [1, 3, 5].map((i) => {
		const v = parseInt(hex.slice(i, i + 2), 16) / 255;
		return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
	});
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a, b) => {
	const [x, y] = [luminance(a), luminance(b)];
	return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
};

// No file may be left over from a design that went away.
for (const file of readdirSync(drawings)) {
	const id = file.replace(/(\.wide)?\.svg$/, '');
	if (id === file || !all.includes(id)) problems.push([file, 'belongs to no design']);
}

/** The description: complete, and within what the app and the server expect. */
function checkDescription(id, design, bad) {
	if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(id) || classic.includes(id)) bad('the id is taken or not in kebab-case');
	if (design.id !== id) bad(`the id in the file is ${design.id}`);
	const words = design.name?.split(' ').length ?? 0;
	if (words < 1 || words > 4) bad(`the name "${design.name}" is not 2 or 3 words`);
	if (!/^\p{Lu}.{20,200}\.$/u.test(design.look ?? '')) bad('"look" is not one plain sentence');
	if (!design.occasions?.length || design.occasions.some((o) => !occasions.includes(o))) bad(`unknown occasion in ${design.occasions}`);
	if (!(design.words?.length >= 15 && design.words.length <= 40)) bad(`${design.words?.length} words, not 15 to 40`);
	if (new Set(design.words).size !== design.words.length) bad('a word is there twice');
	for (const word of design.words) if (word !== word.toLowerCase().trim()) bad(`the word "${word}" is not lowercase`);

	if (!(design.colorways?.length >= 2 && design.colorways.length <= 4)) bad(`${design.colorways?.length} colourways, not 2 to 4`);
	if (new Set(design.colorways.map((c) => c.name)).size !== design.colorways.length) bad('two colourways share a name');
	for (const { name, d, ink, accent, paper } of design.colorways) {
		if (!name || d?.length !== 6 || ![...d, ink, accent, paper].every((c) => HEX.test(c))) {
			bad(`colourway ${name}: not six colours, ink, accent and paper as #rrggbb`);
			continue;
		}
		if (contrast(ink, paper) < 4.5) bad(`colourway ${name}: ink on paper is only ${contrast(ink, paper).toFixed(2)}:1`);
		if (contrast(accent, paper) < 3) bad(`colourway ${name}: accent on paper is only ${contrast(accent, paper).toFixed(2)}:1`);
	}

	const inside = ([x, y, w, h], width, height) => x >= 0 && y >= 0 && w > 0 && h > 0 && x + w <= width && y + h <= height;
	const { text, wide } = design;
	if (!inside(text.box, 500, 700)) bad('the text box leaves the card');
	else if (text.box[2] < 180 || text.box[3] < 130) bad('the text box is too small');
	if (!inside(wide.box, 1200, 630)) bad('the text box leaves the wide picture');
	else if (wide.box[2] < 300 || wide.box[3] < 240) bad('the wide text box is too small');
	for (const { align } of [text, wide]) if (!['center', 'left'].includes(align)) bad(`unknown align ${align}`);
	if (typeof text.paper !== 'boolean') bad('"paper" is not true or false');
	if (design.quiet !== undefined && !design.colorways.some((c) => c.name === design.quiet)) bad(`"quiet" names no colourway: ${design.quiet}`);
	for (const part of ['heading', 'title', 'details']) {
		const { font, weight, case: letters, max } = text[part] ?? {};
		if (!fonts[font]) bad(`${part}: unknown font ${font}`);
		else if (Math.abs(shipped(font, weight) - weight) > 100) bad(`${part}: ${font} ${weight} is not shipped; add it to designs.mjs and fonts.ts`);
		if (!(weight >= 100 && weight <= 900) || !['none', 'upper'].includes(letters) || !(max >= 12 && max <= 140)) bad(`${part}: weight, case or max is wrong`);
	}
}

/** A drawing: small, self-contained and unable to disturb the page around it. */
function checkDrawing(id, file, svg, design, viewBox, bad) {
	const size = Buffer.byteLength(svg);
	if (size > 60 * KB) bad(`${file} has ${(size / KB).toFixed(1)} KB, more than 60`);
	if (!svg.startsWith('<svg')) bad(`${file} does not start with <svg`);
	if (!new RegExp(`^<svg[^>]*viewBox="${viewBox}"`).test(svg)) bad(`${file}: the viewBox is not ${viewBox}`);
	for (const tag of ['script', 'foreignObject', 'image', 'text', 'style', 'a', 'iframe', 'animate', 'set', 'title'])
		if (new RegExp(`<${tag}[\\s/>]`, 'i').test(svg)) bad(`${file} contains <${tag}>`);
	if (/\son[a-z]+\s*=/i.test(svg)) bad(`${file} has an event attribute`);
	if (/font-family|@import|javascript:|data:|<!|<\?/i.test(svg)) bad(`${file} has a font, an import, data or a declaration`);
	if (/(?:https?:)?\/\//.test(svg.replaceAll('http://www.w3.org/2000/svg', '').replaceAll('http://www.w3.org/1999/xlink', ''))) bad(`${file} refers to an address`);
	const own = [...svg.matchAll(/\sid="([^"]*)"/g)].map((m) => m[1]);
	if (new Set(own).size !== own.length) bad(`${file} has the same id twice`);
	for (const name of own) if (!name.startsWith(`${id}-`)) bad(`${file}: the id "${name}" does not start with ${id}-`);
	const refs = [...svg.matchAll(/(?:href="|url\(["']?)([^")']*)/g)].map((m) => m[1]);
	for (const ref of new Set(refs)) if (!ref.startsWith('#') || !own.includes(ref.slice(1))) bad(`${file} refers to ${ref}, which is not in it`);
	if (viewBox === '0 0 500 700') for (const layer of ['back', 'mid', 'front']) if (!own.includes(`${id}-${layer}`)) bad(`${file} has no layer ${id}-${layer}`);
	for (const [, names] of svg.matchAll(/\sclass="([^"]*)"/g)) for (const name of names.split(/\s+/)) if (!motions.includes(name)) bad(`${file}: unknown class ${name}`);

	const used = new Set();
	for (const [, n, fallback] of svg.matchAll(/var\(--([^,)]*),?([^)]*)\)/g)) {
		const color = design.colorways[0].d[Number(n.slice(1)) - 1];
		if (!/^d[1-6]$/.test(n)) bad(`${file}: unknown variable --${n}`);
		else if (fallback.trim().toLowerCase() !== color.toLowerCase()) bad(`${file}: --${n} falls back to ${fallback}, not to the first colourway's ${color}`);
		used.add(n);
	}
	if (used.size < 4) bad(`${file} uses only ${used.size} of the six colours, so its colourways look alike`);
}

// The awkward names, places and scripts that real hosts have.
const texts = [
	{ heading: "You're invited", title: 'Mia', date: 'Saturday, June 14, 2031 at 3:00 PM', place: '12 Garden Lane, Springfield' },
	{ heading: 'You’re invited to a dinosaur tea party', title: 'Alexandra & Bartholomew Montgomery-Featherstonehaugh-Smythe', date: 'Wednesday, September 24, 2031 at 12:30 PM', place: 'The Old Village Hall behind the church, 1024 Long Winding Road, Building C, Isle of Anglesey LL61 5UJ' },
	{ heading: 'You’re invited to a very special evening', title: 'Alexandra & Christopher’s Thirtieth Wedding Anniversary Party', date: 'Wednesday, September 22, 2027 at 6:00 PM', place: 'Riverside Community Recreation Centre, Upper Hall, 1287 Old Mill Bridge Road, Springfield, IL 62704, United States' },
	{ heading: '', title: 'WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW', date: 'Wednesday, September 24, 2031 at 12:30 PM', place: 'Llanfairpwllgwyngyllgogerychwyrndrobwllllantysiliogogoch' },
	{ heading: 'Du bist eingeladen!', title: 'Rechtsschutzversicherungsgesellschaften feiern Jubiläum', date: 'Saturday, June 14, 2031 at 3:00 PM', place: 'Grünewaldstraße 7, Übersee' },
	{ heading: 'Zapraszamy serdecznie', title: 'Święto Łucji Żółkiewskiej-Wąsowicz', date: 'Saturday, June 14, 2031 at 3:00 PM', place: 'ulica Świętokrzyska 14, Łódź' },
	{ heading: 'أنتم مدعوون', title: 'عيد ميلاد مايا الخامس في حديقة البيت الكبير', date: 'Saturday, June 14, 2031 at 3:00 PM', place: 'شارع الحديقة ١٢' },
	{ heading: 'ご招待', title: 'まやちゃんの五歳のお誕生日会へようこそお越しくださいませみなさま', date: 'Saturday, June 14, 2031 at 3:00 PM', place: '東京都渋谷区神南一丁目二番三号 緑の家' },
	{ heading: 'Приглашаем вас', title: 'День рождения Александры Константиновны', date: 'Saturday, June 14, 2031 at 3:00 PM', place: 'Садовая улица, 12' },
	{ heading: 'आप आमंत्रित हैं', title: 'माया का पाँचवाँ जन्मदिन समारोह', date: 'Saturday, June 14, 2031 at 3:00 PM', place: '🎉 12 गार्डन लेन 🎂' }
];

const vite = await createServer({ server: { port: 0, strictPort: false }, logLevel: 'error', clearScreen: false });
await vite.listen();
const address = vite.resolvedUrls.local[0];
const browser = await launch();
const page = await browser.newPage({ viewport: { width: 1200, height: 800 } });
page.on('pageerror', (err) => problems.push(['the text', err.message]));
await page.goto(`${address}robots.txt`);
// The app's own code draws the text, so that the check can't drift from it.
await page.evaluate(async () => {
	document.body.innerHTML = '';
	await import('/src/app.css');
	const [svelte, text, { catalog }, { createMatcher }] = await Promise.all([
		import('/@id/svelte'),
		import('/src/lib/components/invite/DesignText.svelte'),
		import('/src/lib/designs/catalog.ts'),
		import('/src/lib/designs/match.ts')
	]);
	window.kit = { ...svelte, Text: text.default, catalog, matcher: createMatcher(catalog) };
	const [canvas, context] = [document.createElement('canvas'), null];
	window.pixels = async (svg, style, width, height) => {
		// As a picture of its own, where the colours are written into the style.
		const url = URL.createObjectURL(new Blob([svg.replace('<svg', `<svg width="${width}" height="${height}" style="${style}"`)], { type: 'image/svg+xml' }));
		const image = new Image();
		image.src = url;
		await image.decode();
		[canvas.width, canvas.height] = [width, height];
		const draw = context ?? canvas.getContext('2d', { willReadFrequently: true });
		draw.fillStyle = '#ffffff';
		draw.fillRect(0, 0, width, height);
		draw.drawImage(image, 0, 0, width, height);
		URL.revokeObjectURL(url);
		return draw.getImageData(0, 0, width, height);
	};
});

/** The contrast of a colour with what the drawing really has in the text box: that of the worst 5%, which leaves out specks of grain. */
const measured = (svg, colors, box, width, height) =>
	page.evaluate(
		async ([svg, style, box, width, height, ink, accent]) => {
			const { data } = await window.pixels(svg, style, width, height);
			const lum = (r, g, b) => {
				const f = (v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
				return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
			};
			const of = (hex) => lum(...[1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)));
			const [x, y, w, h] = box.map(Math.round);
			return [ink, accent].map((hex) => {
				const mine = of(hex);
				const ratios = [];
				for (let j = y; j < y + h; j += 2)
					for (let i = x; i < x + w; i += 2) {
						const at = (j * width + i) * 4;
						const there = lum(data[at], data[at + 1], data[at + 2]);
						ratios.push((Math.max(mine, there) + 0.05) / (Math.min(mine, there) + 0.05));
					}
				return ratios.sort((a, b) => a - b)[Math.floor(ratios.length / 20)];
			});
		},
		[svg, paint(colors), box, width, height, colors.ink, colors.accent]
	);

/** Things in the text box that a letter would vanish on: patches of 12 units, not specks. */
const obstacles = (svg, colors, box, width, height) =>
	page.evaluate(
		async ([svg, style, [left, top, w, h], width, height, ink, paper]) => {
			const { data } = await window.pixels(svg, style, width, height);
			const lum = (r, g, b) => {
				const f = (v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
				return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
			};
			const [mine, sheet] = [ink, paper].map((hex) => lum(...[1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16))));
			const ratio = (a, b) => (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
			const SIZE = 12;
			const found = [];
			const steps = (from, size) => [...Array(Math.floor(size / SIZE)).keys()].map((n) => from + n * SIZE).concat(from + size - SIZE);
			for (const y of steps(top, h))
				for (const x of steps(left, w)) {
					let lost = 0;
					for (let j = y; j < y + SIZE; j++)
						for (let i = x; i < x + SIZE; i++) {
							const at = (j * width + i) * 4;
							const there = lum(data[at], data[at + 1], data[at + 2]);
							// As pale as the letters, or nothing like the paper.
							if (ratio(mine, there) < 2 || ratio(sheet, there) > 3.2) lost++;
						}
					if (lost > (SIZE * SIZE) / 3) found.push([x, y]);
				}
			return found;
		},
		[svg, paint(colors), box.map(Math.round), width, height, colors.ink, colors.paper]
	);

/**
 * Sets every awkward text into the design's box, without the drawing, and
 * looks where the ink really is.
 */
async function fit(id, svg) {
	const cards = await page.evaluate(
		async ([id, texts]) => {
			const { mount, unmount, Text, catalog } = window.kit;
			window.clear?.();
			// Black on white: any other pixel than white is text.
			const design = structuredClone(catalog.find((d) => d.id === id));
			const colors = { name: '', d: [], ink: '#000000', accent: '#000000', paper: '#ffffff' };
			document.body.style.cssText = 'margin:0;padding:8px;background:#fff;display:flex;flex-wrap:wrap;gap:8px';
			const cards = [];
			for (const width of [500, 343, 164]) {
				for (const [n, text] of texts.entries()) {
					const target = document.createElement('div');
					target.style.cssText = `position:relative;flex:none;width:${width}px;height:${width * 1.4}px;container-type:inline-size`;
					document.body.append(target);
					cards.push({ width, n, target, card: mount(Text, { target, props: { design, colors, ...text } }) });
				}
			}
			window.clear = () => cards.forEach(({ card, target }) => (unmount(card), target.remove()));
			for (let i = 0; i < 100 && document.querySelectorAll('.box.ready').length < cards.length; i++) await new Promise((done) => setTimeout(done, 50));
			await document.fonts.ready;
			await new Promise((done) => setTimeout(done, 300)); // The text fades in.
			const rect = (el) => {
				const r = el.getBoundingClientRect();
				return [r.left, r.top + scrollY, r.right, r.bottom + scrollY];
			};
			return cards.map(({ width, n, target }) => {
				const sizes = [...target.querySelectorAll('.content > *')].map((el) => (parseFloat(getComputedStyle(el).fontSize) / width) * 500);
				return { width, n, frame: rect(target), box: rect(target.querySelector('.box')), smallest: Math.min(...sizes) };
			});
		},
		[id, texts]
	);
	const png = (await page.screenshot({ fullPage: true })).toString('base64');
	const inks = await page.evaluate(
		async ([png, frames]) => {
			const image = new Image();
			image.src = `data:image/png;base64,${png}`;
			await image.decode();
			const canvas = document.createElement('canvas');
			[canvas.width, canvas.height] = [image.width, image.height];
			const draw = canvas.getContext('2d', { willReadFrequently: true });
			draw.drawImage(image, 0, 0);
			return frames.map(([left, top, right, bottom]) => {
				// Around the card as well, up to the middle of the gap.
				const [x, y] = [Math.max(0, Math.floor(left) - 4), Math.max(0, Math.floor(top) - 4)];
				const { data, width, height } = draw.getImageData(x, y, Math.ceil(right) + 4 - x, Math.ceil(bottom) + 4 - y);
				const ink = [Infinity, Infinity, -Infinity, -Infinity];
				for (let j = 0; j < height; j++)
					for (let i = 0; i < width; i++) {
						if (data[(j * width + i) * 4 + 1] > 160) continue;
						ink[0] = Math.min(ink[0], x + i);
						ink[1] = Math.min(ink[1], y + j);
						ink[2] = Math.max(ink[2], x + i + 1);
						ink[3] = Math.max(ink[3], y + j + 1);
					}
				return ink.map((v) => (Number.isFinite(v) ? v : null));
			});
		},
		[png, cards.map((card) => card.frame)]
	);
	const out = new Set();

	// The drawing under every letter, where a ball or a leaf may be in the way.
	// The box can be calm as a whole and still have one.
	const large = cards.filter((card) => card.width === 500);
	for (const colors of read(id).colorways) {
		const hidden = await page.evaluate(
			async ([png, svg, style, inkColor, corners]) => {
				const image = new Image();
				image.src = `data:image/png;base64,${png}`;
				await image.decode();
				const canvas = document.createElement('canvas');
				[canvas.width, canvas.height] = [image.width, image.height];
				const draw = canvas.getContext('2d', { willReadFrequently: true });
				draw.drawImage(image, 0, 0);
				const art = (await window.pixels(svg, style, 500, 700)).data;
				const lum = (r, g, b) => {
					const f = (v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
					return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
				};
				const mine = lum(...[1, 3, 5].map((i) => parseInt(inkColor.slice(i, i + 2), 16)));
				const SIZE = 12;
				return corners.map(([left, top]) => {
					const text = draw.getImageData(Math.round(left), Math.round(top), 500, 700).data;
					let hit = 0;
					for (let y = 0; y + SIZE <= 700; y += SIZE)
						for (let x = 0; x + SIZE <= 500; x += SIZE) {
							let [letters, lost] = [0, 0];
							for (let j = y; j < y + SIZE; j++)
								for (let i = x; i < x + SIZE; i++) {
									const at = (j * 500 + i) * 4;
									if (text[at + 1] > 160) continue;
									letters++;
									const under = lum(art[at], art[at + 1], art[at + 2]);
									if ((Math.max(mine, under) + 0.05) / (Math.min(mine, under) + 0.05) < 2.5) lost++;
								}
							if (letters >= 8 && lost > letters / 2) hit++;
						}
					return hit;
				});
			},
			[png, svg, paint(colors), colors.ink, large.map((card) => card.frame)]
		);
		hidden.forEach((hits, i) => hits > 0 && out.add(`text ${large[i].n + 1} in ${colors.name} runs over something in the drawing (${hits} places)`));
	}
	cards.forEach(({ width, n, box, smallest }, i) => {
		const ink = inks[i];
		const where = `text ${n + 1} on a card of ${width} px`;
		if (ink.includes(null)) return out.add(`${where} does not show`);
		// Swashes and accents may reach over the edge by a hair.
		const slack = width * 0.012 + 1;
		const over = Math.max(box[0] - ink[0], box[1] - ink[1], ink[2] - box[2], ink[3] - box[3]);
		if (over > slack) out.add(`${where} leaves its box by ${((over / width) * 500).toFixed(0)} units`);
		if (n === 0 && smallest < 13.9) out.add(`even a short text is only ${smallest.toFixed(1)} units large`);
		if (smallest < 7) out.add(`${where} shrinks to ${smallest.toFixed(1)} units`);
	});
	return out;
}

const built = existsSync(`${output}designs.json`) ? JSON.parse(readFileSync(`${output}designs.json`, 'utf8')) : [];

for (const id of checked) {
	const bad = (what) => problems.push([id, what]);
	let design;
	try {
		design = read(id);
		checkDescription(id, design, bad);
	} catch (err) {
		bad(`the description can't be read: ${err.message}`);
		continue;
	}
	for (const [file, viewBox, box] of [[`${id}.svg`, [500, 700], design.text.box], [`${id}.wide.svg`, [1200, 630], design.wide.box]]) {
		if (!existsSync(drawings + file)) {
			bad(`${file} is missing`);
			continue;
		}
		const svg = readFileSync(drawings + file, 'utf8');
		checkDrawing(id, file, svg, design, `0 0 ${viewBox.join(' ')}`, bad);
		const error = await page.evaluate((svg) => new DOMParser().parseFromString(svg, 'image/svg+xml').querySelector('parsererror')?.textContent, svg);
		if (error) {
			bad(`${file} is broken: ${error.slice(0, 200)}`);
			continue;
		}
		for (const colors of design.colorways) {
			const [ink, accent] = await measured(svg, colors, box, ...viewBox);
			if (ink < 4.5) bad(`${file} in ${colors.name}: ink in the text box is only ${ink.toFixed(2)}:1 on the drawing`);
			const things = await obstacles(svg, colors, box, ...viewBox);
			if (things.length) bad(`${file} in ${colors.name}: something is in the way in the text box, around ${things.slice(0, 3).map((at) => at.join(',')).join(' and ')}`);
			if (accent < 3) bad(`${file} in ${colors.name}: accent in the text box is only ${accent.toFixed(2)}:1 on the drawing`);
		}
	}
	if (existsSync(`${drawings}${id}.svg`)) for (const what of await fit(id, readFileSync(`${drawings}${id}.svg`, 'utf8'))) bad(what);

	if (built.find((d) => d.id === id)?.source !== fingerprint(id)) bad('its link preview is out of date: run npm run designs');
	else
		design.colorways.forEach((_, i) => {
			const size = statSync(`${output}art/${id}.${i}.webp`).size;
			if (size > 40 * KB) bad(`its link preview ${i} has ${(size / KB).toFixed(1)} KB, more than 40`);
		});

	const found = await page.evaluate((name) => window.kit.matcher.match(name).ranked[0].design.id, design.name);
	if (found !== id) remarks.push([id, `searching for "${design.name}" finds ${found} first`]);
}

// Two designs that look or read nearly the same waste the host's time.
const signatures = new Map();
for (const id of all) {
	if (!existsSync(`${drawings}${id}.svg`)) continue;
	const svg = readFileSync(`${drawings}${id}.svg`, 'utf8');
	// The light and dark shapes, 25 by 35, without the general brightness.
	signatures.set(
		id,
		await page.evaluate(async (svg) => {
			const { data } = await window.pixels(svg, '', 25, 35);
			const grey = [];
			for (let i = 0; i < data.length; i += 4) grey.push(0.3 * data[i] + 0.59 * data[i + 1] + 0.11 * data[i + 2]);
			const mean = grey.reduce((a, b) => a + b) / grey.length;
			const spread = Math.hypot(...grey.map((v) => v - mean)) || 1;
			return grey.map((v) => (v - mean) / spread);
		}, svg)
	);
}
const alike = [];
for (const [i, a] of all.entries()) {
	for (const b of all.slice(i + 1)) {
		if (!checked.includes(a) && !checked.includes(b)) continue;
		const [p, q] = [signatures.get(a), signatures.get(b)];
		const looks = p && q ? p.reduce((sum, v, k) => sum + v * q[k], 0) : 0;
		const [v, w] = [new Set(read(a).words), new Set(read(b).words)];
		const shared = [...v].filter((word) => w.has(word)).length / new Set([...v, ...w]).size;
		if (looks > 0.93) problems.push([`${a} and ${b}`, `look nearly the same (${looks.toFixed(2)})`]);
		else if (shared > 0.6) remarks.push([`${a} and ${b}`, `share ${Math.round(shared * 100)}% of their words`]);
		alike.push([looks, a, b]);
	}
}

await browser.close();
await vite.close();

for (const [what, remark] of remarks) console.log(`  note  ${what}: ${remark}`);
for (const [what, problem] of problems) console.log(`  FAIL  ${what}: ${problem}`);
const [most] = alike.sort((a, b) => b[0] - a[0]);
if (most) console.log(`The two most alike: ${most[1]} and ${most[2]} (${most[0].toFixed(2)}, the limit is 0.93).`);
console.log(`${checked.length} designs checked, ${problems.length} problem${problems.length === 1 ? '' : 's'}.`);
process.exit(problems.length ? 1 : 0);
