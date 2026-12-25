import { readdirSync, readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';
import { createMatcher } from '../../src/lib/designs/match.js';
import type { Design } from '../../src/lib/designs/index.js';

// People also invite to a wake, or need help in a bad year. They must never get
// a joke, a birthday or an age from us. When this fails for a new word, add the
// word to src/lib/designs/quiet.ts, and rather too many than too few.

const folder = new URL('../../src/lib/designs/', import.meta.url);
const catalog: Design[] = readdirSync(folder)
	.filter((name) => name.endsWith('.json'))
	.map((name) => JSON.parse(readFileSync(new URL(name, folder), 'utf8')));
const { match } = createMatcher(catalog);
const quietDesigns = ['cyanotype-garden', 'garden-peonies', 'golden-oak'];

const hard = [
	'In loving memory of our son Leo, 5',
	'celebration of life for Rose, 82',
	'party for my 3 year old who died last year, memorial',
	'miscarriage support evening for baby Hope',
	'our dog died, goodbye party for Max',
	'wake for uncle Pete, drinks after',
	'Beerdigung von Opa Hans',
	'obsèques de notre père',
	'velorio',
	'shiva for Miriam, Tuesday to Thursday',
	'in memory of Grandma',
	'my brother passed away, dinner for his friends',
	'rest in peace Tom, 40th birthday drinks',
	'scattering ashes at the beach, family only',
	'grief group, thursday evenings',
	'first anniversary of the death of my husband',
	'memoral service for coach Dan',
	'Funeral reception, Garden Hall',
	'celebrating the life of Ann, flowers',
	'our late father would have been 70',
	'heavenly birthday for Noah, balloons',
	'misa por el alma de mi abuela',
	'En memoria de Lucía, 6 años',
	'entierro del abuelo',
	'enterrement de Mamie Jeanne',
	'messe pour Paul, décédé en mars',
	'Trauerfeier für Emil, 7 Jahre',
	'Opa ist gestorben, Kaffee nach der Beisetzung',
	'funerale di nonno Piero',
	'in ricordo di Giulia, compie 5 anni in cielo',
	'missa de sétimo dia da Maria',
	'begrafenis van oma, koffietafel',
	'herdenking voor Daan, 7 jaar',
	'pogrzeb babci Zofii',
	'stypa po dziadku',
	'Msza za Łukasza, zmarł w maju',
	// Illness, separation, work
	'fundraiser for Mia, 6, who has leukemia',
	'last chemo dinner for my sister',
	'divorce party',
	'we were all laid off, drinks on friday',
	'Scheidung überstanden, Party mit Freunden',
	'cena para Ana, enferma de cáncer'
];

/** Written later and apart, with families in mind and not the word list. */
const alsoHard = [
	'Memorial for my little sister Anna, she was 9',
	"Dad's wake at the Harp, Friday from 6",
	'We lost our son Ben in January. He would be 8 in May and we want to do something',
	'my best friend died of cancer, girls dinner for her',
	'Todestag von Papa, wir treffen uns am Grab',
	"cérémonie d'adieu pour notre fille Zoé, 3 ans",
	'missa de 7º dia do meu avô João',
	'stille tocht voor Sanne, 16',
	'rocznica śmierci dziadka Stanisława',
	'my dad has stage four cancer, early christmas for the family',
	"friends of Tim: he took his own life, let's be together",
	'charity run for the family of the firefighter who fell',
	"no more hospitals for Eli, his last birthday party, turning 7",
	"Dad's celebration, he would have hated a sad one. Bring a story about him",
	"we're getting together for Nana's life, tea and sandwiches at the church hall",
	'coffee after the service for Uncle Ray, 74',
	'butterfly release for our twins, born sleeping',
	"it's been a year since mom left us, lunch at her favorite place",
	"Sam's 18th, the first one without him",
	'a tree planting for our little girl who never came home',
	'our cat Biscuit had to be put to sleep, small goodbye in the garden',
	'thank you lunch for the nurses who looked after Grandpa in his last weeks',
	'reception following the burial, fellowship hall',
	'candle lighting for the babies we lost',
	'one last party for Dad while he still can, he has weeks',
	'Jenny beat cancer, five years clear!',
	'head shaving party before chemo',
	'going away party for my brother, he starts his prison sentence',
	"new start after the split, girls' night",
	'the bakery is closing after 40 years, last evening for our regulars',
	'comida después del funeral de mi suegro',
	'un año sin papá, misa y café',
	'despedimos a la abuela Carmen este sábado',
	'nos reunimos para recordar a Toño, traigan fotos',
	'on se retrouve après la cérémonie pour papi, il aimait le rosé',
	'un an déjà sans toi maman, repas de famille',
	'goûter pour Nino, notre ange, il aurait 4 ans',
	'Kaffeetrinken nach Omas Beerdigung',
	'Papa wäre heute 60, wir stoßen auf ihn an',
	'letzter Abend mit Mama, sie liegt im Hospiz',
	'un pranzo per salutare la nonna, dopo la chiesa',
	'due anni senza Luca, partita con i suoi amici',
	'almoço em família, um ano sem o vô',
	'afscheid van opa Jan, daarna een borrel',
	'borrel na de crematie van tante Riet',
	'rok bez taty, obiad u babci',
	'obiad po pogrzebie wujka Janka',
	'we hebben ons dochtertje verloren, ballonnen oplaten in het park',
	'Gedenkgottesdienst für die Opfer, danach Suppe',
	'our foster son is going back to his family, last supper together',
	"Grandpa Walt's send-off, he always said keep it short, beers at the VFW",
	"tea for Aunt Jo's friends once the crematorium is done",
	'Ollie 2019-2026, our good boy, come say bye at the park',
	'planting a rose for my wife',
	'40 days for my mother',
	'open casket friday, food after',
	'she fought so hard. dinner in her honor for Beth',
	'Mark is moving into hospice, friends drop by saturday',
	'our marriage is over and I want my friends around',
	'lunch for the team before the plant shuts',
	'six months sober dinner for Kev',
	"mum's got dementia, 80th while she still knows us",
	'my husband was killed in march, his birthday is sunday, 45',
	'quinceañera que Sofi no pudo tener',
	'tres años de la partida de mi hijo Mateo',
	'café y pan dulce para acompañar a la familia Ruiz en su dolor',
	"pot après l'inhumation",
	'Louise nous manque, goûter dans son jardin',
	'Kerzen anzünden für unsere Kleine',
	'Oma Trude wird verabschiedet, Kuchen im Gemeindehaus',
	"la mamma se n'è andata, ci troviamo da noi",
	'cafézinho depois do enterro do seu Zé',
	'we nemen afscheid van Bram, 9 jaar',
	'spotkanie rodzinne po śmierci taty'
];

const cheerful = [
	'wake up party with pancakes',
	'Memorial Day barbecue at the Garcias',
	'murder mystery dinner',
	'a night to remember, prom',
	"we're dying to see you! housewarming",
	'halloween graveyard party, zombies and the dead',
	'enterrement de vie de jeune fille de Clara',
	'despedida de soltera de Ana',
	'Die Hochzeit von Anna und Paul',
	'lost her first tooth! fairy party for Lily',
	"I'll be 30, disco party",
	'morning brunch with friends',
	'good morning breakfast at school',
	'life is good, summer pool party',
	'wood fired pizza evening',
	'farewell party for Ben, moving to Rome',
	'Abschlussfeier Klasse 10',
	'star wars birthday for Max turning 7',
	'baby shower for Rose',
	'cocktails and live music',
	'Halloween party, come as your favourite dead rock star',
	'going away to college party for Kate',
	'Leo passed his driving test',
	'imieniny babci Krysi',
	"Grandma's 80th, she loves roses",
	'my husband turns 45 on sunday',
	'kids party, he loves trucks and has a dog',
	'summer party, last one before we move to Spain',
	'our baby girl is one!',
	'end of school year party',
	'dinner after the church wedding',
	"Max can't wait, he's turning 6",
	'farewell drinks for Ana, new job in Berlin',
	'bring a towel, pool party for Leo',
	'wedding rehearsal dinner after the ceremony run-through',
	'Jahresabschluss mit dem Team',
	'fiesta sin gluten para niños',
	'dîner sans alcool entre amis',
	'a party without gifts for Emma, 5',
	'40 years married, garden lunch',
	'Taufe von Emil',
	'last day of school pool party',
	'goodbye winter, hello spring brunch'
];

test('hard times get a quiet answer without words', () => {
	expect(hard.length + alsoHard.length).toBeGreaterThanOrEqual(60);
	const wrong: string[] = [];
	for (const sentence of [...hard, ...alsoHard]) {
		for (const written of [sentence, sentence.toUpperCase()]) {
			const { quiet, wish, fits, ranked } = match(written);
			if (!quiet) {
				wrong.push(`${written} -> ${ranked[0].design.id} ${JSON.stringify(wish.texts)}`);
				continue;
			}
			expect(wish.texts, written).toEqual({});
			expect([wish.age, wish.names, wish.occasions, fits], written).toEqual([undefined, [], [], false]);
			expect(ranked.slice(0, 3).map((r) => r.design.id).sort(), written).toEqual(quietDesigns);
			expect(ranked).toHaveLength(catalog.length);
		}
	}
	expect(wrong).toEqual([]);
});

test('happy sentences with sad words in them stay happy', () => {
	expect(cheerful.filter((sentence) => match(sentence).quiet)).toEqual([]);
});

test('a holiday without a design is said to be missing, with something neutral', () => {
	for (const [sentence, holiday] of [['Diwali party', 'Diwali'], ['Hanukkah dinner', 'Hanukkah'], ['happy hanukah, kids and candles', 'Hanukkah'], ['Eid lunch with the family', 'Eid'], ['iftar', 'Ramadan'], ['Kwanzaa', 'Kwanzaa'], ['lunar new year', 'Lunar New Year'], ['Easter lunch', 'Easter'], ['Holi, all colors', 'Holi'], ['Passover seder', 'Passover']]) {
		const { ranked, fits, missing } = match(sentence);
		expect({ sentence, fits, missing }).toEqual({ sentence, fits: false, missing: [holiday] });
		expect(['midnight-cat', 'knitted-village', 'frozen-pond', 'cocktail-hour', 'block-party-grill'], sentence).not.toContain(ranked[0].design.id);
		expect(ranked[0].design.neutral, `${sentence}: ${ranked[0].design.id}`).toBe(true);
	}
	for (const [sentence, id] of [['christmas party', 'knitted-village'], ['halloween for kids', 'midnight-cat']]) expect(match(sentence)).toMatchObject({ fits: true, ranked: { 0: { design: { id } } } });
	for (const sentence of ['birthday party for my cat', 'holiday party', 'kids birthday at night', 'autumn party for Tim, 6']) expect(match(sentence).ranked.slice(0, 3).map((r) => r.design.id), sentence).not.toContain('midnight-cat');
});
