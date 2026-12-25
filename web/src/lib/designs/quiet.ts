// Some sentences come from people who have lost someone, or who are ill,
// divorced or out of work. They must never get a joke, a birthday or an age.
// So this is looked at before anything else, and in doubt the answer is a
// quiet one: a cheerful host loses little by it, a grieving one a great deal.
//
// All text is lowercase and without accents here, as plainText makes it.

const any = (...parts: string[]) => new RegExp(`(?<![a-z'])(?:${parts.join('|')})(?![a-z])`);

const kin = `(?:dad|daddy|father|papa|pop|pops|mom|mum|mummy|mommy|mother|mama|grandma|grandmother|gran|granny|nan|nana|nanna|grandpa|grandad|granddad|grandfather|gramps|son|daughter|baby|child|husband|wife|partner|brother|sister|twin|uncle|aunt|auntie|cousin|nephew|niece|friend|boss|teacher|neighbou?r|colleague|parents)`;
const pet = `(?:dog|cat|puppy|kitten|horse|pony|rabbit|bunny|hamster|parrot|pet|hound)`;

/** Cheerful uses of sad words. They go before the rest is read. */
const cheerful = [
	any('memorial day', 'memorial (?:park|stadium|field|gym|library|cent(?:er|re)|coliseum|pool|arena|rink|weekend)'),
	any('wake[- ]?up', 'wake ?board\\w*', 'wake ?surf\\w*', 'wake (?:me|us|the (?:kids|neighbou?rs|house))'),
	any('death star', 'death by chocolate', 'death metal', 'death valley', 'murder (?:mystery|party|dinner|on the|at the)', '(?:soiree|diner) meurtres?', 'krimi ?dinner'),
	any('walking dead', 'grateful dead', 'evil dead', 'red dead', 'drop dead', 'dead sea', 'dead poets?', 'playing dead', 'die hard', 'to die for', '(?:is|are|am|re|m) dying (?:to|for)', 'dying to', 'killed it', 'killing it'),
	any('(?:weight|hair|fat) loss', '(?:made|match) in heaven', 'to remember', 'remember when', 'tribute (?:band|act|show|concert)', 'rip[- ](?:roaring|curl|tide)', 'let (?:it|her) rip', 'fired up', '(?:wood|stone|coal)[- ]?fired', 'stroke of midnight', 'the ashes (?:cricket|series|test|match)', 'cricket ashes'),
	any('lost (?:my|his|her|a|their) (?:first |front |baby |last )*(?:tooth|teeth|way|keys|bet)', '(?:new|our|their) (?:new )?life together', 'remember to', 'recordando los (?:\\d+|sesenta|setenta|ochenta|noventa)\\w*'),
	any('enterrement de (?:la )?vie', 'mort de rire', 'tete de mort', 'mort(?:o|a|i) (?:di|dal) ridere', 'muertos? de risa', 'weinend vor lachen', 'customer service', 'room service', 'self service', 'service for \\d+')
];

/** With Halloween about, graves and the dead are decoration. */
const halloween = any('halloween', 'zombies?', 'haunted', 'spooky', 'trick or treat', 'vampires?', 'costume');
const props = any('dead', 'undead', 'graves?', 'graveyards?', 'cemetery', 'tomb(?:stone)?s?', 'coffins?', 'death', 'skeletons?', 'corpses?', 'ghosts?', 'funeral');

