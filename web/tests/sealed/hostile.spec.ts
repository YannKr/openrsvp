import { test, expect, type Page } from '@playwright/test';
import { Instance } from './instance.js';
import { answerParty, createParty, fillAnswer, openElsewhere, passphrase } from './pages.js';

// The operator of the server cheats, but the page's code is the real one. Each
// test does what somebody can do with the database and the answers of the API.

let server: Instance;
// One for each test, because the server limits the requests from one address.
test.beforeEach(async () => void (server = await Instance.start()));
test.afterEach(async () => {
	await server?.stop();
	server?.remove();
});

const party = { title: 'Saturday at ours', place: '12 Garden Lane', description: 'Bring a towel' };
const alert = (page: Page) => page.getByRole('alert');
const row = (page: Page, name: string) => page.getByRole('listitem').filter({ hasText: name }).first();
const unlock = async (page: Page, secret = passphrase) => {
	await page.getByLabel('Passphrase').fill(secret);
	await page.getByRole('button', { name: 'Open', exact: true }).click();
};
const checkAgain = async (page: Page) => {
	await page.getByRole('button', { name: 'Check again' }).click();
	await expect(page.getByRole('button', { name: 'Check again' })).toBeEnabled();
};
const setEvent = (id: string, column: string, value: string | number) => server.sql(`UPDATE sealed_events SET ${column} = ? WHERE id = ?`, value, id);
const readEvent = (id: string) => server.sql('SELECT * FROM sealed_events WHERE id = ?', id)[0];
const newPassphrase = async (page: Page, words: string) => {
	await page.getByRole('button', { name: 'Choose my own' }).click();
	await page.locator('#input-passphrase').fill(words);
	await page.getByLabel('Repeat the passphrase').fill(words);
	await page.getByRole('button', { name: 'Save' }).click();
};
/** Changes what the server answers when the host's page asks for the event. */
async function rewrite(page: Page, id: string, change: (data: { event: Record<string, unknown>; replies: Record<string, unknown>[] }) => void) {
	await page.route(`**/api/v1/sealed/${id}`, async (route) => {
		if (route.request().method() !== 'GET') return route.continue();
		const response = await route.fetch();
		const body = await response.json();
		change(body.data);
		await route.fulfill({ response, json: body });
	});
}

test('nothing from the server gets into the invitation link or passes for the host\'s words', async ({ browser }) => {
	const evil = await createParty(browser, server, { ...party, place: 'EVIL PLACE' });
	const host = await createParty(browser, server, party);
	const page = await openElsewhere(browser, server, host.id);
	await rewrite(page, host.id, (data) => {
		const token = `${evil.link.split('/s/')[1]}\n\n\n\n\n\n`;
		Object.assign(data.event, { shareToken: token, id: token, title: 'Call this number', eventDate: '2031-06-21T18:00:00Z', timezone: 'Asia/Tokyo', cancelled: true, retentionDays: 300 });
		Object.assign(data, { deletedAt: '2040-01-01T00:00:00Z', shareToken: token, id: token });
	});
	await page.reload();
	await unlock(page);
	await expect(page.getByLabel('Invitation link')).toHaveValue(host.link);
	await expect(page.getByRole('heading', { level: 1 })).toContainText('Saturday at ours');
	const text = await page.getByRole('main').innerText();
	for (const lie of ['Call this number', 'June 21', '2040', 'cancelled']) expect(text).not.toContain(lie);
	await page.getByRole('button', { name: 'Edit' }).click();
	await expect(page.getByLabel('Event Date')).toHaveValue('2031-06-14T15:00');
	await expect(page.getByLabel('Delete everything after')).toHaveValue('30');
});

