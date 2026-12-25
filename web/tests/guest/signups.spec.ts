import { test, expect, type Page } from '@playwright/test';
import { measurePage, openGuestPage, setTheme } from './helpers.js';

// Sign-up lists for guests and hosts, with a made-up server.

const guestItem = (id: string, needed: number, left: number, more = {}) => ({ id, name: id, note: '', time: '', needed, left, ...more });
const guestLists = (...items: object[]) => [{ id: 'l1', title: 'What to bring', items }];
const row = (page: Page, name: string) => page.locator('#sign-up li').filter({ has: page.getByText(name, { exact: true }) });

test('a page without lists has nothing about them', async ({ page }) => {
	await openGuestPage(page, '/r/tok', 'light');
	await expect(page.getByRole('heading', { name: 'Message Organizer' })).toBeVisible();
	await expect(page.locator('#sign-up')).toHaveCount(0);
});

test('a guest signs up, changes it and withdraws', async ({ page }) => {
	const drinks = guestItem('Drinks', 3, 3, { others: [{ name: 'Ana', quantity: 2 }] });
	await openGuestPage(page, '/r/tok', 'light', { data: { signupLists: guestLists(guestItem('Salad', 2, 0), drinks) } });
	const calls: [string, unknown][] = [];
	await page.route('**/signup-lists/public/tok/items/Drinks', (route) => {
		const body = route.request().postDataJSON();
		calls.push([route.request().method(), body]);
		const mine = body ? { ...body, sameTimeAs: ['Setup', 'Tickets'] } : undefined;
		return route.fulfill({ json: { data: guestLists(guestItem('Salad', 2, 0), { ...drinks, left: 3 - (body?.quantity ?? 0), mine }) } });
	});
	await expect(row(page, 'Salad')).toContainText('All taken');
	await expect(row(page, 'Salad').getByRole('button')).toHaveCount(0);
	await expect(row(page, 'Drinks')).toContainText('Ana (2)');

	await page.getByRole('button', { name: 'Sign up for Drinks' }).click();
	const more = page.getByRole('button', { name: 'How many of Drinks: one more' });
	await more.click();
	await more.click();
	await expect(more).toBeDisabled();
	await page.getByLabel(/^Note/).fill('lemonade');
	await page.getByRole('button', { name: 'Sign me up' }).click();
	await expect(row(page, 'Drinks')).toContainText("You're signed up for 3: lemonade");
	await expect(row(page, 'Drinks')).toContainText('at the same time as Setup and Tickets');

	await page.getByRole('button', { name: 'Change Drinks' }).click();
	await page.getByRole('spinbutton').fill('1');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(row(page, 'Drinks')).toContainText('2 of 3 still open');
	await page.getByRole('button', { name: 'Withdraw from Drinks' }).click();
	await expect(page.getByRole('button', { name: 'Sign up for Drinks' })).toBeVisible();
	expect(calls).toEqual([['PUT', { quantity: 3, note: 'lemonade' }], ['PUT', { quantity: 1, note: 'lemonade' }], ['DELETE', null]]);
});

test('who is too late reads why and sees what is left', async ({ page }) => {
	const data = { signupLists: guestLists(guestItem('Cake', 1, 1), guestItem('Drinks', 3, 3)) };
	await openGuestPage(page, '/r/tok', 'light', { data });
	await page.route('**/signup-lists/public/**', (route) => route.fulfill({ status: 409, json: { error: 'conflict', message: 'Too late.' } }));
	data.signupLists = guestLists(guestItem('Cake', 1, 0), guestItem('Drinks', 3, 1));
	await page.getByRole('button', { name: 'Sign up for Cake' }).click();
	await page.getByRole('button', { name: 'Sign me up' }).click();
	await expect(row(page, 'Cake').getByRole('alert')).toHaveText('Too late.');
	await expect(row(page, 'Cake')).toContainText('All taken');

	data.signupLists = guestLists(guestItem('Cake', 1, 0), guestItem('Drinks', 3, 2));
	await page.getByRole('button', { name: 'Sign up for Drinks' }).click();
	await page.getByRole('button', { name: 'Sign me up' }).click();
	await expect(row(page, 'Drinks').getByRole('alert')).toHaveText('Too late.');
	await expect(row(page, 'Drinks')).toContainText('2 of 3 still open');
	await expect(page.getByRole('button', { name: 'Sign me up' })).toBeVisible();
});

