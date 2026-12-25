import { readdirSync, readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';
import { createMatcher } from '../../src/lib/designs/match.js';
import type { Design } from '../../src/lib/designs/index.js';

// How well the sentence box finds the designs that we really have. A miss now
// and then is fair, since many sentences suit several designs. A new design
// needs four sentences here.

const folder = new URL('../../src/lib/designs/', import.meta.url);
const catalog: Design[] = readdirSync(folder)
	.filter((name) => name.endsWith('.json'))
	.map((name) => JSON.parse(readFileSync(new URL(name, folder), 'utf8')));
const { match } = createMatcher(catalog);

const sentences: Record<string, string[]> = {
	'bear-balloon': ['woodland animals first birthday for Theo', "Ella's 1st birthday, bears and foxes", 'a cute forest party with a hedgehog and a bunny', 'teddy bear picnic, turning 2', 'Waldtiere, Mila wird 1'],
	'block-party-grill': ['bbq in our street', "Dad's 60th, burgers on the grill", 'neighborhood cookout with corn and hot dogs', 'fourth of july block party', 'parrillada en el patio'],
	'cake-builders': ['construction party for Finn, turning 3', 'diggers and dump trucks birthday', 'my son loves excavators and bulldozers, he is 4', 'building site birthday cake', 'Baustelle Geburtstag für Paul, wird 4'],
	'caps-take-flight': ["Leo's graduation party", 'high school graduation, navy and gold', 'celebrate her college degree', 'grad party for Hannah', 'remise de diplôme de Chloé'],
	'cocktail-hour': ['cocktail party at our place', 'rooftop drinks on friday', 'summer spritz and martinis with colleagues', 'bachelorette drinks for Jess', 'apéro entre amis'],
	'cyanotype-garden': ['modern botanical wedding in blue', 'rustic wedding in a meadow, wildflowers', 'minimalist wedding for Priya and Sam', 'ferns and wildflowers engagement', 'blue garden wedding'],
	'deco-starlight': ['black tie gala', 'library fundraiser with an auction', 'great gatsby party', 'book club evening', 'art deco anniversary, green and gold'],
	'dinner-table': ['dinner party for eight', 'italian supper with wine', 'potluck with friends', 'wine tasting at our place', 'cena con amigos'],
	'dino-tea-party': ['dinosaur tea party for Maya, turning 5, mint and gold', 't-rex birthday', "Oliver's 4th birthday, dinosaurs", 'jurassic party', 'dinosaurios para Lucas, cumple 5'],
	'football-shadows': ['soccer party for Mateo turning 9', 'football birthday', 'end of season team party', 'world cup watch party', 'kinderfeestje voor Daan, wordt 7, voetbal'],
	'frozen-pond': ['ice skating party for Ingrid, turning 8', 'skating on the lake', 'snow day birthday in january', 'hockey and hot chocolate', 'winter birthday with a fox'],
	'garden-peonies': ["Emma and Luke's garden wedding, blush pink", 'bridal shower with flowers', 'romantic wedding with peonies and roses', 'baby shower with pink flowers', 'spring brunch for mom, flowers'],
	'golden-oak': ['golden wedding anniversary', 'Tom is retiring', '50 years together, Ann and Bob', 'retirement party for Linda after 40 years', 'Goldene Hochzeit'],
	'goose-and-egg': ['baby shower for Sofia', 'gender neutral baby shower', 'welcome baby Oliver', 'a sprinkle for our second baby', 'Babyparty für Anna'],
	'knitted-village': ['christmas party', 'ugly sweater party', 'cozy winter open house in december', 'holiday dinner with the neighbors', 'Weihnachtsfeier'],
	'midnight-cat': ['halloween party', 'spooky costume party with pumpkins', 'trick or treat for the kids', 'witches and ghosts', 'noche de brujas'],
	'mirrorball-rise': ['disco party', "Karen's 50th, dancing all night", '40th birthday with a dj', 'seventies dance party', 'surprise 60th birthday'],
	'moving-box': ['housewarming', 'come see our new apartment', 'we moved! open house on sunday', 'Einweihungsparty', 'pendaison de crémaillère'],
	'mushroom-dusk': ['fairy garden party for Ivy, turning 6', 'enchanted forest birthday', 'fairies and toadstools', 'magical woodland party with fireflies', 'fiesta de hadas para Lola'],
	'octopus-reef': ['octopus party', "under the sea birthday, Theo's 7th", 'ocean party with fish and coral', 'mermaid birthday for Ruby', 'fête sous la mer, pieuvre'],
	'pencil-ferris-wheel': ['school fair', 'back to school party', 'carnival with a ferris wheel', 'pta bake sale and raffle', 'fête de l’école'],
	'pool-dog': ['pool party', 'kids pool party for Jack turning 10', 'splash party with the dog', 'summer pool bbq in july', 'fiesta en la piscina'],
	'quince-rose-gown': ['quinceañera for Isabella', 'mis quince, rosa y dorado', 'sweet sixteen for Camila', 'princess party with a gown and a crown', 'sweet 16, purple'],
	'rocket-launch': ['space party for Ravi, turning six', 'rockets and planets', 'astronaut birthday', 'blast off! Sam is 5', 'Rakete und Weltraum, Emil wird 6'],
	'safari-giraffe': ['safari party for Zoe', 'zoo animals birthday, giraffe and elephant', 'wild one first birthday, lions', 'jungle animals for my nephew', 'fiesta safari con leones'],
	'unicorn-rainbow': ['unicorn birthday for Amy', 'rainbow party', 'unicorns and stars, lavender', 'slumber party for my daughter', 'Einhorn Geburtstag für Lea, wird 6']
};

test('the right design comes first, or at least among the first three', () => {
	const misses: string[] = [];
	let [first, three, all] = [0, 0, 0];
	for (const [id, list] of Object.entries(sentences)) {
		expect(list.length, id).toBeGreaterThanOrEqual(4);
		for (const sentence of list) {
			const { ranked, fits } = match(sentence);
			const place = ranked.findIndex(({ design }) => design.id === id) + 1;
			all++;
			if (place === 1) first++;
			if (place <= 3) three++;
			if (place > 1 || !fits) misses.push(`${id} is number ${place} for "${sentence}", after ${ranked.slice(0, Math.min(place - 1, 3)).map((r) => r.design.id)}${fits ? '' : ' (says that nothing fits)'}`);
		}
	}
	console.log(`${all} sentences: first ${Math.round((first / all) * 100)}%, first three ${Math.round((three / all) * 100)}%.\n${misses.join('\n')}`);
	expect(first / all).toBeGreaterThanOrEqual(0.9);
	expect(three / all).toBeGreaterThanOrEqual(0.97);
});

test('every design has sentences here, and is found by its name', () => {
	expect(Object.keys(sentences).sort()).toEqual(catalog.map((d) => d.id).sort());
	for (const design of catalog) expect(match(design.name).ranked[0].design.id).toBe(design.id);
});

test('things without a design are said to be missing', () => {
	for (const [sentence, thing] of [['llama party for Tess', 'llama'], ['pirate birthday', 'pirate'], ['robots, Finn is turning 8', 'robot'], ['monster truck party', 'monster truck'], ['yoga retreat', 'yoga'], ['karaoke night', 'karaoke']]) {
		const { fits, missing } = match(sentence);
		expect({ sentence, fits, missing }).toEqual({ sentence, fits: false, missing: [thing] });
	}
});
