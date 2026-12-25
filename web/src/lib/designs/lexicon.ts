// The words hosts use when they describe a party, in English and a few other
// languages. Everything is lowercase, without accents and in the singular.

const list = (words: string) => words.trim().split(/\s*,\s*|\s*\n\s*/);
const table = <T>(rows: Record<string, T>) =>
	new Map(Object.entries(rows).flatMap(([words, value]) => list(words).map((word) => [word, value] as const)));

/** Words that name an occasion. Longer phrases count before shorter ones. */
export const occasions = table<string[]>({
	'birthday, bday, b-day, birthday party, cumple, cumpleanos, anniversaire, geburtstag, kindergeburtstag, verjaardag, verjaardagsfeest, compleanno, aniversario de nascimento, fiesta de cumpleanos, birthday bash, 1st birthday, urodziny, fodelsedag, fodselsdag': ['birthday'],
	'kid, child, children, toddler, kiddo, little one, son, daughter, boy, girl, nino, nina, hijo, hija, enfant, fils, fille, kinder, sohn, tochter, zoon, dochter, bambino, bambina, figlio, figlia, filho, filha, menino, menina, niece, nephew, grandson, granddaughter, kindergeburtstag, kinderfeest, kinderfeestje': ['kids-birthday'],
	'baby shower, babyshower, baby sprinkle, sprinkle, gender reveal, mum to be, mom to be, mother to be, expecting, newborn, babyparty, babyborrel, baby, bebe, neonato, christening, baptism, bautizo, bapteme, taufe, doop, battesimo, batizado': ['baby-shower'],
	'wedding, wed, marriage, getting married, get married, marry, marrying, bride, groom, bridal, bridal shower, nuptial, boda, matrimonio, mariage, hochzeit, bruiloft, huwelijk, trouwen, trouwfeest, nozze, casamento, heiraten, rehearsal dinner, vow renewal, elopement, slub': ['wedding'],
	'engagement, engaged, engagement party, she said yes, he said yes, fiance, fiancee, betrothal, compromiso, fiancailles, verlobung, verloving, fidanzamento, noivado, proposal': ['engagement'],
	'anniversary, wedding anniversary, silver wedding, golden wedding, goldene hochzeit, silberhochzeit, bodas de oro, bodas de plata, noces d or, nozze d oro, aniversario de bodas, aniversario, anniversaire de mariage, hochzeitstag, jubilaum, jubileum, huwelijksverjaardag, trouwdag, anniversario': ['anniversary'],
	'quinceanera, quince, quinces, xv, xv anos, 15 anos, mis quince, quince anos, fifteenth birthday, sweet fifteen, sweet sixteen, sweet 16': ['quinceanera'],
	'graduation, graduate, grad, grad party, graduating, commencement, diploma, graduacion, remise des diplomes, abschluss, abschlussfeier, abi, abiball, afstuderen, diploma uitreiking, laurea, formatura, phd, degree, senior': ['graduation'],
	'christmas, xmas, x-mas, noel, navidad, weihnachten, weihnachtsfeier, kerst, kerstfeest, natale, natal, hanukkah, chanukah, diwali, eid, easter, pascua, paques, ostern, pasen, pasqua, thanksgiving, friendsgiving, halloween, holiday, new year, new years eve, nye, nochevieja, silvester, reveillon, oud en nieuw, capodanno, valentine, valentines day, st patrick, fourth of july, 4th of july, independence day, lunar new year, chinese new year, kwanzaa, ramadan, iftar, purim, passover, seder, carnival, mardi gras, festive, advent, winter solstice, santa': ['holiday'],
	'school, class party, classroom, teacher, pta, pto, back to school, prom, homecoming, school dance, field day, preschool, kindergarten, escuela, ecole, schule, einschulung, schulfest, schoolfeest, scuola, escola, science fair, spelling bee, open house': ['school'],
	'fundraiser, fundraising, charity, gala, benefit, auction, donation, donate, nonprofit, bake sale, raise money, recaudacion, beneficencia, collecte de fonds, wohltatigkeit, benefiz, goed doel, raccolta fondi, charity ball': ['fundraiser'],
	'dinner, dinner party, supper, potluck, brunch, lunch, luncheon, feast, tasting, wine tasting, cheese and wine, cocktail, cocktail party, high tea, afternoon tea, cena, almuerzo, comida, diner, dejeuner, abendessen, essen, etentje, borrel, pranzo, jantar, almoco, soiree, apero, aperitivo, fondue, murder mystery': ['dinner'],
	'bbq, barbecue, barbeque, bar-b-q, cookout, cook out, grill, grilling, braai, backyard party, block party, parrillada, barbacoa, asado, grillen, grillfest, grillparty, grigliata, churrasco, picnic, street party': ['bbq'],
	'housewarming, house warming, new home, new house, new apartment, new flat, new place, moving in, moved in, inauguracion, pendaison de cremaillere, cremaillere, einweihung, einweihungsparty, einzugsparty, nieuwe huis, nieuw huis, casa nueva, nuova casa, casa nova': ['housewarming'],
	'reunion, family reunion, class reunion, get-together, get together, gathering, family day, reunion familiar, familientreffen, familiedag, klassentreffen, riunione, catch up, homecoming': ['reunion'],
	'pool party, pool, swim, swimming, swim party, splash, piscina, piscine, schwimmbad, poolparty, zwembad, zwemfeest, waterpark, slip n slide, luau': ['pool'],
	'game, game night, board game, video game, gaming, gamer, arcade, poker, poker night, trivia, trivia night, quiz, quiz night, bingo, casino, chess, card game, juegos, jeux, spieleabend, spelletjesavond, giochi, dungeons and dragons, d&d, bunco, laser tag, escape room': ['games'],
	'sport, sports, soccer, football, basketball, baseball, tennis, golf, hockey, ice hockey, volleyball, rugby, cricket, super bowl, superbowl, tournament, watch party, tailgate, futbol, fussball, voetbal, calcio, futebol, running, marathon, race, gymnastic, bowling, skating, ice skating, skateboard, climbing, karate, cycling, playoff, world cup': ['sports'],
	'book club, bookclub, book, reading group, literary, author, poetry, club de lectura, club de lecture, buchclub, boekenclub, leesclub, club del libro, clube do livro, library, novel': ['book-club'],
	'retirement, retire, retiring, retired, farewell, leaving do, goodbye, going away, send off, jubilacion, retraite, depart a la retraite, ruhestand, rente, pensioen, pensionering, pensione, aposentadoria, bon voyage': ['retirement']
});