const loss = [
	// English
	any(
		'memorial\\w*', 'in (?:\\w+ )?memory', '(?:loving|fond|living|blessed) memory', 'memor(?:y|ies) of', 'in memoriam', 'remember(?:ing|ance)?', 'commemorat\\w*', 'tribute',
		'celebrat\\w* (?:of |the |his |her |their |our |\\w+\'?s? ){0,4}(?:life|lives)', '(?:life|lives) (?:celebration|well lived)', 'honou?r\\w* (?:the |his |her |their )?(?:life|late|fallen|memory)',
		'funerals?', 'burial', 'bur(?:y|ied|ying)', 'interment', 'cremat\\w*', 'ashes', 'urn', 'wake', 'visitation', `viewing (?:for|of) (?:my |our |the )?${kin}`, 'graves?', 'graveside', 'graveyard', 'cemetery', 'headstone', 'tombstone', 'coffin', 'casket',
		'shiva', 'yahrzeit', 'yartzeit', 'kaddish', 'janaza\\w*', 'chehlum', 'chautha', 'shraddh\\w*', 'homegoing', 'home[- ]going', 'repast', 'requiem', 'eulogy', 'obituary', 'condolences?',
		'mourn\\w*', 'grie(?:f|v\\w*)', 'bereave\\w*', 'widow\\w*', 'pass(?:ed|ing|es)? away', 'passed on', 'passed (?:last|this|in|on|suddenly|peacefully|recently|unexpectedly)', '(?:since|after|before) (?:\\w+ ){0,3}passed', `${kin} passed`, '(?:his|her|their|\\w+\'?s) passing', 'passing of',
		'died', 'dies', '(?:to|will|may|might|would) die', 'dying', 'dead', 'deaths?', 'deathly', 'deceased', 'departed', 'killed', 'suicide', '(?:took|taken) (?:his|her|their) own li(?:fe|ves)', '(?:who|that) (?:fell|perished)', 'minyan', 'overdose[sd]?', 'murder\\w*', 'drowned', 'laid to rest', 'lay (?:\\w+ ){1,3}to rest', 'final (?:rest\\w*|goodbye|farewell)', 'last (?:goodbye|farewell|respects)', 'pay(?:ing)? (?:our|my|your|their)? ?respects',
		'rest in (?:peace|power)', 'rests? easy', 'r ?i ?p', 'gone too soon', '(?:is|are|s) gone', 'gone (?:now|but|forever)', '(?:not|no longer|isn\'?t|aren\'?t) (?:here )?with us', 'taken from us', 'left us', 'lost (?:his|her|their|the) (?:battle|fight|life)', 'lost (?:my|our|him|her|them|his|a) ?(?:beloved |dear |little |sweet |wonderful |old )*' + `(?:${kin}|${pet})?(?! (?:job|way|tooth|teeth|keys|bet|weight))`, `loss of`, 'our loss', 'infant loss', 'pregnancy loss', 'baby loss', 'child loss', 'losing (?:my|our|a|him|her|them)',
		`(?:my|our|the|his|her|their|\\w+'?s) late (?:\\w+ )?${kin}`, 'late (?:husband|wife|father|mother|grandmother|grandfather|great \\w+)', 'would(?:\'?ve| have) (?:been|turned|celebrated|loved)', 'would (?:be|now be|turn|be turning)', 'forever \\d+', '(?:first|1st|\\d+|one|two|three|five|ten) (?:\\w+ )?(?:year|month|christmas|birthday|holiday|thanksgiving)s? without', 'without (?:him|her|them|dad|mom|mum|grandma|grandpa|nana)', 'since (?:we|i) lost',
		'(?:in|to|from|up in) heaven', 'heavenly birthday', 'angel (?:baby|babies|day|date|birthday)', 'angelversary', '(?:earned|gained|got|grew) (?:his|her|their) wings', 'still ?born', 'still ?birth', 'miscarr\\w*', 'rainbow bridge', 'put (?:\\w+ ){0,3}(?:to sleep|down)', '(?:candlelight|candle|prayer) (?:vigil|circle|service)', 'vigil', 'moment of silence', '(?:balloon|lantern|dove|butterfly) releases?', 'pray(?:ers|ing)? for', 'mass for', 'fallen (?:soldiers?|heroes|officers?|firefighters?)', '(?:church |chapel )?service for (?:my |our |the |dear )?' + `(?:${kin}|[a-z]+)`, 'victims?', 'miss(?:ing)? (?:him|her|them|you)(?: so)?', 'dearly missed', 'sadly missed', 'goodbye to (?:my |our |dear |sweet )*' + `(?:${kin}|${pet})`, `(?:goodbye|farewell) (?:party )?(?:to|for) (?:my |our |dear |old |sweet )*${pet}`, 'day of the dead', 'all souls'
	),
	// What people say instead: a year without someone, what he would have been,
	// what she loved, the last evening together.
	any(
		`(?:without|sin|sans|senza|sem|ohne|zonder|bez) (?:my |our |mi |mis |mon |ma |notre |il |la |lo |nostr[oa] |o |a |meu |minha |mein\\w* |unser\\w* |onze |mijn |mojego |mojej |naszej |naszego )?(?:${kin}|him|her|them|el|ella|lui|lei|elle|toi|te|ti|ihn|dich|euch|hem|haar|jou|ele|ela|voce|niego|niej|ciebie|papa|mama|papi|mamie|maman|pepe|meme|abuel[oa]|nonn[oa]|babbo|avo|vo|pai|mae|opa|oma|vater|mutter|taty|mamy|babci|dziadka)`,
		'(?:years?|months?|christmas|anos?|mes(?:es)?|ans?|annees?|mois|ann[oi]|mes[ei]|jahre?|monate?|jaar|maand\\w*|rok|lata|lat) (?:\\w+ ){0,2}(?:without|sin|sans|senza|sem|ohne|zonder|bez)',
		'(?:year|years|month|months|weeks) since', 'would (?:have|love|not want|want)', '(?:he|she|they)\'?d (?:have|be|love|want)', 'ware (?:heute|jetzt|dieses|nun|am)', '(?:aurait|auraient|tendria|habria|avrebbe|teria|faria|ware|zou|mialby|mialaby|bylby|bylaby)(?: \\w+){0,2} \\d+', 'aurait', 'habria', 'avrebbe',
		'(?:he|she|who|they|that) (?:always |so |really |just |dearly )?(?:loved|adored|was|were|used to|taught|gave|built|made us)', '(?:he|she) (?:has|had) (?:only )?(?:\\w+ )?(?:days|weeks|months)', '(?:il|elle|qui) (?:aimait|adorait|etait)', 'le (?:gustaba|encantaba)', 'amava', 'adorava', 'liebte', 'hield van', 'kochal\\w*', 'uwielbial\\w*',
		'(?:one |a |our |his |her |their |in (?:his|her|their) |the )?(?:last|final) (?:\\w+ )?(?:evening|supper|meal|weeks|days(?! of (?:school|summer|class|term|camp))|months|party|dinner|christmas|birthday|dance|chapter|time|visit|journey)', 'letzte\\w* (?:abend|mal|tage|wochen|reise|fest|essen|weihnachten)', 'dernier\\w* (?:soiree|soir|fois|jours|repas|voyage|adieu|noel)', 'ultim[oa]s? (?:cena|noche|dias?|vez|fiesta|viaje|sera|volta|giorni|festa|viaggio|jantar|noite)', 'laatste (?:avond|keer|dagen|weken|feest|reis|etentje)', 'ostatni\\w*', 'while (?:he|she|they|we) still can',
		'(?:we|i|they|she|he|who|have|has|had|\'ve)(?: have| had| just)? lost(?! (?:\\w+ )?(?:weight|game|match|season|bet))', 'verloren', 'perdu(?:s|e|es)?', 'perduto', 'pers[oaie] (?:il|la|un|una|i)', 'never (?:came|come|made it) home', 'born (?:sleeping|too soon|asleep)', '\\w+\'s life', '(?:her|his|their) life', 'a life',
		'(?:our|my|notre|nos|mon|unser|nuestr[oa]|nostr[oa]|onze?|nosso|nasz) (?:little |petit |kleiner |piccolo |lieve |maly )?(?:angels?|ange|engel(?:tje)?|angelito|angel(?:o|a)|anjo|aniolek)', 'too soon', 'story about (?:him|her)', 'stories (?:about|of) (?:him|her)', '(?:remember|recordar|se souvenir|rappeler)',
		'despedi(?:mos|r|rnos|rse) (?:a|de)', 'salutare (?:il |la |lo |l )?(?:nonn[oa]|babbo|mamma|papa|zi[oa]|amic[oa])', '(?:dire )?(?:adios|adieu|addio|adeus|vaarwel|farvel)', 'au revoir (?:a|pour)', '(?:40|forty) days', 'in (?:his|her|their) (?:honou?r|name)', 'fought (?:so |very )?(?:hard|bravely)', '(?:say|saying) (?:our |my |a |one last |final )*(?:bye|goodbyes?|farewell)s?', 'could(?:n\'t| not) (?:have|be here|stay)', 'no pudo', 'partida de', 'dolor', 'nous manqu\\w*', 'manques?', 'kerzen? (?:anzunden|fur)', 'verabschied\\w*', "se n'?e andat[oaie]", '(?:he|she) always', 'plant(?:ing)? a (?:rose|tree) for', 'open casket', 'sad', 'triste', 'traurig\\w*', 'verdrietig', 'smutn\\w*'
	),
	// Spanish
	any('velorio', 'velatorio', 'velacion', 'entierro', 'sepelio', 'funeral(?:es)?', 'funerari[oa]', 'novenario', 'novena', 'luto', 'duelo', 'fallec\\w*', 'difunt[oa]s?', '(?:en|a la) memoria', 'in memoriam', 'homenaje', 'recordando', 'recordar a', 'muri(?:o|eron)', 'murieron', 'muert[eoa]s?', 'morir', 'qepd', 'q ?e ?p ?d', 'descans[ea]n? en paz', 'en paz descanse', 'cenizas', 'perdida de', 'perdi(?:mos|o)?', 'partio', 'panteon', 'cementerio', 'pesame', 'condolencias', 'ultimo adios', 'misa (?:por|de (?:difuntos|cuerpo|aniversario|un|mes|ano|honor|despedida))', '(?:en|desde) el cielo', 'habria cumplido', 'cumpliria', 'ya no esta', 'nos dejo', 'aborto', 'viud[oa]'),
	// French
	any('obseques', 'funerailles', 'enterrement', 'enterrer', 'inhumation', 'incineration', 'cremation', 'crematorium', 'deces', 'deced\\w*', 'defunt\\w*', 'deuil', '(?:en|a la|a sa|in) memoire', 'hommage', 'morte?s?', 'mourir', 'disparu\\w*', 'disparition', 'cendres', 'repos\\w* en paix', 'condoleances', 'veillee(?! de noel)', 'recueillement', 'fausse couche', 'messe (?:pour|en|de requiem|du souvenir|des defunts|anniversaire)', 'cimetiere', '(?:nous|l|m)[\' ]?(?:a|ont|avez) quitte\\w*', 'parti(?:e)? trop tot', 'au ciel', 'aurait (?:eu|fete)', 'veu(?:f|ve)', 'mort-ne\\w*', 'souvenir de', 'perdu (?:notre|mon|ma|son|sa)', 'pompes funebres'),
	// German
	any('beerdig\\w*', 'begrabnis\\w*', 'bestattung\\w*', 'beisetzung\\w*', 'trauer\\w*', 'leichenschmaus', 'verstorben\\w*', 'gestorben', 'verstarb', 'starb', 'sterb\\w*', 'todes\\w*', '(?:der|dem|den|nach|vom|zum) tod', 'tod (?:von|meine\\w*|unsere\\w*|des|der)', '(?:ist|sind) tot', 'toten\\w*', 'gedenk\\w*', 'gedachtnis\\w*', '(?:zum|im|in) andenken', 'erinnerung an', 'in erinnerung', 'abschiednahme', 'abschied nehmen', 'abschied von', 'letzte\\w* (?:geleit|abschied|ruhe|gruss)', 'beileid\\w*', 'kondolenz\\w*', 'ruhe in frieden', 'asche', 'urne\\w*', 'fehlgeburt\\w*', 'totgeburt', 'sternenkind\\w*', 'verloren haben', '(?:haben|habe) (?:\\w+ ){1,3}verloren', 'verlust', 'friedhof', 'im himmel', '(?:ware|hatte) (?:\\w+ ){0,4}(?:geworden|gefeiert)', 'witwe\\w*', 'nicht mehr (?:bei|unter|da)', 'von uns gegangen', 'jahrzeit', 'seelenamt'),
	// Italian
	any('funeral[ei]', 'esequie', 'lutto', 'defunt[oaie]', 'scompars[oaie]', 'mort[oaie]', 'morire', 'mori', 'decedut[oa]', 'decesso', 'in (?:memoria|ricordo)', 'nel ricordo', 'memoria d\\w+', 'ricordando', 'ricordare', 'suffragio', 'veglia', 'trigesimo', 'ripos[ai] in pace', 'ceneri', 'condoglianze', 'cordoglio', 'sepoltura', 'tumulazione', 'cimitero', 'ultimo saluto', 'ci ha lasciat[oi]', 'che non c\'?e piu', 'in cielo', 'avrebbe compiuto', 'vedov[oa]', 'perso (?:mio|mia|il nostro|la nostra|nostr[oa])'),
	// Portuguese
	any('velorio', 'enterro', 'sepultamento', 'funeral', 'cremacao', '(?:setimo|7o|trigesimo) dia', 'luto', 'falec\\w*', '(?:em|a|in) memoria', 'memoria d[oae]s?', 'homenagem', 'morte', 'mort[oa]s?', 'morreu', 'morrer\\w*', 'descanse em paz', 'cinzas', 'condolencias', 'pesames', 'eternas? saudades?', 'saudades? eternas?', 'missa (?:de|por|em|pelo|pela)', 'no ceu', 'faria \\d+', 'viuv[oa]', 'perdemos', 'cemiterio', 'ultimo adeus'),
	// Dutch
	any('begrafenis\\w*', 'begraven', 'uitvaart\\w*', 'crematie\\w*', 'overled\\w*', 'overlijden\\w*', 'gestorven', 'sterf\\w*', 'stierf', 'herdenk\\w*', 'herinnering aan', 'rouw\\w*', 'condoleance\\w*', '(?:ter )?nagedachtenis', 'afscheid (?:van|nemen)', 'afscheidsdienst', 'dood', 'dode', 'doden', 'miskraam', 'stilgeboren', 'stille tocht', 'sterrenkind\\w*', 'as (?:van|verstrooi\\w*|uitstrooi\\w*)', 'uitstrooi\\w*', 'rust (?:zacht|in vrede)', 'in de hemel', 'zou (?:\\w+ ){0,3}(?:geworden|zijn)', 'weduw\\w*', 'er niet meer', 'verloren hebben', 'begraafplaats', 'koffietafel', 'laatste (?:groet|eer|rustplaats)'),
	// Polish
	any('pogrzeb\\w*', 'stypa', 'stype', 'zalob\\w*', 'zmarl\\w*', 'smierc\\w*', 'umarl\\w*', 'umrzec', 'msz[aey] (?:za|zalobn\\w*|swiet\\w*|sw)', 'wieczn\\w*', 's(?:wietej|\\.?) ?p(?:amieci|\\.)', '(?:ku|w|sw) pamieci', 'pamieci', 'wspomnieni\\w*', 'prochy', 'prochow', 'kondolencj\\w*', 'poron\\w*', 'cmentarz\\w*', 'czuwani\\w*', 'pozegnani\\w*', 'pozegnac', 'zadusz\\w*', 'w niebie', 'odszedl', 'odeszla', 'skonczyl(?:by|aby)', 'wdow\\w*', 'straci\\w*'),
	// A few words of others
	any('begravning', 'begravelse', 'minnesstund', 'mindesammenkomst', 'cenaze\\w*', 'mevlit', 'mevlut', 'taziye', 'vefat', 'inmormantare', 'parastas', 'temetes', 'pohreb\\w*'),
	/похорон|поминк|памят|пам'ят|умер|помер|смерт|葬|追悼|告[别別]式|偲ぶ|お別れ|法事|故人|장례|추모|عزاء|جنازة|وفاة|ذكرى|שבעה|אזכרה|הלוויה|κηδεια|μνημοσυνο/
];

