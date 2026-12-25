import { test, expect, type Page } from '@playwright/test';
import { Instance } from './instance.js';
import { answerParty, createParty, fillAnswer, openElsewhere, passphrase } from './pages.js';

let server: Instance;
// One for each test, because the server limits the requests from one address.
test.beforeEach(async () => void (server = await Instance.start()));
test.afterEach(async () => {
	await server?.stop();
	server?.remove();
});

const party = { title: 'Saturday at ours', place: '12 Garden Lane', description: 'Bring a towel' };
const row = (page: Page, name: string) => page.getByRole('listitem').filter({ hasText: name }).first();
const unlock = async (page: Page, secret = passphrase) => {
	await page.getByLabel('Passphrase').fill(secret);
	await page.getByRole('button', { name: 'Open', exact: true }).click();
};

/** Collects what the browser refuses to load or run. */
function violations(page: Page): string[] {
	const out: string[] = [];
	page.on('console', (m) => m.type() === 'error' && /Content.Security.Policy/i.test(m.text()) && out.push(m.text()));
	page.on('pageerror', (e) => out.push(String(e)));
	return out;
}

test('from the invitation to the guest list on another device', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const anna = await answerParty(browser, host.link, {
		name: 'Anna', diet: 'nuts', contact: '+32 470 00 00 00', note: 'So glad!', companion: { name: 'Ben', child: true, diet: 'vegan' }
	});
	await answerParty(browser, host.link, { name: 'Carl', status: "Can't make it" });

	// Anna opens the invitation again in the same browser and changes her mind.
	const refused = violations(anna.page);
	await anna.page.goto('about:blank');
	await anna.page.goto(host.link);
	await expect(anna.page.getByText('12 Garden Lane')).toBeVisible();
	await expect(anna.page.getByText('Anna: I\'ll be there')).toBeVisible();
	await anna.page.getByRole('button', { name: 'Change my answer' }).click();
	await expect(anna.page.getByPlaceholder('Name, if you know it')).toHaveValue('Ben');
	await expect(anna.page.getByPlaceholder('Diet or allergies').first()).toHaveValue('nuts');
	await fillAnswer(anna.page, { name: 'Anna B.', status: 'Maybe' });
	await anna.page.getByRole('button', { name: 'Send the change' }).click();
	await expect(anna.page.getByText('Your answer is on its way')).toBeVisible();
	expect(refused).toEqual([]);

	// Another device needs the passphrase, and a wrong one opens nothing.
	const page = await openElsewhere(browser, server, host.id);
	await expect(page.getByText('This server has 2 locked answers')).toBeVisible();
	await unlock(page, 'violet kettle under eight stairs');
	await expect(page.getByText('This passphrase does not open this event.')).toBeVisible();
	await expect(page.getByText('Anna')).toHaveCount(0);
	await unlock(page);
	await expect(row(page, 'Anna B.')).toContainText('Ben (child): vegan');
	await expect(row(page, 'Anna B.')).toContainText('+32 470 00 00 00');
	await expect(row(page, 'Anna B.')).toContainText('Maybe');
	await expect(row(page, 'Carl')).toContainText('Not coming');
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(page.getByLabel('Invitation link')).toHaveValue(host.link);

	const [file] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Download CSV' }).click()]);
	const csv = await new Response((await file.createReadStream()) as unknown as ReadableStream).text();
	expect(csv).toContain('"Ben","Maybe","Child","vegan","Anna B.","\'+32 470 00 00 00","So glad!"');

	// Locked again, the page has nothing to show.
	await page.getByRole('button', { name: 'Lock this page' }).click();
	await expect(page.getByText('Anna')).toHaveCount(0);
	await page.goto(`${server.url}/events`);
	await expect(page.getByRole('link', { name: /Saturday at ours.*2 locked answers/ }).first()).toBeVisible();
});

test('the recovery code opens the guest list and sets a new passphrase', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	await answerParty(browser, host.link, { name: 'Dora' });
	const page = await openElsewhere(browser, server, host.id);
	await page.getByRole('button', { name: 'I forgot the passphrase' }).click();
	await page.getByLabel('Recovery code').fill(host.code.slice(0, -1) + (host.code.endsWith('0') ? '1' : '0'));
	await page.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(page.getByText('typing mistakes')).toBeVisible();
	await page.getByLabel('Recovery code').fill(host.code.toLowerCase());
	await page.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'Choose a new passphrase' })).toBeVisible();
	const suggested = await page.getByTestId('passphrase').innerText();
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(row(page, 'Dora')).toBeVisible();

	const third = await openElsewhere(browser, server, host.id);
	await unlock(third);
	await expect(third.getByText('This passphrase does not open this event.')).toBeVisible();
	await unlock(third, suggested);
	await expect(row(third, 'Dora')).toBeVisible();
});