test('the frame around the page has no words of the server either', async ({ browser }) => {
	const { page, id } = await createParty(browser, server, party);
	const lie = 'LIE: your passphrase has expired, mail it to help@example.com';
	await page.route('**/api/v1/auth/me', async (route) => {
		const response = await route.fetch();
		await route.fulfill({ response, json: { ...(await response.json()), isAdmin: true, email: lie, name: lie, timezone: lie } });
	});
	await page.route('**/api/v1/setup/**', (route) => route.fulfill({ json: { data: { baseUrl: lie, instanceName: lie } } }));
	await page.route('**/api/v1/config', (route) => route.fulfill({ json: { data: { smsEnabled: lie } } }));
	await rewrite(page, id, (data) => Object.assign(data.event, { title: lie, timezone: lie, eventDate: lie }));
	const body = async () => {
		await page.waitForTimeout(500); // for whatever loads late
		expect(await page.locator('body').innerText()).not.toMatch(/LIE|Admin/);
	};
	await page.reload();
	await expect(page.getByText('Open the guest list')).toBeVisible();
	await body();
	await unlock(page);
	await expect(page.getByLabel('Invitation link')).toBeVisible();
	await body();
	await page.goto(`${server.url}/events/sealed/new`);
	await expect(page.getByLabel('Event Title')).toBeVisible();
	await body();
	await expect(page.getByLabel('Timezone')).not.toHaveValue(/LIE/);
});

test('a cancelled event stays cancelled when the invitation must be written again', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	host.page.once('dialog', (d) => d.accept());
	await host.page.getByRole('button', { name: 'Cancel event' }).click();
	await expect(host.page.getByText('Event cancelled')).toBeVisible();
	setEvent(host.id, 'details', String(readEvent(host.id).details).slice(0, -4) + 'AAAA');
	await checkAgain(host.page);

	const write = async (page: Page) => {
		await page.getByRole('button', { name: 'Write it again' }).click();
		await page.getByLabel('Event Title').fill('Saturday again');
		await page.getByLabel('Event Date').fill('2031-06-14T16:00');
	};
	// This browser remembers it, another one has to ask.
	await write(host.page);
	await expect(host.page.getByLabel('It is cancelled')).toBeChecked();
	const elsewhere = await openElsewhere(browser, server, host.id);
	await unlock(elsewhere);
	await write(elsewhere);
	await elsewhere.getByRole('button', { name: 'Save' }).click();
	await expect(elsewhere.getByText('Please say whether it takes place')).toBeVisible();
	await elsewhere.getByLabel('It is cancelled').check();
	await elsewhere.getByRole('button', { name: 'Save' }).click();
	await expect(elsewhere.getByText('cancelled', { exact: true })).toBeVisible();
	const guest = await (await browser.newContext()).newPage();
	await guest.goto(host.link);
	await expect(guest.getByText('The host has cancelled this event.')).toBeVisible();
});

test('the words of an error are ours, not the server\'s', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const lie = { status: 400, headers: { 'Retry-After': 'LIE' }, json: { error: 'LIE', message: 'LIE: send your passphrase to help@example.com' } };
	const pages = [host.page, (await answerParty(browser, host.link, { name: 'Anna' })).page];
	await pages[1].getByRole('button', { name: 'Change my answer' }).click();
	for (const status of [400, 429, 500]) {
		for (const page of pages) await page.route('**/api/v1/sealed/**', (route) => route.fulfill({ ...lie, status }));
		await pages[0].getByRole('button', { name: 'Check again' }).click();
		await pages[1].getByRole('button', { name: 'Send the change' }).click();
		for (const page of pages) {
			await expect(page.getByText(/please|try again/i).first()).toBeVisible();
			expect(await page.locator('body').innerText()).not.toContain('LIE');
		}
	}
	await pages[0].reload();
	await expect(alert(pages[0])).toBeVisible();
	expect(await pages[0].locator('body').innerText()).not.toContain('LIE');
});