/** Words in other languages, slang and near-synonyms, with the English word that designs use. */
export const meanings = table<string>({
	'dinosaurus, dinosaurussen, dinosaurio, dinosaure, dinosaurier, dinosauro, dinossauro, dino, trex, t rex, tyrannosaurus, triceratop, brontosauru, raptor, stegosauru, jurassic, prehistoric': 'dinosaur',
	'cohete, fusee, rakete, raket, razzo, foguete, spaceship, rocketship, rocket ship, spacecraft': 'rocket',
	'espacio, espace, weltraum, weltall, ruimte, spazio, espaco, galaxy, cosmo, cosmic, outer space, universe, solar system, nasa': 'space',
	'astronauta, astronaute': 'astronaut',
	'estrella, etoile, stern, ster, stella, estrela, starry': 'star',
	'luna, lune, mond, maan, lua': 'moon',
	'mar, mer, meer, mare, zee, ocean, oceano, sea, under the sea, underwater, undersea, unterwasser, onderwater, seaside': 'ocean',
	'pulpo, pieuvre, poulpe, krake, inktvis, polpo, polvo': 'octopus',
	'sirena, sirene, meerjungfrau, zeemeermin, sereia': 'mermaid',
	'pez, poisson, fisch, vis, pesce, peixe': 'fish',
	'tiburon, requin, hai, haai, squalo, tubarao': 'shark',
	'ballena, baleine, wal, walvis, balena, baleia': 'whale',
	'playa, plage, strand, spiaggia, praia': 'beach',
	'unicornio, licorne, einhorn, eenhoorn, unicorno': 'unicorn',
	'princesa, princesse, prinzessin, prinses, principessa': 'princess',
	'caballero, chevalier, ritter, ridder, cavaliere': 'knight',
	'castillo, chateau, schloss, burg, kasteel, castello, castelo': 'castle',
	'dragon, drache, draak, drago, dragao': 'dragon',
	'pirata, pirate, pirat, piraat': 'pirate',
	'superheroe, superheld, supereroe, super hero, super heroe, hero': 'superhero',
	'hada, fata, fada, fairie': 'fairy',
	'mariposa, papillon, schmetterling, vlinder, farfalla, borboleta': 'butterfly',
	'flor, fleur, blume, bloem, fiore, floral, flowery, blossom, bloom, bouquet': 'flower',
	'rosa': 'rose',
	'jardin, garten, tuin, giardino, jardim': 'garden',
	'bosque, foret, wald, bos, foresta, floresta, wood, woodland': 'forest',
	'selva, jungle, dschungel, giungla': 'jungle',
	'animales, tier, dier, animale': 'animal',
	'perro, chien, hund, hond, cane, cachorro, doggy, pup, puppy, doggie': 'dog',
	'gato, katze, gatto, kitten, kitty': 'cat',
	'oso, orso, urso, teddy, teddy bear': 'bear',
	'leon, lowe, leeuw, leone, leao': 'lion',
	'zorro, renard, fuchs, vos, volpe, raposa': 'fox',
	'caballo, cheval, pferd, paard, cavallo, cavalo, pony, ponie': 'horse',
	'conejo, lapin, hase, konijn, coniglio, coelho, bunny, bunnie, hare': 'rabbit',
	'pajaro, oiseau, vogel, uccello, passaro': 'bird',
	'elefante, olifant, elefant': 'elephant',
	'jirafa, girafe, giraffa, girafa': 'giraffe',
	'mono, singe, affe, aap, scimmia, macaco': 'monkey',
	'granja, ferme, bauernhof, boerderij, fattoria, fazenda, barnyard, barn': 'farm',
	'tractor, traktor, trattore, trator': 'tractor',
	'tren, zug, trein, treno, trem': 'train',
	'coche, voiture, auto, carro, macchina, racecar, race car': 'car',
	'camion, lkw, lastwagen, vrachtwagen, digger, excavator, bulldozer, dump truck': 'truck',
	'avion, flugzeug, vliegtuig, aereo, aviao, airplane, aeroplane': 'plane',
	'bombero, pompier, feuerwehr, brandweer, pompiere, bombeiro, fire truck, firetruck, fire engine': 'firefighter',
	'circo, cirque, zirkus, big top': 'circus',
	'globo, ballon, luftballon, palloncino, balao': 'balloon',
	'confeti, konfetti, coriandoli, confete': 'confetti',
	'arcoiris, arc en ciel, regenbogen, regenboog, arcobaleno': 'rainbow',
	'magia, magie, zauber, magic, magical, wizard, witch, sorcerer, magician, zauberer': 'magic',
	'pastel, tarta, gateau, kuchen, torte, taart, torta, bolo, cupcake': 'cake',
	'te, tee, thee, tea': 'tea',
	'tea party, fiesta de te, teeparty, theekransje': 'tea party',
	'vino, vin, wein, wijn, vinho': 'wine',
	'musica, musique, musik, muziek, concert, band, dj': 'music',
	'bailar, baile, danse, danser, tanz, tanzen, dansen, ballo, danca, dancing, disco, dance party': 'dance',
	'bailarina, ballerine, balletto, ballerina': 'ballet',
	'futbol, fussball, voetbal, calcio, futebol': 'soccer',
	'nieve, neige, schnee, sneeuw, neve, snowy, snowflake, snowman, icy': 'snow',
	'invierno, hiver, wintertime, inverno': 'winter',
	'verano, ete, sommer, zomer, verao, summertime, summery': 'summer',
	'otono, automne, herbst, herfst, autunno, outono, fall': 'autumn',
	'primavera, printemps, fruhling, lente, springtime': 'spring',
	'patinaje, patinage, schlittschuh, schaatsen, pattinaggio, ice skating, skate, skater, skating, ice rink, figure skating': 'skating',
	'corona, couronne, krone, kroon, tiara': 'crown',
	'camping, campout, camp, glamping, tent, campfire, bonfire, smores': 'camping',
	'fiesta mexicana, taco, mexican, cinco de mayo, pinata': 'fiesta',
	'hawaiian, hawaii, luau, aloha, tiki, tropic': 'tropical',
	'cowboy, cowgirl, rodeo, wild west': 'western',
	'santa claus, christmas tree, christmas party, weihnachten, weihnachtsfeier, weihnacht, kerstfeest, navidad, noel, kerst, natale, natal, xmas': 'christmas',
	'pumpkin, spooky, haunted, ghost': 'halloween',
	'robot, roboter, robotic': 'robot',
	'art deco, gatsby, roaring twenties, 1920s, twenties, speakeasy, flapper': 'art deco',
	'elegante, elegant, classy, chic, black tie, formal, sophisticated, fancy, glamorous, glam': 'elegant',
	'boho, bohemian, rustic': 'boho',
	'minimalist, minimal, simple, modern': 'minimal',
	'retro, vintage, mid century, sixties, seventies, 60s, 70s, 80s, eighties, 90s, nineties': 'retro',
	'lago, lac, lake': 'lake',
	'montana, montagne, montagna, montanha, hiking, hike': 'mountain',
	'citron, zitrone, citroen, limone, limao, limon': 'lemon',
	'swimming, swim party, swimmer, swimming pool, splash, schwimmen, zwemmen, nadar, nager, piscina, piscine': 'swim',
	'barbecue, barbeque, bbq, bar-b-q, cookout, cook out, grilling, braai, parrillada, barbacoa, asado, grillen, grillfest, grillparty, grigliata, churrasco': 'bbq',
	'graduate, grad, graduating, commencement, graduacion, abschluss, laurea, formatura': 'graduation',
	'new years eve, nye, nochevieja, silvester, reveillon, oud en nieuw, capodanno, new year': 'new year',
	'super bowl, superbowl, tailgate, touchdown, quarterback': 'football',
	'libro, livre, buch, boek, livro, bookclub, novel': 'book',
	'bougie, vela, kerze, kaars, candela': 'candle'
});

