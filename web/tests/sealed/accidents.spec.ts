import { test, expect, type Browser, type Page, type Route } from '@playwright/test';
import { Instance } from './instance.js';
import { answerParty, createParty, fillAnswer, openElsewhere, passphrase } from './pages.js';

// The server is honest here, but connections break, people go back, open two
// tabs, and write long messages. Nobody may lose a key or a word without being
// told.

let server: Instance;
test.beforeEach(async () => void (server = await Instance.start()));
test.afterEach(async () => {
	await server?.stop();
	server?.remove();
});

const party = { title: 'Saturday at ours', place: '12 Garden Lane', description: 'Bring a towel' };
const open = (page: Page) => page.getByRole('heading', { name: 'Guest list', exact: true });
const enter = async (page: Page, label: 'Passphrase' | 'Recovery code', secret: string) => {
	if (label === 'Recovery code') await page.getByRole('button', { name: 'I forgot the passphrase' }).click();
	await page.getByLabel(label).fill(secret);
	await page.getByRole('button', { name: 'Open', exact: true }).click();
};
const opens = async (browser: Browser, id: string, label: 'Passphrase' | 'Recovery code', secret: string) => {
	const page = await openElsewhere(browser, server, id);
	await enter(page, label, secret);
	await expect(open(page).or(page.getByRole('heading', { name: 'Choose a new passphrase' })).or(page.getByText('does not open this event'))).toBeVisible();
	return (await page.getByText('does not open this event').count()) === 0;
};
/** The server does what it is asked to, and the browser never hears of it. */
const lost = async (route: Route) => {
	await route.fetch();
	await route.abort();
};
const code = async (page: Page) => (await page.getByTestId('recovery-code').innerText()).trim();
const confirmCode = async (page: Page, button: string) => {
	await page.getByLabel('Type the last four').fill((await code(page)).slice(-4));
	await page.getByRole('button', { name: button }).click();
};

async function startForm(browser: Browser): Promise<Page> {
	const context = await browser.newContext();
	await server.signInBrowser(context, 'host@example.com');
	const page = await context.newPage();
	await page.goto(`${server.url}/events/sealed/new`);
	await page.getByLabel('Event Title').fill(party.title);
	await page.getByLabel('Event Date').fill('2031-06-14T15:00');
	return page;
}

for (const own of [true, false]) {
	test(`going back while creating keeps the ${own ? 'typed' : 'random'} passphrase and the printed code`, async ({ browser }) => {
		const page = await startForm(browser);
		if (own) {
			await page.getByRole('button', { name: 'Choose my own' }).click();
			await page.locator('#input-passphrase').fill(passphrase);
			await page.getByLabel('Repeat the passphrase').fill(passphrase);
		}
		const secret = own ? passphrase : await page.getByTestId('passphrase').innerText();
		await page.getByRole('button', { name: 'Next: recovery code' }).click();
		const printed = await code(page);
		await expect(page.locator('.recovery-sheet')).toContainText(/\d:\d\d/);
		await page.getByRole('button', { name: 'Back', exact: true }).click();
		await page.getByLabel('Location').fill('Added later');
		await page.getByRole('button', { name: 'Next: recovery code' }).click();
		expect(await code(page)).toBe(printed);
		await confirmCode(page, 'Create Sealed Event');
		await expect(page.getByText('Added later')).toBeVisible();
		const id = page.url().split('/').pop()!;
		expect(await opens(browser, id, 'Passphrase', secret)).toBe(true);
		expect(await opens(browser, id, 'Recovery code', printed)).toBe(true);
	});
}

test('an event that was created although the answer got lost', async ({ browser }) => {
	const page = await startForm(browser);
	const secret = await page.getByTestId('passphrase').innerText();
	await page.getByRole('button', { name: 'Next: recovery code' }).click();
	await page.route('**/api/v1/sealed', lost, { times: 1 });
	await confirmCode(page, 'Create Sealed Event');
	await expect(page.getByText('may have been created')).toBeVisible();
	// Nothing can be changed now, because the server may have it already.
	await expect(page.getByRole('button', { name: 'Back', exact: true })).toHaveCount(0);
	let asked = 0;
	page.on('dialog', (d) => (asked++, d.dismiss()));
	await page.getByRole('link', { name: 'My events' }).click();
	await expect.poll(() => asked).toBe(1);
	await page.getByRole('button', { name: 'Create Sealed Event' }).click();
	await expect(open(page)).toBeVisible();
	await expect(page.getByRole('alert')).toHaveCount(0);
	expect(server.sql('SELECT id FROM sealed_events')).toHaveLength(1);
	expect(await opens(browser, page.url().split('/').pop()!, 'Passphrase', secret)).toBe(true);
});