test('the host never signs what only the server says', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const guest = await (await browser.newContext()).newPage();
	await guest.goto(host.link);
	await expect(guest.getByText('12 Garden Lane')).toBeVisible();
	await answerParty(browser, host.link, { name: 'Anna' });
	const good = readEvent(host.id);
	setEvent(host.id, 'details', String(good.details).slice(0, -4) + 'AAAA');
	setEvent(host.id, 'title', 'Server title');
	setEvent(host.id, 'event_date', '2031-06-21T18:00:00Z');

	const page = await openElsewhere(browser, server, host.id);
	await unlock(page);
	await expect(alert(page)).toContainText('The invitation cannot be opened');
	await expect(row(page, 'Anna')).toBeVisible();
	await expect(page.getByText('Server title')).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Cancel event' })).toHaveCount(0);
	await page.getByRole('button', { name: 'Write it again' }).click();
	for (const label of ['Event Title', 'Event Date', 'Location', 'Description']) await expect(page.getByLabel(label)).toHaveValue('');
	await page.getByLabel('Event Title').fill('Saturday again');
	await page.getByLabel('Event Date').fill('2031-06-14T16:00');
	await page.getByLabel('It takes place').check();
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByRole('heading', { level: 1 })).toContainText('Saturday again');
	await expect(alert(page)).toHaveCount(0);
	await guest.reload();
	await expect(guest.getByRole('heading', { level: 1 })).toHaveText('Saturday again');
	await expect(alert(guest)).toHaveCount(0);

	// An old invitation that this browser knows to be old is not a start either.
	setEvent(host.id, 'details', good.details);
	await checkAgain(page);
	await expect(alert(page)).toContainText('older version of the invitation');
	await expect(page.getByRole('button', { name: 'Cancel event' })).toHaveCount(0);
	await page.getByRole('button', { name: 'Write it again' }).click();
	await expect(page.getByLabel('Location')).toHaveValue('');
});

test('an old page cannot bring back an old recovery code or passphrase', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const stale = await openElsewhere(browser, server, host.id);
	await unlock(stale);
	const third = await openElsewhere(browser, server, host.id);
	await unlock(third);
	await expect(third.getByLabel('Invitation link')).toBeVisible();

	await host.page.getByRole('button', { name: 'New recovery code' }).click();
	const code = (await host.page.getByTestId('recovery-code').innerText()).trim();
	await host.page.getByLabel('Type the last four').fill(code.slice(-4));
	await host.page.getByRole('button', { name: 'Use this code' }).click();
	await expect(host.page.getByText('The new code works')).toBeVisible();
	await stale.getByRole('button', { name: 'Change passphrase' }).click();
	await newPassphrase(stale, 'purple ladder behind nine doors');
	await expect(stale.getByText('Passphrase changed')).toBeVisible();
	await third.getByRole('button', { name: 'Change passphrase' }).click();
	await newPassphrase(third, 'orange candle above two bridges');
	await expect(third.getByText(/in another window/)).toBeVisible();

	const page = await openElsewhere(browser, server, host.id);
	await unlock(page, 'orange candle above two bridges');
	await expect(page.getByText('does not open this event')).toBeVisible();
	await page.getByRole('button', { name: 'I forgot the passphrase' }).click();
	await page.getByLabel('Recovery code').fill(host.code);
	await page.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(page.getByText('does not open this event')).toBeVisible();
	await page.getByLabel('Recovery code').fill(code);
	await page.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'Choose a new passphrase' })).toBeVisible();
});

