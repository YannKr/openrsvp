// Which passphrases a host may choose. Somebody with the database can try out
// guesses, so what everybody tries first is refused. The random one that the
// page suggests does not go through this.

const common = new Set(
	(
		'password passwort passwords passphrase motdepasse wachtwoord contraseña secret geheim letmein welcome willkommen admin login user test ' +
		'qwerty qwertz azerty asdf zxcvbn iloveyou love dragon monkey master princess sunshine shadow superman batman football baseball soccer ' +
		'hello hallo happy birthday geburtstag party wedding hochzeit christmas summer winter spring autumn sommer herbst frühling ' +
		'one two three four five six seven eight nine ten eleven twelve eins zwei drei vier fünf sechs sieben acht neun zehn ' +
		'monday tuesday wednesday thursday friday saturday sunday january february march april may june july august september october november december ' +
		'the and for you are our with this that correct horse battery staple'
	).split(' ')
);

const rows = ['abcdefghijklmnopqrstuvwxyz', '01234567890', 'qwertyuiop', 'qwertzuiop', 'azertyuiop', 'asdfghjkl', 'zxcvbnm', 'yxcvbnm'];

/** Whether the text is part of a row, such as "1234" or "lkjh", or one character again and again. */
const isRow = (text: string) => new Set(text).size === 1 || rows.some((row) => row.includes(text) || row.includes([...text].reverse().join('')));

const wordsOf = (text: string) => text.match(/\p{L}{3,}/gu) ?? [];

/** Takes out common words and rows also where they are part of something longer. */
function withoutCommon(text: string, refused: Set<string>): string {
	for (const word of refused) if (word.length > 3) text = text.replaceAll(word, '');
	for (let i = 0; i + 3 <= text.length; ) {
		let n = 3;
		if (!isRow(text.slice(i, i + n))) {
			i++;
			continue;
		}
		while (i + n < text.length && isRow(text.slice(i, i + n + 1))) n++;
		text = text.slice(0, i) + text.slice(i + n);
	}
	return text;
}

/** Says what is wrong with a passphrase, or nothing. */
export function passphraseProblem(passphrase: string, title: string): string {
	const plain = passphrase.normalize('NFKC').trim();
	const text = plain.toLowerCase();
	// Everybody can read the title.
	const refused = new Set([...common, ...wordsOf(title.normalize('NFKC').toLowerCase())]);

	const words = new Set(wordsOf(text).filter((word) => !refused.has(word) && !isRow(word)));
	if (words.size >= 4 && text.length >= 16) return '';

	const rest = withoutCommon(text, refused).replace(/\s/g, '');
	const different = new Set(rest).size;
	// Some scripts have no spaces between words, and each character says more.
	const dense = rest.match(/[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Thai}\p{Script=Lao}\p{Script=Khmer}\p{Script=Myanmar}]/gu) ?? [];
	if (dense.length >= 12 && new Set(dense).size >= 8) return '';

	// What a password manager makes.
	const kinds = [/\p{Ll}/u, /\p{Lu}/u, /\p{N}/u, /[^\p{L}\p{N}\s]/u].filter((kind) => kind.test(plain)).length;
	if (rest.length >= 14 && different >= 10 && kinds >= 3) return '';

	return 'This is too easy to guess. Use four or more uncommon words chosen at random, not from the title, or at least 16 mixed characters from a password manager.';
}