/** After a ceremony, which can also be a wedding. */
const ceremony = any(
		'(?:after|following|before) the (?:service|ceremony|church|mass)', '(?:apres|pour|avant) la (?:ceremonie|messe|cremation)', '(?:despu?es|antes) de la (?:misa|ceremonia)', 'dopo la (?:chiesa|messa|cerimonia)', 'depois da (?:missa|cerimonia|igreja)', 'nach (?:der|dem) (?:messe|kirche|gottesdienst)', 'na de (?:dienst|kerk)', 'po mszy', 'gottesdienst'
);
const wedding = any('wedding', 'boda', 'mariage', 'hochzeit', 'matrimonio', 'casamento', 'bruiloft', 'slub\\w*', 'baptism', 'christening', 'bautizo', 'bapteme', 'taufe', 'battesimo', 'batizado', 'communion', 'comunion', 'quince\\w*', 'graduation');

/** Illness, separation, work lost, and other hard times. */
const hardship = [
	any(
		'cancer', 'tumou?r', 'leuk(?:a?emia|amie)', 'chemo\\w*', 'chimio\\w*', 'quimio\\w*', 'radiotherapy', 'diagnos\\w*', 'illness\\w*', 'ill', 'sick', 'sickness', 'terminal(?:ly)?', 'hospice', 'hospiz', 'palliative?\\w*', 'in (?:the )?(?:hospital|icu|nicu)', 'surgery', 'transplant', 'dementia', 'alzheimer\\w*', 'parkinson\\w*', 'had a stroke', '(?:after|since) (?:\\w+ )?(?:stroke|heart attack|accident)', 'in a coma', 'get well', 'medical bills?', 'rehab', 'sober', 'sobriety', 'addict\\w*', 'relapse',
		'divorc\\w*', 'separat(?:ed|ion|ing)', 'break ?-?up', 'broke up', '(?:the|our|my|their) split', 'split up', 'splitting up', 'jail', '(?:prison|jail) sentence', 'foster\\w*', 'broken (?:heart\\w*|marriage)', 'heart ?broken', 'custody', 'laid off', 'lay ?-?offs?', 'redundan\\w*', 'lost (?:my|his|her|their|our) (?:job|home|house)s?', '(?:was|were|been|got|being) let go', 'let go (?:from|of (?:my|his|her) job)', 'got fired', 'was fired', 'been fired', 'getting fired', 'unemploy\\w*', 'out of work', 'job loss', 'bankrupt\\w*', 'foreclos\\w*', 'evict\\w*', '(?:closing|shutting) down', 'out of business', '(?:marriage|relationship) (?:is|was) over', '(?:plant|factory|shop|store|office|restaurant|cafe|pub) (?:shuts?|closes?|is shut\\w*|closed)', '(?:is|are) closing', 'closing (?:for good|its doors|party|after)', 'last day (?:of|at) (?:the|our) (?:shop|store|company|factory|restaurant)',
		'abuse\\w*', 'violence', 'assault\\w*', 'survivors?', 'infertil\\w*', 'ivf', 'support (?:group|evening|circle|meeting|night)', 'depression', 'burn ?-?out', 'refugees?', 'relief (?:fund|effort|concert|dinner)', '(?:flood|fire|storm|earthquake|hurricane|tornado) (?:victims|relief|survivors)', '(?:house|home) (?:burned|burnt|fire)', '(?:hard|tough|difficult|rough|dark|sad) (?:times?|years?|months?|days?|occasion)', 'out of prison', 'deport\\w*'
	),
	any(
		'enferm[oa]s?', 'enfermedad', 'divorci\\w*', 'separacion', 'despidieron', '(?:fui|estoy|esta|fue) despedid[oa]', 'sin trabajo', 'malade?s?', 'maladie', 'licencie\\w*', 'licenciement', 'chomage', 'separation', 'krebs\\w*', 'krank', 'kranken?', 'krankheit', 'scheidung\\w*', 'geschieden', 'trennung\\w*', 'kundigung', 'gekundigt', 'entlassen', 'entlassung', 'arbeitslos\\w*',
		'cancro', 'tumore', 'malat[oaie]', 'malattia', 'divorzi\\w*', 'licenziat\\w*', 'licenziamento', 'doen(?:ca|te)s?', 'demitid[oa]s?', 'demissao', 'desemprego', 'kanker', 'ziek', 'zieke', 'ziekte', 'ziekenhuis', 'scheiding', 'gescheiden', 'ontslag\\w*', 'ontslagen', 'nowotwor\\w*', 'chorob\\w*', 'choruj\\w*', 'rozwod\\w*', 'rozstani\\w*', 'zwolnieni\\w*', 'zwolnion\\w*', 'bezroboc\\w*'
	)
];