test('only who is coming can sign up, and leaving frees the places', async ({ page }) => {
	const mine = { mine: { quantity: 1, note: '' } };
	await openGuestPage(page, '/r/tok', 'light', { data: { signupLists: guestLists(guestItem('Cake', 2, 1, mine)) } });
	await page.getByRole('button', { name: 'Edit' }).click();
	await expect(page.getByText('becomes free for others')).toHaveCount(0);
	await page.getByText("Can't make it").click();
	await expect(page.getByText('What you signed up for becomes free for others.')).toBeVisible();

	await openGuestPage(page, '/r/tok', 'light', { attendee: { rsvpStatus: 'waitlisted' }, data: { signupLists: guestLists(guestItem('Cake', 2, 1)) } });
	await expect(page.getByText('You can sign up as soon as you have a place.')).toBeVisible();
	await expect(page.getByRole('button', { name: /^Sign up for/ })).toHaveCount(0);
});

test('a new reply leads to the lists', async ({ page }) => {
	await openGuestPage(page, '/i/tok', 'light', { data: { hasSignupLists: true } });
	await page.locator('#rsvp-name').fill('Anna');
	await page.locator('#rsvp-email').fill('anna@example.com');
	await page.getByRole('button', { name: 'Send RSVP' }).click();
	await expect(page.getByRole('link', { name: 'Bring something or help' })).toHaveAttribute('href', /^\/r\/.+#sign-up$/);
});

for (const theme of ['light', 'dark'] as const) {
	for (const width of [375, 1280]) {
		test(`the lists are readable and fit, ${theme} at ${width}`, async ({ page }) => {
			await page.setViewportSize({ width, height: 800 });
			const long = 'Averyveryverylongwordwithoutanyspaces'.repeat(4);
			await openGuestPage(page, '/r/tok', theme, {
				data: {
					signupLists: guestLists(
						guestItem(long, 3, 1, { note: long, time: '9:00 – 10:00 AM', others: [{ name: long, quantity: 1 }], mine: { quantity: 1, note: long, sameTimeAs: [long] } }),
						guestItem('Drinks', 3, 3)
					)
				}
			});
			await page.getByRole('button', { name: 'Sign up for Drinks' }).click();
			await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
			const poor = (await measurePage(page)).filter((m) => m.ratio < m.needed);
			expect(poor).toEqual([]);
		});
	}
}

// ----- The host -----

const by = (attendeeId: string, more = {}) => ({ attendeeId, name: attendeeId, quantity: 1, note: '', ...more });
const item = (name: string, needed: number, signUps: ReturnType<typeof by>[] = []) => ({
	id: name, name, note: '', startsAt: '', endsAt: '', time: '', needed, taken: signUps.reduce((n, s) => n + s.quantity, 0), signUps
});
const guests = ['Ana', 'Ben', 'Dora'].map((name) => ({ id: name, name, rsvpStatus: name === 'Dora' ? 'maybe' : 'attending' }));

async function openHost(page: Page, lists: object[], answer?: () => { status: number; json: object } | undefined, path = '/events/e1/signups') {
	const calls: [string, string, any][] = [];
	await setTheme(page, 'light');
	await page.route('**/api/v1/**', (route) => {
		const request = route.request();
		const at = new URL(request.url()).pathname;
		if (at.endsWith('/auth/me')) return route.fulfill({ json: { data: { id: 'o', email: 'host@example.com', name: '', timezone: 'UTC' } } });
		if (at.endsWith('/events/e1')) return route.fulfill({ json: { data: { id: 'e1', title: 'Fair', eventDate: '2031-06-14T13:00:00Z', endDate: '2031-06-14T16:00:00Z', timezone: 'Europe/Brussels' } } });
		if (at.endsWith('/rsvp/event/e1')) return route.fulfill({ json: { data: guests } });
		if (at.includes('/signup-lists/')) {
			if (request.method() !== 'GET') {
				const refused = answer?.();
				if (refused) return route.fulfill(refused);
				calls.push([request.method(), at.split('/event/e1')[1], request.postDataJSON()]);
			}
			return route.fulfill({ json: { data: lists } });
		}
		return route.fulfill({ json: { data: {} } });
	});
	await page.goto(path);
	return calls;
}

test('a first list from a ready-made one', async ({ page }) => {
	const lists: object[] = [];
	const calls = await openHost(page, lists);
	await page.getByRole('button', { name: /^School party/ }).click();
	await page.getByRole('button', { name: 'How many of Set up: one more' }).click();
	await page.getByRole('button', { name: 'Remove Games and crafts' }).click();
	await page.getByRole('button', { name: 'Move Clean up up' }).click();
	await page.getByRole('button', { name: 'Add another' }).click();
	await page.keyboard.type('Ticket table');
	await page.getByRole('button', { name: 'Add another' }).click(); // left empty
	await page.getByRole('button', { name: 'Save list' }).click();
	await expect.poll(() => calls.length).toBe(1);
	const [method, path, body] = calls[0];
	expect([method, path, body.title]).toEqual(['POST', '', 'Helping hands']);
	const bare = { note: '', startsAt: '', endsAt: '' };
	// The event is from 15:00 to 18:00 in Brussels.
	expect(body.items).toEqual([
		{ ...bare, name: 'Set up', needed: 4, startsAt: '14:00', endsAt: '15:00' },
		{ ...bare, name: 'Clean up', needed: 3, startsAt: '18:00', endsAt: '19:00' },
		{ ...bare, name: 'Snacks and drinks', needed: 2 },
		{ ...bare, name: 'Ticket table', needed: 1 }
	]);
});

test('the editor does not go below what is taken, and shows a refusal', async ({ page }) => {
	const list = { id: 'l1', title: 'Food', version: 3, items: [item('Drinks', 3, [by('Ana', { quantity: 2 })]), item('Salad', 1)] };
	let refuse = true;
	const calls = await openHost(page, [list], () => (refuse ? { status: 400, json: { error: 'bad_request', message: 'Three are taken.' } } : undefined));
	await page.getByRole('button', { name: 'Edit Food' }).click();
	const less = page.getByRole('button', { name: 'How many of Drinks: one less' });
	await less.click();
	await expect(less).toBeDisabled();
	await expect(page.getByRole('button', { name: 'Remove Drinks' })).toHaveCount(0);
	await page.getByRole('button', { name: 'Save list' }).click();
	await expect(page.getByRole('alert')).toHaveText('Three are taken.');
	refuse = false;
	await page.getByRole('button', { name: 'Save list' }).click();
	await expect(page.getByRole('button', { name: 'Edit Food' })).toBeVisible();
	expect(calls[0].slice(0, 2)).toEqual(['PUT', '/lists/l1']);
	expect(calls[0][2]).toMatchObject({ version: 3, items: [{ id: 'Drinks', needed: 2 }, { id: 'Salad', needed: 1 }] });
});

test('the host signs a guest up, takes one off, moves and deletes lists', async ({ page }) => {
	const food = { id: 'l1', title: 'Food', version: 1, items: [item('Drinks', 3, [by('Ana', { sameTimeAs: ['Setup'] })])] };
	const calls = await openHost(page, [food, { id: 'l2', title: 'Helpers', version: 1, items: [item('Setup', 1, [by('Ana')])] }]);
	await expect(page.getByText('At the same time as Setup')).toBeVisible();
	await page.getByRole('button', { name: 'Sign up a guest for Drinks' }).click();
	// Ana is there already, and Dora only said maybe.
	await expect(page.getByRole('combobox').getByRole('option')).toHaveText(['Ben']);
	await page.getByRole('button', { name: 'Sign up', exact: true }).click();
	await page.getByRole('button', { name: 'Take Ana off Drinks' }).click();
	await page.getByRole('button', { name: 'Move Helpers up' }).click();
	await page.getByRole('button', { name: 'Delete Food' }).click();
	await expect(page.getByRole('dialog')).toContainText('The sign-ups on it are lost');
	await page.getByRole('dialog').getByRole('button', { name: 'Delete list' }).click();
	await expect.poll(() => calls).toEqual([
		['PUT', '/items/Drinks/guests/Ben', { quantity: 1, note: '' }],
		['DELETE', '/items/Drinks/guests/Ana', null],
		['PUT', '/order', { lists: ['l2', 'l1'] }],
		['DELETE', '/lists/l1', null]
	]);
});

test('the printed list has a line for each open place', async ({ page }) => {
	await openHost(page, [{ id: 'l1', title: 'Food', version: 1, items: [item('Drinks', 30, [by('Ana', { quantity: 2, note: 'lemonade' })])] }], undefined, '/events/e1/signups/print');
	const sheet = page.locator('main');
	await expect(sheet).toContainText('Ana × 2');
	await expect(sheet).toContainText('lemonade');
	await expect(sheet.getByText('Open', { exact: true })).toHaveCount(12);
	await expect(sheet).toContainText('and 16 more');
	await page.getByLabel('With the notes of guests').uncheck();
	await expect(sheet).not.toContainText('lemonade');
});

for (const width of [375, 1280]) {
	test(`the page of the host fits at ${width}`, async ({ page }) => {
		await page.setViewportSize({ width, height: 800 });
		const long = 'Averyveryverylongwordwithoutanyspaces'.repeat(4);
		await openHost(page, [{ id: 'l1', title: long, version: 1, items: [item(long, 3, [by(long, { note: long, sameTimeAs: [long] })])] }]);
		await page.getByRole('button', { name: /^Edit/ }).waitFor();
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
		await page.getByRole('button', { name: /^Edit/ }).click();
		await page.getByRole('button', { name: /^Add a time or note/ }).click();
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
	});
}