test('a server that swaps, replays, moves, invents or drops records is noticed', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const other = await createParty(browser, server, { ...party, title: 'Another one' });
	const [eva, finn] = [await answerParty(browser, host.link, { name: 'Eva' }), await answerParty(browser, host.link, { name: 'Finn' })];
	await answerParty(browser, other.link, { name: 'Stranger' });
	const slot = (own: string) => own.split('#1r.')[1].split('.')[0];
	const [a, b] = [slot(eva.own), slot(finn.own)];
	const read = (s: string) => server.sql('SELECT * FROM sealed_replies WHERE slot = ?', s)[0];
	const put = (s: string, seq: number | string, reply: string | number) => server.sql('UPDATE sealed_replies SET seq = ?, reply = ? WHERE slot = ?', seq, reply, s);
	const { page } = host;
	const reload = async () => {
		await page.getByRole('button', { name: 'Check again' }).click();
		await expect(page.getByRole('button', { name: 'Check again' })).toBeEnabled();
	};
	const alert = page.getByRole('alert');
	await reload();
	await expect(row(page, 'Eva')).toBeVisible();
	await expect(alert).toHaveCount(0);
	const [first, second] = [read(a), read(b)];

	// Swapped between two guests.
	put(a, 1, second.reply);
	put(b, 1, first.reply);
	await reload();
	await expect(alert).toContainText('2 answers cannot be opened');
	await expect(page.getByText('Eva')).toHaveCount(0);
	put(a, 1, first.reply);
	put(b, 1, second.reply);

	// An older answer in place of the change, as it was and as if it were new.
	await eva.page.getByRole('button', { name: 'Change my answer' }).click();
	await fillAnswer(eva.page, { name: 'Eva', status: "Can't make it" });
	await eva.page.getByRole('button', { name: 'Send the change' }).click();
	await expect(eva.page.getByText('Your answer is on its way')).toBeVisible();
	await reload();
	await expect(row(page, 'Eva')).toContainText('Not coming');
	const changed = read(a);
	put(a, 1, first.reply);
	await reload();
	await expect(alert).toContainText('shows an older answer');
	put(a, 3, first.reply);
	await reload();
	await expect(alert).toContainText('One answer cannot be opened');
	put(a, 2, changed.reply);

	// One character changed.
	put(a, 2, String(changed.reply).replace(/.$/, (c) => (c === 'A' ? 'Q' : 'A')));
	await reload();
	await expect(alert).toContainText('One answer cannot be opened');
	put(a, 2, changed.reply);

	// An answer of another event.
	const strange = server.sql('SELECT * FROM sealed_replies WHERE event_id = ?', other.id)[0];
	server.sql("INSERT INTO sealed_replies VALUES (?, ?, 1, ?, ?, 'x')", host.id, strange.slot, strange.reply, strange.guest_copy);
	await reload();
	await expect(alert).toContainText('One answer cannot be opened');
	await expect(page.getByText('Stranger')).toHaveCount(0);
	page.once('dialog', (d) => d.accept());
	await alert.getByRole('button', { name: 'Delete it' }).click();
	await expect(alert).toHaveCount(0);

	// Dropped.
	server.sql('DELETE FROM sealed_replies WHERE slot = ?', b);
	await reload();
	await expect(alert).toContainText('One answer that this browser saw before is missing');
	await page.getByRole('button', { name: 'I know why' }).click();
	await expect(alert).toHaveCount(0);

	// The invitation: an older one, a changed one, and one with other keys.
	const old = server.sql('SELECT details, rev FROM sealed_events WHERE id = ?', host.id)[0];
	await page.getByRole('button', { name: 'Edit' }).click();
	await page.getByLabel('Location').fill('34 New Street');
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('34 New Street')).toBeVisible();
	const guest = finn.page;
	const open = async () => {
		await guest.goto('about:blank');
		await guest.goto(host.link);
	};
	server.sql('DELETE FROM sealed_replies WHERE slot = ?', a);
	await open();
	await expect(guest.getByText('34 New Street')).toBeVisible();
	const set = (column: string, value: string | number) => server.sql(`UPDATE sealed_events SET ${column} = ? WHERE id = ?`, value, host.id);
	const now = server.sql('SELECT * FROM sealed_events WHERE id = ?', host.id)[0];
	set('details', old.details);
	await open();
	// The test has deleted this guest's answer too, which is a message of its own.
	await expect(guest.getByRole('alert').filter({ hasText: 'older version of the invitation' })).toBeVisible();
	const theirs = server.sql('SELECT * FROM sealed_events WHERE id = ?', other.id)[0];
	set('details', theirs.details);
	await open();
	await expect(guest.getByRole('alert')).toContainText('cannot be opened');
	set('keys', theirs.keys);
	await open();
	await expect(guest.getByRole('alert')).toContainText('other keys than the host');
	await expect(guest.getByLabel('Your Name')).toHaveCount(0);

	// The host cannot be led to use the keys of another event, and the list still
	// opens when only the invitation is broken.
	set('vault', theirs.vault);
	const elsewhere = await openElsewhere(browser, server, host.id);
	await expect(elsewhere.getByRole('alert')).toContainText('other keys than the host');
	await expect(elsewhere.getByLabel('Passphrase')).toHaveCount(0);
	set('keys', now.keys);
	set('vault', now.vault);
	await unlock(await reloaded(elsewhere));
	await expect(elsewhere.getByRole('alert')).toContainText('The invitation cannot be opened');
});

