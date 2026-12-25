import type { Design } from './index.js';
import { between, colors, families, fillers, holidays, meanings, negations, numbers, occasions, ordinary, sober, styles, things } from './lexicon.js';
import { needsQuiet } from './quiet.js';

// Finds designs for a sentence such as "dinosaur tea party for Maya, turning 5,
// mint and gold". Plain word lists and a little arithmetic: nothing leaves the
// host's browser.

export interface Texts {
	heading?: string;
	title?: string;
}

/** Something the host wants to see, in every wording that designs may use. */
interface Theme {
	words: string[];
	/** As the host wrote it, with typing errors corrected. */
	said: string;
	at: number;
	/** An everyday word that says little, such as "drinks" or "family". */
	weak?: boolean;
	/** The name of a holiday: nothing else will do for it. */
	holiday?: boolean;
}

export interface Wish {
	occasions: string[];
	names: string[];
	age?: number;
	colors: string[];
	/** The colours as the host wrote them. */
	colorNames: string[];
	themes: Theme[];
	/** The host wants no children, or none of what they like. */
	noKids?: boolean;
	texts: Texts;
	/** False when the sentence has nothing to go by. */
	understood: boolean;
}

export interface Suggestion {
	design: Design;
	/** The name of the colourway closest to the wished colours. */
	colorway: string;
	score: number;
	/** The wished things that this design shows. */
	shows: string[];
}

export interface Answer {
	wish: Wish;
	/** All designs, the best first. */
	ranked: Suggestion[];
	/** Whether the first one truly is what the host asked for. */
	fits: boolean;
	/** Things the host named that no design shows. */
	missing: string[];
	/** For mourning and other hard times. Only the designs with a "quiet" colourway suit then, and we propose no words. */
	quiet: boolean;
}

const letters: Record<string, string> = { ß: 'ss', ł: 'l', Ł: 'l', ø: 'o', Ø: 'o', æ: 'ae', Æ: 'ae', œ: 'oe', Œ: 'oe' };
const plainText = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').replace(/[ßłŁøØæÆœŒ]/g, (c) => letters[c]).replace(/[’‘`´]/g, "'").toLowerCase();

/** The word itself and what it may be the plural of. */
function singulars(word: string): string[] {
	const out = [word];
	if (word.length > 3) {
		if (/ies$/.test(word)) out.push(word.slice(0, -3) + 'y');
		if (/ves$/.test(word)) out.push(word.slice(0, -3) + 'f', word.slice(0, -3) + 'fe');
		if (/(s|x|z|ch|sh|o|r|n|l)es$/.test(word)) out.push(word.slice(0, -2));
		if (/[^s]s$/.test(word)) out.push(word.slice(0, -1));
		if (word.length > 5 && /en$/.test(word)) out.push(word.slice(0, -2), word.slice(0, -1));
	}
	return out;
}

/** Counts typing errors: wrong, missing, extra and swapped letters. Stops counting at `most`. */
function typos(a: string, b: string, most: number): number {
	if (Math.abs(a.length - b.length) > most) return most + 1;
	let before: number[] = [];
	let row = Array.from({ length: b.length + 1 }, (_, i) => i);
	for (let i = 1; i <= a.length; i++) {
		const next = [i];
		for (let j = 1; j <= b.length; j++) {
			next[j] = Math.min(row[j] + 1, next[j - 1] + 1, row[j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1));
			if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1]) next[j] = Math.min(next[j], before[j - 2] + 1);
		}
		if (Math.min(...next) > most) return most + 1;
		[before, row] = [row, next];
	}
	return row[b.length];
}

const name = String.raw`\p{L}[\p{L}'’-]*`;
/** A word with a capital, for patterns that tell the two apart. */
const proper = String.raw`\p{Lu}[\p{L}'’-]*`;
const count = String.raw`\d{1,3}(?:st|nd|rd|th|er|e|º|ª|\.)?|[\p{L}]+(?:-\p{L}+)?`;
const joiner = String.raw`(?:&|\+|and|y|et|und|en|e)`;
// "is turning", "turns", and the same in other languages.
const ages = String.raw`(?:is\s+(?:turning|about to turn|going to be|gonna be)|turning|turns|will be|cumple|f[eê]te\s+ses|va avoir|a|wird|wordt|compie|faz|is|aged?)`;

function numberFrom(text: string | undefined): number | undefined {
	if (!text) return;
	const word = plainText(text).replace(/\.$/, '');
	const digits = /^(\d{1,3})\D{0,2}$/.exec(word);
	const n = digits ? Number(digits[1]) : word.split('-').reduce((sum, part) => sum + (numbers.get(part) ?? NaN), 0);
	return n >= 1 && n <= 110 ? n : undefined;
}