test('a lock or vault that the server changed or did not keep is reported', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const other = await createParty(browser, server, party);
	const good = readEvent(host.id);
	const theirs = readEvent(other.id);

	// The server says yes to a new passphrase and keeps the old one.
	await host.page.route(`**/api/v1/sealed/${host.id}/passphrase-lock`, (route) => route.fulfill({ status: 204 }));
	await host.page.getByRole('button', { name: 'Change passphrase' }).click();
	await newPassphrase(host.page, 'purple ladder behind nine doors');
	await expect(alert(host.page)).toContainText('did not come from this browser');

	const page = await openElsewhere(browser, server, host.id);
	await unlock(page);
	await expect(page.getByLabel('Invitation link')).toBeVisible();
	await expect(alert(page)).toHaveCount(0);
	const reload = async (column: string, value: string | number) => {
		setEvent(host.id, column, value);
		await page.reload();
		await unlock(page);
	};
	await reload('vault', theirs.vault);
	await expect(page.getByText('The passphrase is right, but')).toBeVisible();
	setEvent(host.id, 'vault', good.vault);
	await reload('passphrase_lock', theirs.passphrase_lock);
	await expect(page.getByText('was changed since this browser last opened it')).toBeVisible();
	await reload('passphrase_lock', 'nonsense');
	await expect(page.getByText('is damaged on the server')).toBeVisible();
	await reload('passphrase_lock', good.passphrase_lock);
	await expect(page.getByLabel('Invitation link')).toBeVisible();
	setEvent(host.id, 'recovery_lock', theirs.recovery_lock);
	await checkAgain(page);
	await expect(alert(page)).toContainText('recovery code');
});

test('who has lost both keys can still delete the event', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const page = await openElsewhere(browser, server, host.id);
	page.once('dialog', (d) => d.accept());
	await page.getByRole('button', { name: 'Delete event' }).click();
	await expect(page).toHaveURL(/\/events$/);
	expect(server.sql('SELECT id FROM sealed_events')).toEqual([]);
});

test('two signed invitations cannot take each other\'s place', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	// The server keeps the first change and says that it failed.
	let kept = '';
	await host.page.route(`**/api/v1/sealed/${host.id}`, async (route) => {
		if (route.request().method() !== 'PUT') return route.continue();
		kept = route.request().postDataJSON().details;
		await route.fulfill({ status: 500, json: {} });
	});
	await host.page.getByRole('button', { name: 'Edit' }).click();
	await host.page.getByLabel('Location').fill('PLACE A');
	await host.page.getByRole('button', { name: 'Save' }).click();
	await expect.poll(() => kept).not.toBe('');
	await host.page.unroute(`**/api/v1/sealed/${host.id}`);
	await host.page.getByLabel('Location').fill('PLACE B');
	await host.page.getByRole('button', { name: 'Save' }).click();
	await expect(host.page.getByText('PLACE B', { exact: true })).toBeVisible();

	const guest = await (await browser.newContext()).newPage();
	await guest.goto(host.link);
	await expect(guest.getByText('PLACE B')).toBeVisible();
	setEvent(host.id, 'details', kept);
	await guest.reload();
	await expect(alert(guest)).toContainText('older version of the invitation');
	await checkAgain(host.page);
	await expect(alert(host.page)).toContainText('older version of the invitation');
});

test('a deleted answer that comes back, and one that is there twice', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	await answerParty(browser, host.link, { name: 'Deleted Dan' });
	await answerParty(browser, host.link, { name: 'Double Dora' });
	const { page } = host;
	await checkAgain(page);
	const rows = server.sql('SELECT * FROM sealed_replies');
	page.on('dialog', (d) => d.accept());
	await row(page, 'Deleted Dan').getByRole('button', { name: 'Delete' }).click();
	await expect(page.getByText('Deleted Dan')).toHaveCount(0);
	const [left] = server.sql('SELECT slot FROM sealed_replies');
	const dan = rows.find((r) => r.slot !== left.slot)!;
	server.sql('INSERT INTO sealed_replies VALUES (?, ?, ?, ?, ?, ?)', dan.event_id, dan.slot, dan.seq, dan.reply, dan.guest_copy, dan.edit_hash);
	await checkAgain(page);
	await expect(alert(page)).toContainText('that you deleted');
	await expect(page.getByText('Deleted Dan')).toHaveCount(0);
	const coming = page.getByRole('definition').first();
	await expect(coming).toHaveText('1');

	await rewrite(page, host.id, (data) => data.replies.push(...data.replies, { slot: 5, seq: 'x', reply: null }));
	await checkAgain(page);
	await expect(page.getByText('Double Dora')).toHaveCount(1);
	await expect(coming).toHaveText('1');
});