/** Groups of things that go together, from the closest on. They only help to find the nearest design. */
export const families = [
	'ocean, octopus, mermaid, fish, shark, whale, coral, seahorse, turtle, dolphin, crab, beach, pirate, boat, ship, wave, shell, jellyfish, pool, submarine',
	'space, rocket, astronaut, planet, moon, star, alien, robot, comet, ufo, science',
	'dinosaur, dragon, jungle, volcano, monster, reptile, crocodile, lizard',
	'jungle, safari, lion, tiger, elephant, giraffe, monkey, zebra, zoo, animal, leopard, toucan, sloth, panda, hippo',
	'forest, fox, bear, deer, owl, rabbit, hedgehog, squirrel, mushroom, camping, fairy, animal, mountain, tree, raccoon',
	'farm, cow, pig, sheep, horse, chicken, tractor, barn, duck, goat, animal, llama, alpaca',
	'dog, cat, pet, animal, hamster, parrot',
	'unicorn, rainbow, fairy, magic, princess, castle, butterfly, mermaid, dragon, knight, crown',
	'flower, rose, garden, botanical, peony, wreath, leaf, butterfly, bee, spring, greenery, eucalyptus, lavender, wildflower, tulip, sunflower, daisy, bird',
	'car, truck, train, plane, tractor, construction, firefighter, bus, motorcycle, racing, police',
	'snow, winter, skating, penguin, ski, ice, christmas, polar bear, mountain, sled',
	'christmas, winter, snow, reindeer, gingerbread, holly, ornament, candle, santa',
	'soccer, football, basketball, baseball, tennis, hockey, trophy, golf, volleyball, running',
	'circus, clown, magic, carnival, balloon, confetti, tent, acrobat',
	'music, dance, disco, guitar, karaoke, piano, ballet, jazz, party',
	'tea party, tea, cake, cupcake, garden, picnic, ice cream, donut, candy, baking, cookie, sweet',
	'wine, cocktail, candle, cheese, dinner, champagne, pasta, pizza, sushi, food, cooking',
	'grill, bbq, picnic, summer, burger, sausage, watermelon, lemon, street, corn, backyard',
	'tropical, flamingo, pineapple, palm, beach, summer, cactus, luau, parrot, toucan, fiesta',
	'western, cactus, horse, desert, ranch, fiesta',
	'book, library, reading, moon, coffee, cozy, owl',
	'art deco, elegant, gold, gala, champagne, star, geometric, black',
	'new year, champagne, gold, disco, night, star, confetti, gala',
	'halloween, bat, ghost, moon, autumn, witch, leaf, cat',
	'autumn, leaf, pumpkin, harvest, thanksgiving, mushroom, forest',
	'superhero, city, comic, robot, ninja, police, firefighter',
	'game, arcade, dice, card, chess, robot, puzzle, pixel'
].map(list);