const languages: [language: string, words: RegExp][] = [
	['es', /\b(para|cumple|cumpleanos|fiesta de|nuestra|nuestro|boda|hija|hijo|con|anos)\b/g],
	['fr', /\b(pour|anniversaire|avec|notre|fete|mariage|fille|fils|ans|ses|chez)\b/g],
	['de', /\b(fur|geburtstag|kindergeburtstag|mit|unsere|unser|hochzeit|wird|tochter|sohn|und|eine)\b/g],
	['nl', /\b(voor|verjaardag|verjaardagsfeest|kinderfeest|kinderfeestje|feestje|met|onze|bruiloft|wordt|dochter|zoon|een|jaar)\b/g],
	['it', /\b(per|compleanno|festa di|nostra|nostro|matrimonio|compie|figlia|figlio|anni)\b/g],
	['pt', /\b(aniversario|festa de|nossa|nosso|casamento|faz|filha|filho|com)\b/g]
];

function languageOf(sentence: string): string {
	let best = ['en', 1] as [string, number];
	for (const [language, words] of languages) {
		const hits = sentence.match(words)?.length ?? 0;
		if (hits > best[1]) best = [language, hits];
	}
	return best[0];
}

const turning: Record<string, [heading: string, title: (name: string, age: number) => string]> = {
	es: ['¡Estás invitado!', (n, a) => `¡${n} cumple ${a}!`],
	fr: ['Vous êtes invités !', (n, a) => `${n} fête ses ${a} ans`],
	de: ['Du bist eingeladen!', (n, a) => `${n} wird ${a}`],
	nl: ['Je bent uitgenodigd!', (n, a) => `${n} wordt ${a}`],
	it: ['Sei invitato!', (n, a) => `${n} compie ${a} anni`],
	pt: ['Você está convidado!', (n, a) => `${n} faz ${a} anos`]
};

const capital = (s: string) => s.replace(/^\p{L}/u, (c) => c.toUpperCase());
const everyWord = (s: string) => s.replace(/(^|[\s-])\p{L}/gu, (c) => c.toUpperCase());