test('a new passphrase or code that was stored although the answer got lost', async ({ browser }) => {
	const { page, id } = await createParty(browser, server, party);
	// The page asks again, and finds the new one.
	await page.route('**/recovery-lock', lost, { times: 1 });
	await page.getByRole('button', { name: 'New recovery code' }).click();
	const second = await code(page);
	await confirmCode(page, 'Use this code');
	await expect(page.getByText('The new code works')).toBeVisible();
	await expect(page.getByRole('alert')).toHaveCount(0);
	expect(await opens(browser, id, 'Recovery code', second)).toBe(true);

	// Asking again fails too, so both must be kept.
	await page.getByRole('button', { name: 'Change passphrase' }).click();
	const changed = await page.getByTestId('passphrase').innerText();
	await page.route('**/passphrase-lock', lost, { times: 1 });
	await page.route(`**/api/v1/sealed/${id}`, (route) => route.abort());
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByRole('alert')).toContainText('may or may not have been saved');
	await expect(page.getByRole('alert')).toContainText('Keep the old one and the new one');
	await expect(page.getByTestId('passphrase')).toHaveText(changed);
	await page.unroute(`**/api/v1/sealed/${id}`);
	await page.getByRole('button', { name: 'Find out' }).click();
	await expect(page.getByText('The new passphrase was saved')).toBeVisible();
	await expect(page.getByRole('alert')).toHaveCount(0);
	expect(await opens(browser, id, 'Passphrase', changed)).toBe(true);
	expect(await opens(browser, id, 'Passphrase', passphrase)).toBe(false);

	// It was stored, and only reading the page again fails.
	await page.getByRole('button', { name: 'Change passphrase' }).click();
	const third = await page.getByTestId('passphrase').innerText();
	await page.route(`**/api/v1/sealed/${id}`, (route) => route.abort());
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('Passphrase changed')).toBeVisible();
	await expect(page.getByText('did not work')).toHaveCount(0);
	await page.unroute(`**/api/v1/sealed/${id}`);
	expect(await opens(browser, id, 'Passphrase', third)).toBe(true);
});

test('a passphrase that was not stored is not said to be', async ({ browser }) => {
	const { page, id } = await createParty(browser, server, party);
	await page.getByRole('button', { name: 'Change passphrase' }).click();
	const shown = await page.getByTestId('passphrase').innerText();
	await page.route('**/passphrase-lock', (route) => route.abort(), { times: 1 });
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('Not saved')).toBeVisible();
	expect(await opens(browser, id, 'Passphrase', passphrase)).toBe(true);
	await page.getByRole('button', { name: 'Not now' }).click();
	await expect(page.getByText('Your old passphrase still works')).toBeVisible();
	expect(await opens(browser, id, 'Passphrase', shown)).toBe(false);
});

test('two host pages do not undo each other', async ({ browser }) => {
	const { page, id } = await createParty(browser, server, party);
	const other = await openElsewhere(browser, server, id);
	await enter(other, 'Passphrase', passphrase);
	await other.getByRole('button', { name: 'Edit' }).click();
	await other.getByLabel('Description').fill('From the other page');
	await page.getByRole('button', { name: 'Edit' }).click();
	await page.getByLabel('Location').fill('34 New Street');
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('34 New Street')).toBeVisible();
	for (let i = 0; i < 2; i++) {
		await other.getByRole('button', { name: 'Save' }).click();
		await expect(other.getByText(/in another window/).first()).toBeVisible();
		await expect(other.getByRole('button', { name: 'Save' })).toBeEnabled();
	}
	await page.getByRole('button', { name: 'Check again' }).click();
	await expect(page.getByText('34 New Street')).toBeVisible();
});

test('a change of the invitation that was stored although the answer got lost', async ({ browser }) => {
	const { page, id } = await createParty(browser, server, party);
	await page.route(`**/api/v1/sealed/${id}`, (route) => (route.request().method() === 'PUT' ? lost(route) : route.continue()));
	await page.getByRole('button', { name: 'Edit' }).click();
	await page.getByLabel('Location').fill('34 New Street');
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('Saved. Guests see it')).toBeVisible();
	await expect(page.getByText('34 New Street')).toBeVisible();
	await expect(page.getByRole('alert')).toHaveCount(0);
});