/** Colours by name. */
export const colors = table<string>({
	'red, rojo, rouge, rot, rood, rosso, vermelho, scarlet, cherry red': '#d3302f',
	'crimson, burgundy, wine red, maroon, bordeaux': '#7d1e33',
	'pink, rosa, rose, roze, rosado, blush, baby pink, light pink, dusty rose': '#f2a7b8',
	'hot pink, magenta, fuchsia, fuchsie': '#d9267c',
	'coral, salmon, corail': '#f4785f',
	'orange, naranja, oranje, arancione, laranja, tangerine': '#f0852d',
	'terracotta, rust, burnt orange, copper': '#b65a35',
	'peach, apricot, melocoton': '#f9bf95',
	'yellow, amarillo, jaune, gelb, geel, giallo, amarelo, lemon yellow, mustard': '#f3c433',
	'gold, golden, dorado, oro, dore, goud, dourado': '#d3a441',
	'rose gold': '#d79a8b',
	'green, verde, vert, grun, groen': '#3f8f53',
	'dark green, emerald, forest green, hunter green, bottle green': '#17523f',
	'mint, mint green, seafoam, minze, menthe, menta': '#9fd8c0',
	'sage, sage green, olive, olive green, eucalyptus green': '#94a47e',
	'lime, lime green, neon green': '#a5cf3a',
	'teal, turquoise, aqua, petrol, turquesa, turkis': '#259a98',
	'blue, azul, bleu, blau, blauw, blu, royal blue, cobalt': '#2f66b5',
	'light blue, baby blue, sky blue, pale blue, celeste, hellblau, lichtblauw': '#a5cfea',
	'navy, navy blue, dark blue, midnight blue, marine, dunkelblau, donkerblauw': '#1b2d55',
	'purple, violet, morado, lila, paars, viola, roxo, plum, purpura': '#7a4a9c',
	'lavender, lilac, lavande, lavendel, light purple, mauve': '#bda6dc',
	'black, negro, noir, schwarz, zwart, nero, preto': '#1a1a1a',
	'white, blanco, blanc, weiss, wit, bianco, branco, ivory, cream': '#fbf6ea',
	'silver, grey, gray, gris, plata, argent, silber, zilver, grau, grijs': '#b4b8bd',
	'brown, chocolate brown, marron, braun, bruin, marrone': '#7a5236'
});