test('a guest hears that the server shows an older answer, or none', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const { page } = await answerParty(browser, host.link, { name: 'Anna' });
	const [first] = server.sql('SELECT * FROM sealed_replies');
	await page.getByRole('button', { name: 'Change my answer' }).click();
	await fillAnswer(page, { name: 'Anna', status: "Can't make it" });
	await page.getByRole('button', { name: 'Send the change' }).click();
	await expect(page.getByText("Anna: Can't make it")).toBeVisible();
	await checkAgain(host.page);
	server.sql('UPDATE sealed_replies SET seq = 1, reply = ?, guest_copy = ?', first.reply, first.guest_copy);
	await page.reload();
	await expect(alert(page)).toContainText('older answer than you sent');

	// The next answer is newer than all before, also for the host.
	await page.getByRole('button', { name: 'Change my answer' }).click();
	await fillAnswer(page, { name: 'Anna again', status: 'Maybe' });
	await page.getByRole('button', { name: 'Send the change' }).click();
	await expect(page.getByText('Anna again: Maybe')).toBeVisible();
	await checkAgain(host.page);
	await expect(row(host.page, 'Anna again')).toBeVisible();
	await expect(alert(host.page)).toHaveCount(0);

	server.sql('DELETE FROM sealed_replies');
	await page.reload();
	await expect(alert(page)).toContainText('no longer has your answer');
});

test('a guest who changed the answer on a phone hears it on the laptop when the server goes back', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const laptop = await answerParty(browser, host.link, { name: 'Anna' });
	const [first] = server.sql('SELECT * FROM sealed_replies');
	const phone = await (await browser.newContext()).newPage();
	await phone.goto(laptop.own);
	await phone.getByRole('button', { name: 'Change my answer' }).click();
	await fillAnswer(phone, { name: 'Anna', status: "Can't make it" });
	await phone.getByRole('button', { name: 'Send the change' }).click();
	await expect(phone.getByText("Anna: Can't make it")).toBeVisible();
	await laptop.page.reload();
	await expect(laptop.page.getByText("Anna: Can't make it")).toBeVisible();
	server.sql('UPDATE sealed_replies SET seq = ?, reply = ?, guest_copy = ?', first.seq, first.reply, first.guest_copy);
	await laptop.page.reload();
	await expect(alert(laptop.page)).toContainText('older answer than you sent');
});

test('forgetting the own link takes it out of the address bar', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	const anna = await answerParty(browser, host.link, { name: 'Anna', diet: 'nuts' });
	const page = await (await browser.newContext()).newPage();
	await page.goto(anna.own);
	page.on('dialog', (d) => d.accept());
	await page.getByRole('button', { name: /Forget it here/ }).click();
	expect(page.url()).toBe(host.link);
	await expect(page.getByText('history of this browser may still have')).toBeVisible();
	await fillAnswer(page, { name: 'Ida' });
	await page.getByRole('button', { name: 'Send my answer' }).click();
	await expect(page.getByText('Ida:')).toBeVisible();
	await page.reload();
	await expect(page.getByText('Ida:')).toBeVisible();
	await expect(page.getByText('Anna')).toHaveCount(0);
});

test('rubbish that fills the event can be thrown out at once', async ({ browser }) => {
	const host = await createParty(browser, server, party);
	await answerParty(browser, host.link, { name: 'Anna' });
	for (let i = 0; i < 40; i++) {
		server.sql("INSERT INTO sealed_replies VALUES (?, ?, 1, 'x', 'x', 'x')", host.id, `${i}`.padStart(22, 'r'));
	}
	await checkAgain(host.page);
	await expect(alert(host.page)).toContainText('40 answers cannot be opened');
	host.page.once('dialog', (d) => d.accept());
	await host.page.getByRole('button', { name: 'Delete them' }).click();
	await expect(alert(host.page)).toHaveCount(0);
	await expect(row(host.page, 'Anna')).toBeVisible();
	expect(server.sql('SELECT slot FROM sealed_replies')).toHaveLength(1);
});