test('a long message arrives whole or is refused', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const page = await (await browser.newContext()).newPage();
	await page.goto(host.link);
	const end = 'ALLERGIC TO PEANUTS';
	const note = 'Hello. '.repeat(160) + end;
	await fillAnswer(page, { name: 'Anna', note });
	const send = page.getByRole('button', { name: 'Send my answer' });
	await expect(page.getByText(`${note.length} of 1000 characters`)).toBeVisible();
	await send.click();
	await expect(page.getByText('Please shorten')).toBeVisible();
	await expect(page.getByLabel('Message to the host')).toHaveValue(note);
	expect(server.sql('SELECT slot FROM sealed_replies')).toHaveLength(0);
	const fitting = 'x'.repeat(1000 - end.length) + end;
	await page.getByLabel('Message to the host').fill(fitting);

	// The other fields say it too, and none of them cuts what is pasted.
	const long = 'nuts, '.repeat(90) + end;
	await page.getByLabel('How the host can reach you').fill('y'.repeat(201));
	await page.getByPlaceholder('Diet or allergies').first().fill(long);
	await expect(page.getByPlaceholder('Diet or allergies').first()).toHaveValue(long);
	await send.click();
	await expect(page.getByText(/diet.*at most 500/i)).toBeVisible();
	await page.getByPlaceholder('Diet or allergies').first().fill(end);
	await send.click();
	await expect(page.getByText('Please use at most 200 characters')).toBeVisible();
	await page.getByLabel('How the host can reach you').fill('y');
	await send.click();
	await expect(page.getByText('Your answer is on its way')).toBeVisible();
	await host.page.getByRole('button', { name: 'Check again' }).click();
	await expect(host.page.getByText(fitting)).toBeVisible();
	await expect(host.page.getByText(`Anna: ${end}`)).toBeVisible();
});

test('a guest in two tabs gives one answer', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const context = await browser.newContext();
	const [a, b] = [await context.newPage(), await context.newPage()];
	for (const tab of [a, b]) {
		await tab.goto(host.link);
		await expect(tab.getByLabel('Your Name')).toBeVisible();
	}
	await fillAnswer(a, { name: 'Anna', note: 'from the first tab' });
	await a.getByRole('button', { name: 'Send my answer' }).click();
	await expect(a.getByText('on its way')).toBeVisible();
	await fillAnswer(b, { name: 'Anna', status: "Can't make it" });
	await b.getByRole('button', { name: 'Send my answer' }).click();
	await expect(b.getByRole('alert')).toContainText('already sent an answer for Anna');
	expect(server.sql('SELECT seq FROM sealed_replies')).toHaveLength(1);
	await b.getByRole('button', { name: 'Replace it' }).click();
	await expect(b.getByText("Anna: Can't make it")).toBeVisible();
	expect(server.sql('SELECT seq FROM sealed_replies')).toEqual([{ seq: 2 }]);

	// The first tab does not know of that, and does not undo it unasked.
	await a.getByRole('button', { name: 'Change my answer' }).click();
	await a.getByRole('button', { name: 'Send the change' }).click();
	await expect(a.getByRole('alert')).toContainText('changed in another tab or on another device');
	expect(server.sql('SELECT seq FROM sealed_replies')).toEqual([{ seq: 2 }]);

	// Two people at one computer are two guests.
	const c = await context.newPage();
	await c.goto(host.link);
	c.on('dialog', (d) => d.accept());
	await c.getByRole('button', { name: /answer for somebody else/ }).click();
	const d = await context.newPage();
	await d.goto(host.link);
	await fillAnswer(d, { name: 'Dora' });
	await d.getByRole('button', { name: 'Send my answer' }).click();
	await expect(d.getByText('on its way')).toBeVisible();
	await fillAnswer(c, { name: 'Carl' });
	await c.getByRole('button', { name: 'Send my answer' }).click();
	await expect(c.getByRole('alert')).toContainText('already sent an answer for Dora');
	await c.getByRole('button', { name: 'Send as another guest' }).click();
	await expect(c.getByText('Carl:')).toBeVisible();
	await expect(c.getByText('does not remember your link')).toBeVisible();
	expect(server.sql('SELECT seq FROM sealed_replies')).toHaveLength(3);
});

test('a guest is told when the browser cannot keep the link, and before it forgets one', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const context = await browser.newContext();
	await context.addInitScript(() => {
		Storage.prototype.setItem = () => {
			throw new DOMException('full', 'QuotaExceededError');
		};
	});
	const page = await context.newPage();
	await page.goto(host.link);
	await fillAnswer(page, { name: 'Quinn' });
	await page.getByRole('button', { name: 'Send my answer' }).click();
	await expect(page.getByText('does not remember your link')).toBeVisible();
	await expect(page.getByText('This browser remembers your link')).toHaveCount(0);

	const { page: anna } = await answerParty(browser, host.link, { name: 'Anna' });
	const asked: string[] = [];
	anna.once('dialog', (d) => (asked.push(d.message()), d.dismiss()));
	await anna.getByRole('button', { name: /answer for somebody else/ }).click();
	expect(asked.join()).toContain('Have you kept');
	await expect(anna.getByText('Anna:')).toBeVisible();
});

test('a date or a number of days that would delete everything at once is refused', async ({ browser }) => {
	const { page } = await createParty(browser, server, party);
	await page.getByRole('button', { name: 'Edit' }).click();
	await page.getByLabel('Event Date').fill('2020-06-14T15:00');
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('would be deleted at once')).toBeVisible();
	expect(server.sql('SELECT rev FROM sealed_events')).toHaveLength(1);
});