const ordinal =
	'first, second, third, fourth, fifth, sixth, seventh, eighth, ninth, tenth, eleventh, twelfth, thirteenth, fourteenth, fifteenth, sixteenth, seventeenth, eighteenth, nineteenth';
const cardinal =
	'one, two, three, four, five, six, seven, eight, nine, ten, eleven, twelve, thirteen, fourteen, fifteen, sixteen, seventeen, eighteen, nineteen';
/** Numbers written as words. */
export const numbers = new Map<string, number>([
	...list(ordinal).map((word, i) => [word, i + 1] as const),
	...list(cardinal).map((word, i) => [word, i + 1] as const),
	...list('twenty, thirty, forty, fifty, sixty, seventy, eighty, ninety, hundred').map((word, i) => [word, (i + 2) * 10] as const),
	...list('twentieth, thirtieth, fortieth, fiftieth, sixtieth, seventieth, eightieth, ninetieth, hundredth').map((word, i) => [word, (i + 2) * 10] as const),
	...list('uno, dos, tres, cuatro, cinco, seis, siete, ocho, nueve, diez').map((word, i) => [word, i + 1] as const),
	...list('un, deux, trois, quatre, cinq, six, sept, huit, neuf, dix').map((word, i) => [word, i + 1] as const),
	...list('ein, zwei, drei, vier, funf, sechs, sieben, acht, neun, zehn').map((word, i) => [word, i + 1] as const),
	...list('een, twee, drie, vier, vijf, zes, zeven, acht, negen, tien').map((word, i) => [word, i + 1] as const)
]);

