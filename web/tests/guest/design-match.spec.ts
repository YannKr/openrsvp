import { test, expect } from '@playwright/test';
import { createMatcher } from '../../src/lib/designs/match.js';
import type { Design } from '../../src/lib/designs/index.js';

// The sentence box of the invite designer. These run without a browser and on
// made-up designs, so that they stay true when designs come and go.

const design = (id: string, occasions: string, words: string, ...colorways: [name: string, colors: string][]) =>
	({
		id,
		occasions: occasions.split(', '),
		words: words.split(', '),
		colorways: colorways.map(([name, colors]) => {
			const d = colors.split(' ');
			return { name, d, ink: d[0], accent: d[1], paper: d.at(-1)! };
		})
	}) as unknown as Design;

const catalog = [
	design('dino', 'kids-birthday, birthday', 'dinosaur, tea party, t-rex, jungle, cake, volcano, kid', ['Jungle', '#1D5551 #C4472F #9A6A9E #FFF6E3'], ['Berry', '#43264F #B53A5E #E58F9C #FFF1E6'], ['Mint', '#2f6f5e #c79a35 #9fd8c0 #f7fff9']),
	design('sea', 'kids-birthday, birthday, pool', 'octopus, ocean, sea, fish, coral, bubble, swim, under the sea, kid', ['Deep', '#1c3f73 #f26b4f #55b8b4 #ffffff'], ['Sunset', '#7a2f4f #e2703a #f3b562 #fff3e0']),
	design('rocket', 'kids-birthday, birthday', 'rocket, space, planet, star, astronaut, moon, science', ['Night', '#2a2558 #e2683c #f0b53a #fbeedb'], ['Pink', '#5a2558 #d9267c #f2a7b8 #fff0f6']),
	design('floral', 'wedding, engagement, anniversary, baby-shower', 'flower, rose, garden, botanical, peony, leaf, watercolor, romantic', ['Blush', '#33463a #b5525c #e9a08f #fffaf2'], ['Blue', '#2b3a55 #4f6d9e #a5cfea #fbfdff'], ['Sage', '#3b4a3a #6d7d57 #94a47e #fbfbf5']),
	design('deco', 'fundraiser, dinner, retirement, anniversary, holiday', 'art deco, gala, gold, elegant, star, champagne, black tie, library', ['Emerald', '#0f3d36 #d3a441 #f0d99a #fffbe9'], ['Black', '#141414 #d3a441 #f0d99a #fffdf6']),
	design('grill', 'bbq, reunion', 'grill, bbq, sausage, block party, street, corn, summer, neighbor', ['Red', '#1a1a1a #d8412a #f0a52d #f7ecd6'], ['Blue', '#142a4d #2f66b5 #f3c433 #f7f4e9']),
	design('quince', 'quinceanera, birthday', 'princess, dress, crown, rose, flower, ballgown, pink', ['Magenta', '#4c1036 #d9438c #e6b04f #fff0f6'], ['Lilac', '#3d2a5c #7a4a9c #bda6dc #faf5ff']),
	design('skate', 'kids-birthday, birthday, holiday, sports', 'skating, ice, winter, snow, fox, tree, skate', ['Ice', '#17304f #d1343f #cfe6f2 #ffffff']),
	design('books', 'book-club, school', 'book, library, reading, cat, armchair, tea, cozy, coffee', ['Brown', '#4a3024 #b65a35 #e3c08f #fff8ec'], ['Green', '#1f3d2f #3f8f53 #c8d8a8 #fbfff5']),
	design('goal', 'sports, kids-birthday, birthday', 'soccer, football, ball, goal, stadium, team', ['Pitch', '#143d25 #2f8f45 #ffffff #f8fff8'], ['Blue', '#12305e #2f66b5 #ffffff #f5f9ff']),
	design('home', 'housewarming, dinner', 'house, home, key, door, plant, neighbor, street', ['Warm', '#5a2f25 #c4573a #f0b97a #fff7ec']),
	design('noel', 'holiday', 'christmas, tree, snow, ornament, gingerbread, candle, winter', ['Classic', '#14402f #b3262d #d3a441 #fffaf0'], ['Frost', '#1f3a5c #4f7cac #cfe3f2 #ffffff']),
	design('grad', 'graduation, school', 'graduation, cap, diploma, confetti, star, tassel', ['Navy', '#1b2d55 #b8862b #f3c433 #fffdf5'], ['Red', '#5a1420 #b3262d #f0c9a0 #fff8f2']),
	design('dots', 'any', 'dot, confetti, simple, modern, balloon, color, abstract', ['Bright', '#3b2a6b #e0457b #f3c433 #ffffff'])
];
// Festive, but for no holiday in particular.
catalog.find((d) => d.id === 'deco')!.neutral = true;
const { match } = createMatcher(catalog);