export function createMatcher(catalog: Design[]) {
	// Every word the designs know, and which designs know it.
	const designWords = new Map<string, Set<Design>>();
	for (const design of catalog) {
		// Its name counts as well, so that hosts can search for one they saw.
		const name = (design.name ?? '').split(/\s+/).filter((word) => word.length > 2 && !fillers.has(plainText(word)));
		for (const word of [...design.words, ...name, design.name ?? ''].map((w) => plainText(w).replace(/[-\s]+/g, ' '))) {
			for (const form of singulars(word)) {
				if (!designWords.has(form)) designWords.set(form, new Set());
				designWords.get(form)!.add(design);
			}
		}
	}
	const central = new Map(catalog.map((design) => [design, design.words.map((w) => plainText(w).replace(/[-\s]+/g, ' ')).flatMap(singulars)]));
	const known = new Set([...designWords.keys(), ...occasions.keys(), ...meanings.keys(), ...colors.keys(), ...fillers, ...things, ...ordinary, ...holidays.keys(), ...negations, ...between, ...numbers.keys()].flatMap((words) => [words, ...words.split(/[ -]/)]));
	// Words to correct typing errors to. Short words are too much alike.
	const spelled = [...known].filter((word) => word.length > 3 && !word.includes(' ') && !ordinary.has(word));

	const isKnown = (word: string) => singulars(word).some((form) => known.has(form));

	function corrected(word: string): string {
		if (word.length < 4 || /\d/.test(word) || isKnown(word)) return word;
		const most = word.length < 8 ? 1 : 2;
		let best = word;
		let fewest = most + 1;
		for (const candidate of spelled) {
			// Four letters are too few to guess from, unless one is missing.
			if (word.length === 4 && candidate.length !== 5) continue;
			for (const form of [candidate, candidate + 's']) {
				let errors = typos(word, form, most);
				// People rarely get the first letter wrong.
				if (word[0] !== form[0]) errors += 1;
				// Between equals, a word that leads to a design wins.
				if (errors < fewest || (errors === fewest && !designWords.has(best) && designWords.has(candidate))) {
					fewest = errors;
					best = candidate;
				}
			}
		}
		return fewest <= most ? best : word;
	}

	/** A word that can only be a person here: not one from our lists, unless written as a name. */
	const mayBeName = (word: string, sure: boolean) => {
		const plain = plainText(word).replace(/'s?$/, '');
		if (plain.length < 2 || numbers.has(plain) || occasions.has(plain)) return false;
		if (/^\p{Lu}/u.test(word)) return !fillers.has(plain) || (sure && ['may', 'april', 'june', 'august'].includes(plain));
		return !isKnown(plain) && (sure || corrected(plain) === plain);
	};

	function people(sentence: string): { names: string[]; age?: number; guessed?: boolean } {
		const find = (pattern: string) => new RegExp(pattern, 'iu').exec(sentence);
		const start = String.raw`(?:^|[\s,.:;(])`;
		let m;

		// "Emma & Luke's wedding", "the wedding of Emma and Luke"
		for (const c of sentence.matchAll(new RegExp(String.raw`(?<![\p{L}])(${proper}(?:\s+${proper})?)\s+${joiner}\s+(${proper})`, 'gu'))) {
			const [a, b] = [c[1], c[2].replace(/['’]s?$/, '')];
			if (a.split(/\s+/).every((n) => mayBeName(n, false)) && mayBeName(b, false) && !isKnown(plainText(a)) && !isKnown(plainText(b))) {
				const rest = sentence.slice(c.index + c[0].length);
				const age = numberFrom(new RegExp(String.raw`^(?:['’]?s?\s+|\s+(?:are\s+)?turn(?:ing)?\s+)(${count})(?![\p{L}])`, 'iu').exec(rest)?.[1]) ??
					numberFrom(/(\d{1,3})(?:st|nd|rd|th)\s+(?:wedding\s+)?anniversary/i.exec(sentence)?.[1]);
				return { names: [a, b], age };
			}
		}
		// "Maya's 5th birthday", "Maya 5th birthday"
		if ((m = find(String.raw`${start}(${name}?)(?:['’]s|s)?\s+(${count})\s+(?:birthday|bday|b-day|bdya|birtday|brithday|birthday party|geburtstag|verjaardag)`)) && mayBeName(m[1], true) && numberFrom(m[2])) {
			return { names: [m[1].replace(/['’]s?$/, '')], age: numberFrom(m[2]) };
		}
		// "Maya's 5th", "Quincy's 40th barbecue"
		if ((m = find(String.raw`(?<![\p{L}])(${name}?)['’]s\s+(\d{1,3}(?:st|nd|rd|th))(?!\s+(?:wedding|anniversary))(?![\p{L}])`)) && mayBeName(m[1], true) && numberFrom(m[2])) {
			return { names: [m[1]], age: numberFrom(m[2]) };
		}
		// "Maya is turning 5", "Maya, turning 5", "Maya wird 5"
		for (const c of sentence.matchAll(new RegExp(String.raw`(?<![\p{L}])(${name}),?\s+(?:who\s+|qui\s+|die\s+|der\s+|que\s+|che\s+)?${ages}\s+(${count})(?!\s*(?:pm|am|people|guests|kids|uhr|h\b|o'clock))`, 'giu'))) {
			if (mayBeName(c[1], true) && numberFrom(c[2])) return { names: [c[1]], age: numberFrom(c[2]) };
		}
		// "Maya (5)", "for Maya, 5", "Maya 5 years old", "los 5 años de Maya"
		if ((m = find(String.raw`(?<![\p{L}])(${name}),?\s*(?:\(\s*)?(\d{1,3})(?:\s*\)|\s*(?:years?|yrs?|yo\b|ans|a[nñ]os|jahre|jaar|anni|anos)|\s*(?:,|$))`)) && /^\p{Lu}/u.test(m[1]) && mayBeName(m[1], false)) {
			return { names: [m[1]], age: numberFrom(m[2]), guessed: true };
		}

		let names: string[] = [];
		// "Maya's birthday"
		for (const c of sentence.matchAll(new RegExp(String.raw`(?<![\p{L}])(\p{L}[\p{L}-]*)['’]s?\s+(?=\p{L})`, 'gu'))) {
			if (mayBeName(c[1], false) && !['let', 'it', 'that', 'd', 'l'].includes(plainText(c[1]))) {
				names = [c[1]];
				break;
			}
		}
		// "for my daughter Maya", "para Maya", "Leo is graduating"
		if (!names.length) {
			const before = String.raw`(?:for|para|pour|f[uü]r|voor|per|von|van|de|of|named|called|honou?ring|celebrating)`;
			const whose = String.raw`(?:\s+(?:my|our|the|mi|mon|ma|meine?n?|mijn|mia|mio|minha|meu|la|le|el|little|dear|baby|best|son|daughter|niece|nephew|friend|wife|husband|mom|mum|dad|boss|sister|brother|hija|hijo|fille|fils|tochter|sohn|dochter|zoon|figlia|figlio|filha|filho|grandma|grandpa|grandson|granddaughter|aunt|uncle|coworker|colleague))*`;
			for (const c of sentence.matchAll(new RegExp(String.raw`(?<![\p{L}])${before}${whose}\s+(${name})(?=\s*(?:[,.;!?]|$|\s\p{L}|\s\d))`, 'giu'))) {
				const lower = !/^\p{Lu}/u.test(c[1]);
				const after = sentence.slice(c.index + c[0].length);
				if (!mayBeName(c[1], false) || (!lower && isKnown(plainText(c[1])) && !/^\s*(?:[,.;!?]|$)/.test(after))) continue;
				// Without a capital, only at the end of its part of the sentence.
				if (lower && !/^\s*(?:[,.;!?]|$|and\b|who\b|with\b|in\b|turning|at\b|on\b)/.test(after)) continue;
				names = [capital(c[1].replace(/['’]s?$/, ''))];
				break;
			}
		}
		if (!names.length && (m = new RegExp(String.raw`^(${proper})\s+(?:is|has|retires|graduates)\s`, 'u').exec(sentence)) && mayBeName(m[1], false)) {
			names = [m[1]];
		}

		const age =
			numberFrom(find(String.raw`(?<![\p{L}])${ages}\s+(\d{1,3}|\p{L}+)(?!\s*(?:pm|am|people|guests|kids|uhr|h\b|o'clock))`)?.[1]) ??
			numberFrom(find(String.raw`(?<![\p{L}\d])(${count})[\s-]+(?:wedding\s+)?(?:birthday|bday|b-day|anniversary|geburtstag|verjaardag|cumplea|compleanno|anivers|anniversaire|years?[\s-]+old|year[\s-]+old|yo\b|yr old)`)?.[1]) ??
			numberFrom(find(String.raw`(?<![\p{L}\d])(\d{1,3})\s*(?:ans|a[nñ]os|jahre|jaar|anni|anos)(?![\p{L}])`)?.[1]);
		return { names, age: age ?? (names.length < 2 ? ordinal(sentence) : undefined) };
	}

	/** "40th for Dave" is an age. "June 5th", "4th of July" and "our 3rd annual fair" are not. */
	function ordinal(sentence: string): number | undefined {
		for (const m of sentence.matchAll(/(?<![\p{L}\d])(\d{1,3})(?:st|nd|rd|th)(?![\p{L}\d])/giu)) {
			const before = plainText(sentence.slice(0, m.index)).trim();
			const after = plainText(sentence.slice(m.index + m[0].length));
			if (/(?:january|february|march|april|may|june|july|august|september|october|november|december|jan|feb|mar|apr|jun|jul|aug|sept?|oct|nov|dec|on|the|until|by|from|day)$/.test(before)) continue;
			if (/^[\s-]*(?:of\b|street|st\b|ave|floor|grade|annual|edition|class|century|wedding|anniv|january|february|march|april|may\b|june|july|august|september|october|november|december|and\b)/.test(after)) continue;
			return numberFrom(m[1]);
		}
		return undefined;
	}

	/** Leaves out what the host does not want: "no kids", "not a dinosaur party", "ohne Ballons oder Clowns". */
	function takeBack(tokens: string[], language: string): { tokens: string[]; noKids: boolean } {
		const out: string[] = [];
		let noKids = false;
		const isPhrase = (words: string[]) =>
			singulars(words[words.length - 1]).some((form) => {
				const phrase = [...words.slice(0, -1), form].join(' ');
				return designWords.has(phrase) || occasions.has(phrase) || meanings.has(phrase) || holidays.has(phrase) || colors.has(phrase);
			});
		for (let i = 0; i < tokens.length; i++) {
			const next = tokens[i + 1] ?? '';
			// In Portuguese "no jardim" is in the garden. "Not only" takes nothing back.
			const inThe = tokens[i] === 'no' && (language === 'pt' || /^(?:jardim|parque|quintal|clube|sitio|salao|terraco|restaurante|lago|zoologico)$/.test(next));
			if (!negations.has(tokens[i]) || inThe || /^\d|^only$|^nur$|^solo$/.test(next)) {
				out.push(tokens[i]);
				continue;
			}
			let at = i + 1;
			do {
				while (between.has(tokens[at]) || negations.has(tokens[at])) at++;
				const length = [3, 2, 1].find((n) => at + n <= tokens.length && isPhrase(tokens.slice(at, at + n))) ?? 1;
				if (singulars(tokens[at] ?? '').some((form) => occasions.get(form)?.includes('kids-birthday'))) noKids = true;
				at += length;
			} while (/^(?:or|nor|oder|ou|ni|noch|of|o)$/.test(tokens[at] ?? '') && ++at);
			out.push('|');
			i = at - 1;
		}
		return { tokens: out, noKids };
	}

	function understand(raw: string): Wish {
		const sentence = raw.normalize('NFC').replace(/\s+/g, ' ').trim().slice(0, 400);
		const { names, age, guessed } = people(sentence);
		// Names are no wishes: Rose does not ask for roses.
		let rest = sentence.replace(/(?<![\p{L}])no\s*[,!.]/giu, ' ');
		for (const person of names) rest = rest.replace(new RegExp(String.raw`(?<![\p{L}])${person.replace(/[^\p{L}\p{N}]/gu, '.')}(?:['’]?s)?(?![\p{L}])`, 'giu'), ' | ');
		// In a sentence of small letters, a capital marks a name and no typing error.
		const written = rest.split(/\s+/).filter((word) => /\p{L}/u.test(word));
		const capitals = new Set(
			written.filter((word) => /^\p{Lu}/u.test(word)).length <= written.length / 2
				? written.slice(1).filter((word) => /^\p{Lu}\p{Ll}/u.test(word)).map((word) => plainText(word).replace(/[^a-z0-9].*$/, ''))
				: []
		);
		const language = languageOf(plainText(sentence));
		const all = (plainText(rest).match(/[a-z0-9&]+(?:'[a-z]+)?|\|/g) ?? []).map((t) => {
			// "l'école" is a school, and "Maya's" is Maya.
			if (/^(?:don|doesn|didn|isn|aren|do|does|is|are)'t$/.test(t)) return 'not';
			const word = t.replace(/^(?:l|d|j|n|m|t|s|c|qu|un|all|dell|nell)'(?=..)/, '').replace(/'.*$/, '');
			return capitals.has(word) ? word : corrected(word);
		});
		const { tokens, noKids } = takeBack(all, language);

		/** Finds the words of a list in the sentence, long phrases first. */
		function scan<T>(words: { get(word: string): T | undefined }, taken: boolean[] = []): { at: number; length: number; word: string; value: T }[] {
			const hits = [];
			for (let at = 0; at < tokens.length; at++) {
				for (let length = Math.min(4, tokens.length - at); length > 0; length--) {
					if (tokens.slice(at, at + length).some((_, i) => taken[at + i])) continue;
					const last = tokens[at + length - 1];
					const lead = tokens.slice(at, at + length - 1).join(' ');
					const forms = singulars(last).flatMap((form) => (lead ? [`${lead} ${form}`, `${lead}-${form}`, `${lead}${form}`] : [form]));
					const word = forms.find((form) => words.get(form) !== undefined);
					if (word === undefined) continue;
					hits.push({ at, length, word, value: words.get(word)! });
					at += length - 1;
					break;
				}
			}
			return hits;
		}

		const taken: boolean[] = [];
		const colorHits = scan(colors);
		// "Baby pink" is no baby shower, and "rose gold" no rose.
		for (const hit of colorHits) if (hit.length > 1) for (let i = 0; i < hit.length; i++) taken[hit.at + i] = true;

		const found = new Set(scan(occasions, taken).flatMap((hit) => hit.value));
		const holidayHits = scan(holidays, taken);
		if (holidayHits.length) found.add('holiday');
		// In Portuguese a birthday is an "aniversário" too.
		if (language === 'pt' && found.has('anniversary') && !found.has('wedding') && !tokens.includes('boda')) {
			found.delete('anniversary');
			found.add('birthday');
		}
		// "Wedding anniversary" is no wedding, and a child's wedding no children's party.
		if (found.has('anniversary') && found.has('wedding') && !/\bwedding (?!anniv)/.test(tokens.join(' '))) found.delete('wedding');
		if (age !== undefined && !found.has('anniversary') && !found.has('retirement') && ![...found].some((o) => ['wedding', 'graduation', 'baby-shower', 'fundraiser', 'reunion'].includes(o))) found.add('birthday');
		if (found.has('birthday') && age !== undefined) {
			if (age <= 12) found.add('kids-birthday');
			else found.delete('kids-birthday');
		} else if (found.has('kids-birthday') && ![...found].some((o) => o !== 'kids-birthday' && o !== 'birthday')) {
			found.add('birthday');
		} else if (!found.has('birthday')) {
			found.delete('kids-birthday');
		}

		// Holidays by name come first: Lunar New Year is not any new year.
		const themes: Theme[] = [];
		for (const hit of holidayHits) {
			for (let i = 0; i < hit.length; i++) taken[hit.at + i] = true;
			if (!themes.some((t) => t.words[0] === hit.value)) themes.push({ at: hit.at, words: [hit.value], said: everyWord(hit.value).replace(' Of ', ' of '), holiday: true });
		}
		if (noKids) found.delete('kids-birthday');
		const add = (at: number, length: number, words: string[], said: string, weak = false) => {
			const same = themes.find((t) => !t.holiday && t.at < at + length && at < t.at + t.said.split(' ').length);
			if (same) {
				same.words = [...new Set([...same.words, ...words])];
				same.weak = same.weak && weak;
				if (length > same.said.split(' ').length) [same.at, same.said] = [at, said];
			} else if (!themes.some((t) => t.words.some((w) => words.includes(w)))) {
				themes.push({ at, words, said, weak });
			}
		};
		for (const hit of scan(meanings, taken)) add(hit.at, hit.length, [...new Set([hit.word, hit.value])], hit.word);
		const everyday = (word: string) => fillers.has(word) || ordinary.has(word);
		const usable = {
			get: (word: string) => {
				// Easter is a holiday, but not any holiday will do.
				const holiday = occasions.get(word)?.includes('holiday') && !['holiday', 'festive'].includes(word);
				if (numbers.has(word) || (occasions.has(word) && !things.has(word) && !holiday)) return undefined;
				const designs = designWords.get(word);
				// Everyday words help only when they point to one or two designs.
				if (everyday(word)) return word.length > 3 && designs && designs.size <= 2 ? designs : undefined;
				return designs ?? (things.has(word) || holiday ? new Set<Design>() : undefined);
			}
		};
		for (const hit of scan(usable, taken)) {
			// A colour is a thing as well only when it is named as one: "roses".
			if (colorHits.some((c) => c.at === hit.at) && hit.word === tokens[hit.at] && !/flower|garden/.test(tokens.join(' '))) continue;
			add(hit.at, hit.length, [hit.word], hit.word, everyday(hit.word));
		}
		themes.sort((a, b) => a.at - b.at);

		const wish: Wish = {
			occasions: [...found],
			names,
			age,
			colors: [...new Set(colorHits.map((hit) => hit.value))],
			colorNames: colorHits.map((hit) => hit.word),
			themes,
			noKids,
			texts: {},
			understood: found.size + themes.length + colorHits.length > 0
		};
		// "Sanne, 16" may be about anything. Only with a party it is a birthday.
		const party = themes.some((theme) => !theme.weak) || /\b(party|parti|bash|birthday|bday|fiesta|cumple\w*|fete|gouter|anniversaire|feier|\w*geburtstag|fest|feest\w*|\w*feestje|verjaardag|festa|festinha|compleanno|aniversario)\b/.test(tokens.join(' '));
		if (!guessed || party) wish.texts = texts(wish, tokens, language);
		return wish;
	}

	/** Proposes words for the card. */
	function texts({ names, age, occasions, themes }: Wish, tokens: string[], language: string): Texts {
		const has = (occasion: string) => occasions.includes(occasion);
		const who = names.map(everyWord).join(' & ');
		const own = who + (who.endsWith('s') ? '’' : '’s');

		// "a dinosaur tea party": the words of the sentence right before "party".
		const last = tokens.findIndex((t, i) => /^(party|picnic|dinner|brunch|gala|dance|ball|bbq|barbecue)$/.test(t) && i > 0);
		let first = last;
		const themed = (i: number) => themes.some((t) => i >= t.at && i < t.at + t.said.split(' ').length);
		while (first > 0 && themed(first - 1)) first--;
		const party = last > 0 && first < last && !has('wedding') ? tokens.slice(first, last + 1).join(' ') : '';
		const a = (words: string) => (/^[aeio]|^u(?!ni)/.test(words) ? `an ${words}` : `a ${words}`);

		if (language !== 'en') {
			if (who && age && has('birthday')) return { heading: turning[language][0], title: turning[language][1](who, age) };
			if (names.length > 1) return { heading: turning[language][0], title: who };
			return {};
		}
		const heading = party ? `You’re invited to ${a(party)}` : 'You’re invited!';
		if (who) {
			if (has('wedding')) return { heading: names.length > 1 ? 'Please join us for the wedding of' : heading, title: names.length > 1 ? who : `${own} wedding` };
			if (has('anniversary')) return { heading: 'You’re invited to celebrate', title: age ? `${who}: ${age} years` : `${own} anniversary` };
			if (has('engagement')) return { heading: 'You’re invited to an engagement party', title: names.length > 1 ? `${who} are engaged` : `${who} is engaged` };
			if (has('quinceanera')) return { heading: 'You’re invited', title: tokens.includes('sweet') ? `${own} sweet ${/\b(15|fifteen)\b/.test(tokens.join(' ')) ? 'fifteen' : 'sixteen'}` : `${own} quinceañera` };
			if (has('baby-shower')) return { heading: 'You’re invited to a baby shower', title: `Celebrating ${who}` };
			if (has('graduation')) return { heading: 'You’re invited to celebrate', title: `${own} graduation` };
			if (has('retirement')) {
				// A farewell or a send-off can be many things. Only a retirement is one.
				return tokens.some((t) => /^retir/.test(t)) ? { heading: 'You’re invited to a farewell party', title: `${who} is retiring` } : {};
			}
			if (age && names.length === 1) return { heading, title: `${who} is turning ${age === 1 ? 'one' : age}` };
			if (age) return { heading, title: `${who} are turning ${age}` };
			if (has('birthday')) return { heading, title: `${own} birthday` };
			if (party) return { heading: 'You’re invited!', title: `${own} ${party}` };
			return {};
		}
		if (party) return { heading: 'You’re invited!', title: capital(party) };
		if (has('birthday') && age) return { heading: 'You’re invited!', title: `A ${age}${['th', 'st', 'nd', 'rd'][age % 100 > 10 && age % 100 < 14 ? 0 : age % 10] ?? 'th'} birthday party` };
		return {};
	}

	// Counted with the occasions already, so worth no points of its own.
	const BY_OCCASION = 0.6;

	/** How well a design shows a theme: 1 is exactly, below 0.6 only something like it. */
	function shows(design: Design, theme: Theme): number {
		if (theme.holiday) return designWords.get(theme.words[0])?.has(design) ? 1 : 0;
		if (theme.words.some((word) => designWords.get(word)?.has(design))) {
			// The words of a design begin with what matters most in it.
			const list = central.get(design)!;
			const at = Math.min(...theme.words.map((word) => list.indexOf(word)).filter((i) => i >= 0), 40);
			return 1 - at * 0.004;
		}
		// "Pool party": the drawing may not name the pool, but it is made for one.
		// A holiday is not any holiday, though.
		if (theme.words.some((word) => occasions.get(word)?.some((occasion) => occasion !== 'holiday' && design.occasions.includes(occasion)))) return BY_OCCASION;
		const words = design.words.map(plainText);
		if (words.some((phrase) => phrase.includes(' ') && theme.words.some((word) => phrase.split(' ').includes(word)))) return 0.7;
		let best = 0;
		for (const family of families) {
			const wanted = theme.words.map((word) => family.indexOf(word)).filter((i) => i >= 0);
			if (!wanted.length) continue;
			for (const word of words) {
				const i = family.indexOf(word);
				if (i >= 0) best = Math.max(best, ...wanted.map((w) => 0.5 - Math.abs(w - i) * 0.02));
			}
		}
		return best;
	}

	/** The answer for hard times: a few quiet designs first, and not a word of ours. */
	function quietly(sentence: string): Answer {
		const { colors, colorNames } = understand(sentence);
		const place = (design: Design) => (!design.quiet ? 2 : designWords.get('celebration of life')?.has(design) ? 0 : 1);
		const ranked = [...catalog]
			.sort((a, b) => place(a) - place(b))
			.map((design) => ({ design, colorway: (colors.length ? closest(design, colors, colorNames).name : design.quiet) ?? design.colorways[0].name, score: 0, shows: [] }));
		return { wish: { occasions: [], names: [], colors, colorNames, themes: [], texts: {}, understood: true }, ranked, fits: false, missing: [], quiet: true };
	}

	function match(sentence: string): Answer {
		if (needsQuiet(plainText(sentence), typos)) return quietly(sentence);
		const wish = understand(sentence);
		const named = wish.themes.filter((theme) => theme.holiday);
		// Without anything to go by, the calm designs come first: we may have missed
		// what the sentence is really about.
		const lost = !wish.occasions.length && !wish.themes.some((theme) => !theme.weak) && !wish.colors.length;
		// A word that few designs share says more than one that most have.
		const weight = new Map(
			wish.themes.map((theme) => {
				const sharing = catalog.filter((design) => shows(design, theme) >= 0.6).length;
				return [theme, (1 + Math.log((catalog.length + 1) / (sharing + 1)) / 2) * (theme.weak ? 0.4 : 1)];
			})
		);

		const ranked = catalog
			.map((design): Suggestion & { exact: number; suits: boolean } => {
				let score = lost && design.neutral ? 0.5 : 0;
				let exact = 0;
				const shown: string[] = [];
				for (const theme of wish.themes) {
					const fit = shows(design, theme);
					if (fit !== BY_OCCASION) score += 2 * fit * weight.get(theme)!;
					if (fit >= 0.6) {
						exact++;
						shown.push(theme.said);
					}
				}
				// A named holiday that the design does not name gets something festive
				// but neutral: no Christmas village for Diwali.
				const other = named.length > 0 && !named.some((theme) => shows(design, theme));
				const own = design.words.map((word) => holidays.get(plainText(word))).filter((holiday) => holiday && !['new year', 'fourth of july'].includes(holiday));
				if (other) {
					if (own.length) score -= 2.5;
					if (design.neutral) score += 2;
					if (named.some((theme) => sober.has(theme.words[0])) && design.words.some((word) => alcohol.has(word))) score -= 6;
				}
				// The Halloween cat is for Halloween, not for a cat's birthday.
				const called = plainText(design.name ?? '');
				if (own.includes('halloween') && !wish.themes.some((theme) => theme.words.some((word) => word === called || eerie.has(word)))) score -= 4;
				const shared = wish.occasions.filter((occasion) => design.occasions.includes(occasion) && !(other && occasion === 'holiday')).length;
				const suits = shared > 0;
				if (wish.occasions.length) {
					// The exact occasion first, then a design for any, then the others.
					// A design lists what it was made for first.
					const place = Math.min(...wish.occasions.map((occasion) => design.occasions.indexOf(occasion)).filter((i) => i >= 0));
					score += suits ? 1.2 + 0.4 * shared - 0.15 * Math.min(place, 4) : design.occasions.includes('any') ? 0.2 : -1;
					// A children's design suits no grown-up.
					const forKids = design.occasions.includes('kids-birthday');
					if (forKids && !wish.occasions.includes('kids-birthday')) score -= (wish.age && wish.age > 14) || wish.noKids ? 1.5 : 0.3;
					if (wish.occasions.includes('kids-birthday')) score += forKids ? 0.7 : -0.7;
				}
				for (const word of milestones(wish.age)) if (designWords.get(word)?.has(design)) score += 0.7;
				const { name, distance } = closest(design, wish.colors, wish.colorNames);
				if (wish.colors.length) score += 0.9 * Math.max(0, 1 - distance / 0.2);
				return { design, colorway: name, score, shows: shown, exact, suits };
			})
			.sort((a, b) => b.score - a.score);

		// Things to see, not moods or everyday words, decide whether a design fits.
		const things = wish.themes.filter((theme) => !theme.weak && !theme.words.some((word) => styles.has(word)));
		const missing = things.filter((theme) => !catalog.some((design) => shows(design, theme) >= 0.6)).map((theme) => theme.said);
		const top = ranked[0];
		const fits =
			!!top &&
			named.every((theme) => !missing.includes(theme.said)) &&
			(things.length
				? top.exact > 0 && (missing.length === 0 || top.exact >= missing.length)
				: top.exact > 0 || (wish.occasions.length ? top.suits || top.design.occasions[0] === 'any' : wish.colors.length > 0));
		return { wish, ranked: ranked.map(({ design, colorway, score, shows }) => ({ design, colorway, score, shows })), fits, missing, quiet: false };
	}

	return { match, understand };
}

const alcohol = new Set(['wine', 'cocktail', 'drink', 'beer', 'bar', 'martini', 'vino', 'vin', 'wein', 'spritz']);
/** What belongs to Halloween, also when nobody says the word. */
const eerie = new Set(['halloween', 'witch', 'witches', 'hexe', 'bruja', 'brujas', 'ghost', 'bat', 'pumpkin', 'spooky', 'scary', 'haunted house', 'black cat', 'trick or treat', 'costume', 'october', 'masquerade', 'monster', 'jack o lantern', 'gruselparty', 'disfraces']);

/** Some birthdays are bigger than others. */
function milestones(age = 0): string[] {
	if (age === 1) return ['first birthday'];
	if (age === 15 || age === 16) return ['sweet sixteen'];
	return age >= 30 && age % 10 === 0 ? ['milestone'] : [];
}

/** A colour in OKLab, where distances are what the eye sees. */
function lab(hex: string): [number, number, number] {
	const [r, g, b] = [1, 3, 5].map((i) => {
		const v = parseInt(hex.slice(i, i + 2), 16) / 255;
		return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
	});
	const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
	const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
	const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
	return [
		0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
		1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
		0.0259040371 * l + 0.7827717662 * m - 0.8086757660 * s
	];
}

/** How different two colours are to someone who asks for one: the hue counts most, so "blue" is any blue. */
function distance(wished: string, given: string): number {
	const [p, q] = [lab(wished), lab(given)];
	const [c, d] = [Math.hypot(p[1], p[2]), Math.hypot(q[1], q[2])];
	// Black, white and grey have no hue.
	if (c < 0.03) return Math.hypot(p[0] - q[0], (c - d) * 1.5);
	const hue = Math.sqrt(Math.max(0, (p[1] - q[1]) ** 2 + (p[2] - q[2]) ** 2 - (c - d) ** 2));
	return Math.hypot((p[0] - q[0]) * 0.35, (c - d) * 0.8, hue * 2);
}

/** The colourway closest to the wished colours. */
export function closest(design: Design, wished: string[], names: string[] = []): { name: string; distance: number } {
	let best = { name: design.colorways[0].name, distance: Infinity };
	if (!wished.length) return best;
	for (const colors of design.colorways) {
		// The first colours cover most of the drawing, the last ones are details.
		const all = [...colors.d.map((c, i) => [c, i * 0.02] as const), [colors.paper, 0.02] as const, [colors.accent, 0.04] as const];
		const total = wished.reduce((sum, wish) => sum + Math.min(...all.map(([c, minor]) => distance(wish, c) + minor)), 0);
		// A colourway called "Lagoon pink" is what "pink" asks for.
		const named = names.filter((name) => plainText(colors.name).split(/\s+/).includes(name)).length;
		const away = Math.max(0, total / wished.length - (named / wished.length) * 0.08);
		if (away < best.distance - 1e-9) best = { name: colors.name, distance: away };
	}
	return best;
}