/** Things people build a party around. Missing ones are worth a word to the host; any other unknown word is not. */
export const things = new Set([
	...new Set(meanings.values()),
	...families.flat(),
	...list(`bar mitzvah, bat mitzvah, communion, confirmation, llama, alpaca, sloth, koala, kangaroo, hedgehog, bee, ladybug, axolotl, ninja, mummy, vampire, zombie, detective, spy, chef, painter, art, craft, lego, slime,
		chocolate, coffee, beer, whiskey, sushi, taco, burger, popcorn, movie, cinema, film, theater, theatre, broadway, opera, karaoke, guitar, piano, violin, drum, jazz, salsa, tango,
		yoga, spa, makeup, fashion, sewing, knitting, photography, travel, paris, london, tokyo, new york, italy, japan, egypt, greece, rome, surf, sailing, fishing, hunting, kayak, ski, snowboard,
		motorcycle, monster truck, train, helicopter, hot air balloon, lighthouse, windmill, waterfall, sunset, sunrise, thunderstorm, volcano, anime, manga, wrestling, boxing, archery, fencing, badminton,
		ping pong, pickleball, skateboard, roller skate, trampoline, treasure, viking, samurai, gnome, elf, troll, giant, phoenix, griffin, swan, peacock, flamingo, owl, bat, spider, snake, frog, axolotl, dragonfly`)
]);

/** Moods, not things: no design has to name them. */
export const styles = new Set(list('elegant, minimal, retro, boho, simple, modern, magic, classic, cute, cozy, romantic, colorful, sweet, party, food, cooking, black, geometric, comic, city'));

/** Words that say nothing about the look. */
export const fillers = new Set(
	list(`a, an, the, of, for, with, and, or, in, on, at, to, my, our, your, his, her, their, its, it, is, are, be, will, we, i, us, you, he, she, they, this, that, some, all, very, really, so, too, but, from, by, as, into, over, up, out, no, not, just, also, please, want, need, like, love, lover, fan, would, looking, something, anything, kind, type, sort, style, theme, themed, color, colour, scheme, tone, look, design, invitation, invite, card, party, partie, parti, celebration, celebrate, celebrating, event, bash, bashes, do, fest, festival, fete, fiesta, feest, feestje, feier, festa, festinha, special, big, small, little, great, fun, funny, cute, nice, lovely, beautiful, cool, awesome, amazing, happy, surprise, year, old, age, turn, turning, turned, turns, day, night, evening, afternoon, morning, week, weekend, month, today, tomorrow, tonight, next, saturday, sunday, monday, tuesday, wednesday, thursday, friday, january, february, march, april, may, june, july, august, september, october, november, december, pm, am, oclock, noon, people, guest, person, after, since, until, before, during, there, here, then, watch, super, friend, family, neighbor, neighbour, colleague, coworker, team, office, work, home, house, place, backyard, park, street, outdoor, indoor, outside, inside, free, food, drink, bring, come, join, having, have, has, get, getting, make, new, best, wife, husband, mom, mum, dad, mother, father, grandma, grandpa, grandmother, grandfather, nana, papa, brother, sister, cousin, aunt, uncle, boss, partner, girlfriend, boyfriend, twin, who, what, when, where, how, about, around, near, lot, lots, plus, full, bit, more, much, many, set, let, go, going, time, long, late, early, every, each, other, own, colorful, colourful, bright, dark, light, pastel color, soft,
		un, una, unos, el, la, los, las, de, del, para, por, con, y, mi, su, nuestro, nuestra, en, al, que, es, ano, anos, cumple, le, les, des, du, et, pour, avec, mon, ma, mes, sa, son, ses, notre, au, aux, une, an, ans, fete, der, die, das, den, dem, ein, eine, einen, einer, fur, mit, und, mein, meine, meinen, meiner, unser, unsere, im, am, zum, zur, von, wird, jahr, jahre, alt, het, een, van, voor, met, mijn, onze, wordt, jaar, oud, il, lo, gli, per, mio, mia, nostro, nostra, di, del, della, compie, anno, anni, o, os, as, um, uma, do, da, com, meu, minha, seu, sua, faz, nosso, tema, theme, thema, motto, fait`)
);