interface Expected {
	/** The first design. */
	top?: string;
	title?: string;
	heading?: string;
	/** The colourway of the first design. */
	color?: string;
	/** Something no design shows: the answer must say so. */
	missing?: string;
	/** Nothing suits, although nothing in particular is missing. */
	vague?: true;
}

const sentences: [string, Expected][] = [
	// Children's birthdays
	['dinosaur tea party for Maya, turning 5, mint and gold', { top: 'dino', title: 'Maya is turning 5', heading: 'You’re invited to a dinosaur tea party', color: 'Mint' }],
	['Dinosaur party', { top: 'dino', title: 'Dinosaur party', heading: 'You’re invited!' }],
	['dinosaurs!!!', { top: 'dino' }],
	['dinosor party for my son Leo who is turning 4', { top: 'dino', title: 'Leo is turning 4' }],
	['dinasaur birthday, Theo is 6', { top: 'dino', title: 'Theo is turning 6' }],
	['a dino bash for Oliver', { top: 'dino' }],
	['trex birthday party for Max turning three', { top: 'dino', title: 'Max is turning 3' }],
	['t-rex and volcanoes, Ben turns 7', { top: 'dino', title: 'Ben is turning 7' }],
	['Triceratops party for the twins Ada and Eli', { top: 'dino', title: 'Ada & Eli’s triceratops party' }],
	['jurassic birthday for maya, turning 5', { top: 'dino', title: 'Maya is turning 5' }],
	["Maya's 5th birthday, dinosaurs", { top: 'dino', title: 'Maya is turning 5' }],
	['Maya’s fifth birthday with dinosaurs', { top: 'dino', title: 'Maya is turning 5' }],
	['Mayas 5th birthday dinosaur theme', { top: 'dino' }],
	['5th birthday party dinosaur', { top: 'dino' }],
	['dinosaurs, purple and pink, for Zoë (6)', { top: 'dino', title: 'Zoë is turning 6', color: 'Berry' }],
	['octopus party for Noah, 7', { top: 'sea', title: 'Noah is turning 7' }],
	['Under the sea birthday for Ruby turning 6', { top: 'sea', title: 'Ruby is turning 6' }],
	['under the sea party', { top: 'sea' }],
	['ocan animals, 4 years old', { top: 'sea' }],
	['octopusses and fishes', { top: 'sea' }],
	['fish party for my nephew', { top: 'sea' }],
	['Coral is turning 8! Rocket party', { top: 'rocket', title: 'Coral is turning 8' }],
	['swimming party for Ella, she is 9', { top: 'sea' }],
	['pool party for Jack turning 10', { top: 'sea', title: 'Jack is turning 10', heading: 'You’re invited to a pool party' }],
	['pool party', { top: 'sea' }],
	['space party for Ravi, turning six', { top: 'rocket', title: 'Ravi is turning 6', heading: 'You’re invited to a space party' }],
	['rocketship birthday', { top: 'rocket' }],
	['Astronaut birthday for Luna', { top: 'rocket', title: 'Luna’s birthday' }],
	['astronot party', { top: 'rocket' }],
	['planets and stars for a little girl who loves science', { top: 'rocket' }],
	['outer space, hot pink', { top: 'rocket', color: 'Pink' }],
	['galaxy party turning 8', { top: 'rocket' }],
	['blast off! rockets, Sam is 5', { top: 'rocket', title: 'Sam is turning 5' }],
	['Kai turns 1! space theme', { top: 'rocket', title: 'Kai is turning one' }],
	['ice skating party for Ingrid who is turning 8', { top: 'skate', title: 'Ingrid is turning 8', heading: 'You’re invited to an ice skating party' }],
	['skating birthday, winter', { top: 'skate' }],
	['iceskating with foxes', { top: 'skate' }],
	['snowy winter birthday for Freya, turning 3', { title: 'Freya is turning 3' }],
	['soccer party for Mateo turning 9', { top: 'goal', title: 'Mateo is turning 9' }],
	['socer birthday', { top: 'goal' }],
	['football party for 12 kids', { top: 'goal' }],
	['Princess party for Olivia, 4 years', { top: 'quince', title: 'Olivia is turning 4' }],
	["Lily's birthday, princess theme, purple", { top: 'quince', title: 'Lily’s birthday', color: 'Lilac' }],
	['Rose is turning 5', { title: 'Rose is turning 5' }],
	['Ivy’s first birthday', { title: 'Ivy is turning one' }],
	['jungle animals first birthday for Milo', { top: 'dino' }],
	['birthday party for a 6 year old boy who loves dinosaurs', { top: 'dino', title: 'A 6th birthday party' }],
	['bday party for Tom, he is turning 7, footbal', { top: 'goal', title: 'Tom is turning 7' }],
	// Grown-ups
	['40th birthday for Anna', { title: 'Anna is turning 40' }],
	["Dad's 60th, bbq in the backyard", { top: 'grill' }],
	['Karen is turning fifty', { title: 'Karen is turning 50' }],
	['surprise 30th birthday for Ben, elegant, black and gold', { top: 'deco', title: 'Ben is turning 30', color: 'Black' }],
	['Grandma turns 90', {}],
	['Birthday dinner for my wife Claire', { title: 'Claire’s birthday' }],
	['21st birthday', { title: 'A 21st birthday party' }],
	['champagne birthday for Margot turning 45', { top: 'deco', title: 'Margot is turning 45' }],
	// Weddings and couples
	["Emma and Luke's wedding, garden, blush", { top: 'floral', title: 'Emma & Luke', color: 'Blush', heading: 'Please join us for the wedding of' }],
	['Wedding of Eleanor & Tobias', { top: 'floral', title: 'Eleanor & Tobias' }],
	['garden wedding with peonies', { top: 'floral' }],
	['weding in the garden', { top: 'floral' }],
	['wedding sage green', { top: 'floral', color: 'Sage' }],
	['dusty blue wedding', { top: 'floral', color: 'Blue' }],
	['botanical wedding invitation, Priya and Sam', { top: 'floral', title: 'Priya & Sam' }],
	['we are getting married!', { top: 'floral' }],
	['bridal shower for Nina with roses', { top: 'floral' }],
	['engagement party for Ana and Joao', { top: 'floral', title: 'Ana & Joao are engaged' }],
	['engagment party', { top: 'floral' }],
	['She said yes! Mia + Jonas', { top: 'floral' }],
	['romantic flowers', { top: 'floral' }],
	['25th wedding anniversary of Ann and Bob', { title: 'Ann & Bob: 25 years' }],
	["Ann and Bob's 50th anniversary, gold", { top: 'deco', title: 'Ann & Bob: 50 years' }],
	['anniversary dinner', { top: 'deco' }],
	['aniversary party with flowers', { top: 'floral' }],
	// Babies
	['baby shower for Sofia', { top: 'floral', title: 'Celebrating Sofia' }],
	['babyshower, flowers', { top: 'floral' }],
	['Baby shower light blue', { top: 'floral', color: 'Blue' }],
	['gender reveal', { top: 'floral' }],
	// Other occasions
	['quinceañera for Isabella', { top: 'quince', title: 'Isabella’s quinceañera' }],
	['Quinceanera Isabella pink', { top: 'quince', color: 'Magenta' }],
	['mis quince', { top: 'quince' }],
	['sweet sixteen for Chloe with a crown', { top: 'quince' }],
	["Leo's graduation party", { top: 'grad', title: 'Leo’s graduation' }],
	['graduation navy and gold', { top: 'grad', color: 'Navy' }],
	['gradution party for Hannah, red', { top: 'grad', color: 'Red', title: 'Hannah’s graduation' }],
	['high school grad party', { top: 'grad' }],
	['Christmas party', { top: 'noel' }],
	['office xmas party', { top: 'noel' }],
	['chrismas dinner with the neighbours', { top: 'noel' }],
	['christmas in blue and silver', { top: 'noel', color: 'Frost' }],
	['gingerbread houses', { top: 'noel' }],
	['holiday party', {}],
	["New Year's Eve party, black and gold", { top: 'deco', color: 'Black', missing: 'New Year' }],
	['fundraiser gala for the school library', { top: 'deco' }],
	['charity auction', { top: 'deco' }],
	['black tie gala', { top: 'deco' }],
	['art deco dinner', { top: 'deco' }],
	['great gatsby party', { top: 'deco' }],
	['1920s speakeasy night', { top: 'deco' }],
	['bbq', { top: 'grill' }],
	['Barbeque at our place on Saturday', { top: 'grill' }],
	['summer barbecue with the neighbors, blue', { top: 'grill', color: 'Blue' }],
	['block party', { top: 'grill' }],
	['cookout on the fourth of july', { top: 'grill', missing: 'Fourth of July' }],
	['grilling and corn', { top: 'grill' }],
	['family reunion', { top: 'grill' }],
	['Family reunion, the Okonkwos', { top: 'grill' }],
	['housewarming', { top: 'home' }],
	['house warming party at our new place', { top: 'home' }],
	['we moved in! come see the new apartment', { top: 'home' }],
	['book club', { top: 'books' }],
	['monthly bookclub with coffee and a cat', { top: 'books' }],
	['book club, green', { top: 'books', color: 'Green' }],
	['reading party', { top: 'books' }],
	['Tom is retiring', { top: 'deco', title: 'Tom is retiring' }],
	['retirement party for Linda after 40 years', { top: 'deco', title: 'Linda is retiring' }],
	['dinner party', {}],
	['back to school party', {}],
	['super bowl watch party', { top: 'goal' }],
	['something simple and modern', { top: 'dots' }],
	['confetti and balloons', { top: 'dots' }],
	// Other languages
	['fiesta de cumpleaños para Lucía, cumple 6, dinosaurios', { top: 'dino', title: '¡Lucía cumple 6!', heading: '¡Estás invitado!' }],
	['Lucía cumple 6 años, princesas', { top: 'quince', title: '¡Lucía cumple 6!' }],
	['boda de Ana y Luis en el jardín', { top: 'floral', title: 'Ana & Luis' }],
	['parrillada con amigos', { top: 'grill' }],
	['fiesta de quince años para Valentina', { top: 'quince' }],
	['cohete espacial para Diego', { top: 'rocket' }],
	['anniversaire de Léa, 5 ans, dinosaures', { top: 'dino', title: 'Léa fête ses 5 ans', heading: 'Vous êtes invités !' }],
	['Hugo fête ses 7 ans, fusée et espace', { top: 'rocket', title: 'Hugo fête ses 7 ans' }],
	['mariage de Camille et Louis, fleurs', { top: 'floral', title: 'Camille & Louis' }],
	['pendaison de crémaillère', { top: 'home' }],
	['Noël en famille', { top: 'noel' }],
	['Kindergeburtstag für Emil, wird 5, Dinosaurier', { top: 'dino', title: 'Emil wird 5', heading: 'Du bist eingeladen!' }],
	['Emil wird 6, Rakete und Weltraum', { top: 'rocket', title: 'Emil wird 6' }],
	['Hochzeit im Garten mit Blumen', { top: 'floral' }],
	['Weihnachtsfeier', { top: 'noel' }],
	['Grillfest mit den Nachbarn', { top: 'grill' }],
	['Einweihungsparty', { top: 'home' }],
	['kinderfeestje voor Daan, wordt 7, voetbal', { top: 'goal', title: 'Daan wordt 7', heading: 'Je bent uitgenodigd!' }],
	['verjaardag van Sofie met dinosaurussen', { top: 'dino' }],
	['bruiloft met bloemen, lichtblauw', { top: 'floral', color: 'Blue' }],
	['festa di compleanno per Giulia, compie 4 anni, polpo', { top: 'sea', title: 'Giulia compie 4 anni', heading: 'Sei invitato!' }],
	['matrimonio di Chiara e Marco, fiori', { top: 'floral', title: 'Chiara & Marco' }],
	['festa de aniversário para João, faz 5 anos, foguete', { top: 'rocket', title: 'João faz 5 anos' }],
	['churrasco no jardim', { top: 'grill' }],
	['casamento da Beatriz e do Rui', { top: 'floral' }],
	// What the host does not want, and ages without the word birthday
	['no kids, dinosaurs only', { top: 'dino' }],
	['not a dinosaur party, but rockets for Ada turning 6', { top: 'rocket', title: 'Ada is turning 6' }],
	['wedding, no flowers please, black and gold', { top: 'floral' }],
	['Geburtstag ohne Dinosaurier, lieber Rakete', { top: 'rocket' }],
	['anniversaire sans princesse, avec une fusée', { top: 'rocket' }],
	['cumpleaños sin fútbol, con cohetes', { top: 'rocket' }],
	["she doesn't like princesses, space for Zoe turning 7", { top: 'rocket', title: 'Zoe is turning 7' }],
	['40th for Dave', { title: 'Dave is turning 40' }],
	['a 60th for Rosa, champagne', { top: 'deco', title: 'Rosa is turning 60' }],
	['bbq on June 5th', { top: 'grill' }],
	// Typing on a phone
	['DINOSAUR PARTY FOR MAYA TURNING 5', { top: 'dino' }],
	['dinosuar tea prty for maya turnng 5', { top: 'dino' }],
	['  space   party\nfor  ravi ', { top: 'rocket' }],
	['weddding flowrs', { top: 'floral' }],
	['bithday party with rokets', { top: 'rocket' }],
	['babrecue', { top: 'grill' }],
	['housewarmng', { top: 'home' }],
	['graduaton', { top: 'grad' }],
	['octupus', { top: 'sea' }],
	['chritsmas', { top: 'noel' }],
	['pirncess birthday', { top: 'quince' }],
	// Nothing suits: say so
	['llama party for Tess, turning 6', { missing: 'llama', title: 'Tess is turning 6' }],
	['unicorn birthday for Amy', { missing: 'unicorn', title: 'Amy’s birthday' }],
	['mermaid party', { top: 'sea', missing: 'mermaid' }],
	['shark birthday', { top: 'sea', missing: 'shark' }],
	['robots, Finn is turning 8', { top: 'rocket', missing: 'robot', title: 'Finn is turning 8' }],
	['Pirate party', { missing: 'pirate' }],
	['monster truck birthday', { missing: 'monster truck' }],
	['ballet recital', { missing: 'ballet' }],
	['wine tasting', { missing: 'wine' }],
	['halloween party', { missing: 'Halloween' }],
	['Easter brunch', { missing: 'Easter' }],
	['karaoke night', { missing: 'karaoke' }],
	['poker night', {}],
	['asdf qwer zxcv', { vague: true }],
	['party', { vague: true }],
	['', { vague: true }],
	['🎉🎉🎉', { vague: true }],
	['生日聚会', { vague: true }],
	['a party for us at 5 pm on June 5', { vague: true }],
	['<script>alert(1)</script>', { vague: true }],
	['((((([[[', { vague: true }]
];

test('there are enough sentences', () => {
	expect(sentences.length).toBeGreaterThanOrEqual(150);
	expect(new Set(sentences.map(([s]) => s)).size).toBe(sentences.length);
});

for (const [sentence, expected] of sentences) {
	test(`"${sentence}"`, () => {
		const { ranked, fits, missing, wish } = match(sentence);
		expect(ranked).toHaveLength(catalog.length);
		const got: Expected = { top: ranked[0].design.id, title: wish.texts.title, heading: wish.texts.heading, color: ranked[0].colorway, missing: missing[0] };
		const { vague, ...wanted } = expected;
		expect(got).toMatchObject(wanted);
		expect(fits).toBe(!vague && !expected.missing);
		// Never a name or number out of thin air.
		for (const name of wish.names) expect(sentence.toLowerCase()).toContain(name.toLowerCase());
	});
}