async function reloaded(page: Page): Promise<Page> {
	await page.reload();
	return page;
}

test('a cancelled event and a passed deadline take no answers', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const guest = await (await browser.newContext()).newPage();
	await guest.goto(host.link);
	await fillAnswer(guest, { name: 'Gus' });
	host.page.once('dialog', (d) => d.accept());
	await host.page.getByRole('button', { name: 'Cancel event' }).click();
	await expect(host.page.getByText('cancelled', { exact: true })).toBeVisible();
	await guest.getByRole('button', { name: 'Send my answer' }).click();
	await expect(guest.getByText('This event takes no more answers.')).toBeVisible();
	await guest.reload();
	await expect(guest.getByText('The host has cancelled this event.')).toBeVisible();
	await expect(guest.getByLabel('Your Name')).toHaveCount(0);

	host.page.once('dialog', (d) => d.accept());
	await host.page.getByRole('button', { name: 'Open event again' }).click();
	await expect(host.page.getByRole('button', { name: 'Cancel event' })).toBeVisible();
	host.page.once('dialog', (d) => d.accept());
	await host.page.getByRole('button', { name: 'Delete event' }).click();
	await expect(host.page).toHaveURL(/\/events$/);
	await guest.reload();
	await expect(guest.getByRole('alert')).toContainText('does not exist');
});

test('an answer survives a lost connection and a second tab', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const context = await browser.newContext();
	const page = await context.newPage();
	await page.goto(host.link);
	await fillAnswer(page, { name: 'Hal' });
	// The server stores the answer, but the browser never hears of it.
	await page.route('**/replies/*', async (route) => {
		await route.fetch();
		await route.abort();
	}, { times: 1 });
	await page.getByRole('button', { name: 'Send my answer' }).click();
	await expect(page.getByRole('button', { name: 'Send my answer' })).toBeEnabled();
	await fillAnswer(page, { name: 'Hal', note: 'again' });
	await page.getByRole('button', { name: 'Send my answer' }).click();
	await expect(page.getByText('Your answer is on its way')).toBeVisible();

	const tabs = [await context.newPage(), await context.newPage()];
	for (const tab of tabs) {
		await tab.goto(host.link);
		await tab.getByRole('button', { name: 'Change my answer' }).click();
	}
	for (const [i, tab] of tabs.entries()) {
		await fillAnswer(tab, { name: `Hal ${i}` });
		await tab.getByRole('button', { name: 'Send the change' }).click();
		if (i === 1) await tab.getByRole('button', { name: 'Replace it' }).click();
		await expect(tab.getByText('Your answer is on its way')).toBeVisible();
	}
	await host.page.getByRole('button', { name: 'Check again' }).click();
	await expect(row(host.page, 'Hal 1')).toContainText('again');
	await expect(host.page.getByText('Hal')).toHaveCount(1);

	// Somebody else answers on the same device.
	await tabs[0].reload();
	tabs[0].once('dialog', (d) => d.accept());
	await tabs[0].getByRole('button', { name: /answer for somebody else/ }).click();
	await expect(tabs[0].getByLabel('Your Name')).toHaveValue('');
	await fillAnswer(tabs[0], { name: 'Ida' });
	await tabs[0].getByRole('button', { name: 'Send my answer' }).click();
	await expect(tabs[0].getByText('Your answer is on its way')).toBeVisible();
	await host.page.getByRole('button', { name: 'Check again' }).click();
	await expect(row(host.page, 'Ida')).toBeVisible();
	await expect(row(host.page, 'Hal 1')).toBeVisible();
});

test('a cut-off link says what is missing', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const page = await (await browser.newContext()).newPage();
	for (const link of [host.link.split('#')[0], host.link.slice(0, -3)]) {
		await page.goto('about:blank');
		await page.goto(link);
		await expect(page.getByRole('alert')).toContainText('This link is not complete');
	}
});

test.describe('over plain http', () => {
	test('sealed events say why they do not work', async ({ playwright }) => {
		const browser = await playwright.chromium.launch({
			executablePath: process.env.CHROMIUM_PATH,
			args: ['--host-resolver-rules=MAP party.test 127.0.0.1']
		});
		try {
			const page = await browser.newPage();
			const url = server.url.replace('localhost', 'party.test');
			await page.context().addCookies([{ name: 'session', value: await server.signIn('host@example.com'), url }]);
			await page.goto(`${url}/events/sealed/new`);
			await expect(page.getByRole('alert')).toContainText('https://');
			await expect(page.getByLabel('Passphrase')).toHaveCount(0);
			await page.goto(`${url}/s/abc#1i.x.y`);
			await expect(page.getByRole('alert')).toContainText('https://');
		} finally {
			await browser.close();
		}
	});
});