/**
 * Ordinary words that are no typing errors, although they look like one of the
 * words above: "whole" is no whale.
 */
export const ordinary = new Set(
	`
	block grand about above across adults after again against almost alone along already also although always among another answer anyone anything apart area aren
	around arrive asked asking away back bake baked balcony basement basic because become before began begin behind being believe below beside best
	better between beyond board body both bottom bought bound break breakfast brief bright bring broad buddies build building built busy call called
	calling calm came cannot care carry case casual catch cause center centre certain chair chance change charge cheap check cheer cheerful choose chosen
	church classmates clean clear close closed cloth clothes club coming common community company complete corner cost could count couple course cousins
	cover coworkers create crowd dear decide decor deep delicious didn different dish doesn doing done door double down dozen dream dressed drink drive
	during each eager early easy eight either else empty enjoy enough entire equal even every everybody everyone everything exact example except excited
	expect extra face fact fair faith famous fast feel feeling feet fellow felt fence field fifth fill final finally find fine finger finish first five
	floor follow foot force form former fresh friendly friends front full funny further future gather general gentle gift gifts give given glad glass
	good grandparents grass great greet ground group grow grown grownups guess guests hair half hall hand handmade hands happen happily hard hasn hate
	haven head hear heard heavy held hello help here herself high hill hills himself hold holds hole hope hopefully host hosted hosting hotel hour hours
	however huge hundred hurry idea important include included informal inside instead intimate invite invited inviting itself join joined just keep kept
	kick kind kinda kitchen knew know known laid-back land large last lately later laugh lead learn least leave left less lesson letter level life lift
	like line list listen live living local loud loved lovely loves lower luck lucky main many mark mates matter maybe mean meet meeting member mention
	middle might mile mind mine minute miss moment money mostly move much must myself named names natural near nearby need needs neighbors never nice
	night nobody noise none normal nothing notice number obsessed often once only onto open order other others otherwise ourselves outside over overall
	owner page pair parents part party past patio people perfect perhaps person pick picked pictures piece pieces place places plain plan planned
	planning plans play played playful playing please plenty point possible pretty private probably proper proud public pull push quick quiet quite
	rather reach read ready real really reason recent relatives relax relaxed remember rest restaurant return right road rooftop room rooms round rule
	rules said same sandwich save saying seat second seem seen self send sense sent serious serve served seven several shall shape share sharp shirt shop
	short should shoulder show side sign silly simply since single sister size skin sleep slow small smile snack snacks soft some somebody someone
	something sometimes somewhere soon sorry sort sound speak special speech spend spent split spot stage stand start started starting starts stay step
	still stop store straight strange street strong stuff such suggest suit sunny support sure table take taken taking talk tall taste teach teen
	teenager teens tell terrace than thank thanks that their them themselves then there these thing things think third those though thought thousand
	three through throw time tiny title together told tons took toward town traditional treat tried trip trouble true trust trying turn twelve twenty
	type under understand unique until upon upscale used useful using usual usually valley value venue very view visit voice wait walk wall want wanted
	wants warm wasn watch ways wear wearing welcome well went were what whatever when where whether which while whimsical whole whose wide wild will wish
	wishes with within without woman women wonder wonderful word words work world worry worth would write wrong year years yesterday young younger your
	yours yourself
	`
		.trim()
		.split(/\s+/)
);