// Hands shake, too. These are long enough to know them with a letter wrong.
const spelled = ['funeral', 'memorial', 'memoriam', 'cremation', 'miscarriage', 'stillborn', 'remembrance', 'condolences', 'bereavement', 'cemetery', 'divorce', 'hospice', 'grieving', 'mourning', 'obseques', 'beerdigung', 'begrafenis', 'enterrement', 'trauerfeier'];
const alike = new Set(['general', 'funnel', 'numeral', 'memories', 'memorable', 'creation', 'morning', 'mornings', 'evening', 'greeting', 'giving', 'diverse', 'service', 'remember', 'materiel', 'material', 'warning', 'moaning', 'journal']);

/** Reports whether a sentence, as plainText gives it, asks for a quiet card. */
export function needsQuiet(sentence: string, typos: (a: string, b: string, most: number) => number): boolean {
	// "l'enterrement" and "dell'amico" are two words each, "I'll" is not "ill".
	const apart = sentence.replace(/(?<![a-z])(l|d|qu|c|n|m|s|j|all|dell|nell|un)'(?=[a-z]{2})/g, '$1 ');
	let text = ` ${apart.replace(/[–—]/g, '-').replace(/[^\p{L}\p{N}'\s-]+/gu, ' ').replace(/\s+/g, ' ')} `;
	for (const words of cheerful) text = text.replace(new RegExp(words, 'g'), ' ');
	if (halloween.test(text)) text = text.replace(new RegExp(props, 'g'), ' ');
	if (ceremony.test(text) && !wedding.test(text)) return true;
	// "1941 - 2026" is a life. Two years in a row are a school year.
	const [, from, to] = /(?<!\d)((?:19|20)\d\d) ?- ?((?:19|20)\d\d)(?!\d)/.exec(text) ?? [];
	if (Number(to) - Number(from) > 1) return true;
	if (loss.some((words) => words.test(text)) || hardship.some((words) => words.test(text))) return true;
	return text
		.split(/[\s-]+/)
		.some((word) => word.length >= 7 && !alike.has(word) && spelled.some((right) => word[0] === right[0] && typos(word, right, 1) <= (right.length < 7 ? 0 : 1)));
}