/** Holidays by name. A design suits one only when its own words name it. */
export const holidays = table<string>({
	'christmas, xmas, x-mas, x mas, noel, navidad, weihnachten, weihnacht, weihnachtsfeier, kerst, kerstmis, kerstfeest, kerstborrel, natale, natal, boze narodzenie, wigilia, christmas eve, christmas day, heiligabend, nochebuena, reveillon de noel': 'christmas',
	'halloween, all hallows eve, noche de brujas': 'halloween',
	'new year, new years, new years eve, nye, nochevieja, ano nuevo, silvester, neujahr, reveillon, nouvel an, oud en nieuw, capodanno, ano novo, sylwester': 'new year',
	'lunar new year, chinese new year, tet, seollal, spring festival': 'lunar new year',
	'easter, pascua, paques, ostern, pasen, pasqua, pascoa, wielkanoc': 'easter',
	'hanukkah, hanukah, chanukah, hannukah, hanuka': 'hanukkah',
	'kwanzaa, kwanza': 'kwanzaa',
	'diwali, deepavali, divali, dipawali': 'diwali',
	'holi': 'holi',
	'navratri, garba': 'navratri',
	'raksha bandhan, rakhi': 'raksha bandhan',
	'vaisakhi, baisakhi': 'vaisakhi',
	'onam': 'onam',
	'pongal': 'pongal',
	'eid, eid al fitr, eid al adha, eid mubarak, bayram, zuckerfest, suikerfeest, fete de l aid': 'eid',
	'ramadan, ramazan, iftar': 'ramadan',
	'nowruz, norooz, persian new year': 'nowruz',
	'vesak, wesak': 'vesak',
	'rosh hashanah': 'rosh hashanah',
	'yom kippur': 'yom kippur',
	'sukkot': 'sukkot',
	'purim': 'purim',
	'passover, pesach, seder': 'passover',
	'thanksgiving, friendsgiving, erntedank': 'thanksgiving',
	'valentine, valentines, valentine day, valentines day, galentine, galentines, san valentin, saint valentin, valentinstag, san valentino': 'valentine',
	'st patrick, saint patrick, st patricks, saint patricks, st paddy, st paddys': 'st patrick',
	'fourth of july, 4th of july, july 4th, july fourth, independence day': 'fourth of july',
	'juneteenth': 'juneteenth',
	'mardi gras, karneval, fasching': 'mardi gras',
	'cinco de mayo': 'cinco de mayo',
	'sinterklaas, st nicholas, nikolaus, mikolajki': 'st nicholas',
	'three kings, three kings day, reyes magos, dia de reyes, epiphany': 'three kings',
	'mid autumn, mid autumn festival, moon festival': 'mid-autumn festival',
	'oktoberfest': 'oktoberfest'
});

/** Holidays that people keep without alcohol. */
export const sober = new Set(['eid', 'ramadan', 'vesak']);

/** Words that take back the next one: "no kids", "ohne Ballons". */
export const negations = new Set(
	list(`no, not, without, never, nor, neither, except, minus, hate, hates, kein, keine, keinen, keiner, keinem, nicht, ohne, sin, sans, pas, senza, non, nao, sem, geen, niet, zonder, bez, nie, zadnych`)
);
/** Words between a negation and what it takes back. */
export const between = new Set(
	list(`a, an, the, any, another, more, your, typical, usual, too, very, really, just, one, of, want, like, need, into, wants, likes, for, un, une, una, uno, unos, unas, de, des, du, d, el, la, le, les, los, las, ein, eine, einen, einem, einer, een, quiero, queremos, veux, quero, voglio, fur, para, pour, with, stuff`)
);
