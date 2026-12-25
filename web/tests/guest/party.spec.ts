import { test, expect, type Page } from '@playwright/test';
import { openGuestPage } from './helpers.js';

const meal = { id: 'meal', label: 'Meal', type: 'select', options: ['Fish', 'Pasta'], required: true, perPerson: true };
const song = { id: 'song', label: 'Song', type: 'text', options: [], required: false, perPerson: false };
const named = { namedGuestsEnabled: true, childCountEnabled: true };

/** Presses the button and returns what the page sends. */
async function sent(page: Page, button: string) {
	const [request] = await Promise.all([
		page.waitForRequest((r) => ['POST', 'PATCH'].includes(r.method()) && r.url().includes('/rsvp/public/')),
		page.getByRole('button', { name: button }).click()
	]);
	return request.postDataJSON();
}

test('a party without the option is only a number', async ({ page }) => {
	await openGuestPage(page, '/i/tok', 'light');
	await expect(page.getByText('Who is coming?')).toHaveCount(0);
	await page.locator('#rsvp-name').fill('Anna');
	await page.locator('#rsvp-email').fill('anna@example.com');
	await page.locator('#rsvp-plusones').fill('2');
	expect(await sent(page, 'Send RSVP')).toEqual({ name: 'Anna', email: 'anna@example.com', rsvpStatus: 'attending', plusOnes: 2 });
});

test('a guest names the party with the keyboard', async ({ page }) => {
	await openGuestPage(page, '/i/tok', 'light', { event: named, data: { questions: [meal, song] } });
	await page.locator('#rsvp-name').fill('Anna');
	await page.locator('#rsvp-email').fill('anna@example.com');
	const people = page.getByRole('group', { name: 'Who is coming?' }).getByRole('listitem');
	await expect(people).toHaveCount(1);
	await people.nth(0).getByLabel('Pasta').check();

	await page.getByRole('button', { name: 'Add a child' }).focus();
	await page.keyboard.press('Enter');
	await page.keyboard.type('Tom');
	await expect(people.nth(1).getByRole('radio', { name: 'Child' })).toBeChecked();
	await page.keyboard.press('Tab'); // remove
	await page.keyboard.press('Tab'); // adult or child
	await page.keyboard.press('Tab');
	await page.keyboard.type('Nuts');
	await page.keyboard.press('Tab');
	await page.keyboard.press('Space');

	await page.getByRole('button', { name: 'Add an adult' }).press('Enter');
	await page.getByRole('button', { name: 'Remove Guest 3' }).press('Enter');
	await expect(page.getByRole('button', { name: 'Add an adult' })).toBeFocused();
	await expect(page.getByText('1 adult, 1 child')).toBeVisible();

	expect(await sent(page, 'Send RSVP')).toMatchObject({
		plusOnes: 1,
		children: 1,
		answers: { meal: 'Pasta' },
		people: [
			{ name: '', child: false, dietaryNotes: '' },
			{ name: 'Tom', child: true, dietaryNotes: 'Nuts', answers: { meal: 'Fish' } }
		]
	});
});

test('who cannot come is not asked about people or meals', async ({ page }) => {
	await openGuestPage(page, '/i/tok', 'light', { event: named, data: { questions: [meal, song] } });
	await page.locator('#rsvp-name').fill('Anna');
	await page.locator('#rsvp-email').fill('anna@example.com');
	await page.getByText("Can't make it").click();
	await page.getByLabel('Song').fill('Waterloo');
	const body = await sent(page, 'Send RSVP');
	expect(body).toMatchObject({ rsvpStatus: 'declined', plusOnes: 0, answers: { song: 'Waterloo' } });
	expect(body).not.toHaveProperty('people');
});

test('a guest changes a party that was only a number', async ({ page }) => {
	await openGuestPage(page, '/r/tok', 'light', { event: named, attendee: { plusOnes: 2, children: 1, dietaryNotes: 'vegan' } });
	await page.getByRole('button', { name: 'Edit' }).click();
	await expect(page.getByLabel('Diet or allergies of Sam')).toHaveValue('vegan');
	await page.getByLabel('Diet or allergies of Sam').fill('');
	await page.getByLabel('Name of guest 3').fill('Tom');
	const body = await sent(page, 'Save Changes');
	expect(body).toMatchObject({ plusOnes: 2, children: 1, dietaryNotes: '' });
	expect(body.people.map((p: { name: string; child: boolean }) => [p.name, p.child])).toEqual([['', false], ['', false], ['Tom', true]]);
});

test('people keep their IDs, and the host may have named them without the option', async ({ page }) => {
	const people = [
		{ id: 'p0', name: 'Grandma', child: false, dietaryNotes: '' },
		{ id: 'p1', name: 'Ben', child: false, dietaryNotes: 'nuts', answers: { meal: 'Fish' } },
		{ id: 'p2', name: '', child: false, dietaryNotes: '' }
	];
	await openGuestPage(page, '/r/tok', 'light', { attendee: { plusOnes: 2, children: 0, people } });
	await expect(page.getByText('Grandma')).toBeVisible();
	await page.getByRole('button', { name: 'Edit' }).click();
	await page.getByRole('button', { name: 'I am coming myself' }).click();
	await page.getByRole('button', { name: 'Remove Guest 3' }).click();
	const body = await sent(page, 'Save Changes');
	expect(body.people).toEqual([
		{ id: 'p0', name: '', child: false, dietaryNotes: '' },
		{ id: 'p1', name: 'Ben', child: false, dietaryNotes: 'nuts', answers: { meal: 'Fish' } }
	]);
	expect(body.plusOnes).toBe(1);
});

const drinks = { id: 'drinks', label: 'Drinks', type: 'checkbox', options: ['Wine', 'Water'], required: true, perPerson: true };

/** What the browser says about the first field that is not right. */
const complaint = (page: Page) =>
	page.evaluate(() => document.querySelector<HTMLInputElement>('form :invalid:not(fieldset)')?.validationMessage ?? '');

test('a required group of checkboxes needs one box for each person', async ({ page }) => {
	let requests = 0;
	page.on('request', (r) => (requests += r.method() === 'POST' ? 1 : 0));
	await openGuestPage(page, '/i/tok', 'light', { event: named, data: { questions: [drinks] } });
	await page.locator('#rsvp-name').fill('Anna');
	await page.locator('#rsvp-email').fill('anna@example.com');
	await page.getByRole('button', { name: 'Add a child' }).click();
	const people = page.getByRole('group', { name: 'Who is coming?' }).getByRole('listitem');

	const send = page.getByRole('button', { name: 'Send RSVP' });
	await send.click();
	expect(await complaint(page)).toBe('Please choose at least one option.');
	await expect(people.nth(0).getByLabel('Wine')).toBeFocused();
	await people.nth(0).getByLabel('Water').check();
	await send.click();
	await expect(people.nth(1).getByLabel('Wine')).toBeFocused();
	await people.nth(1).getByLabel('Wine').check();
	await people.nth(1).getByLabel('Wine').uncheck();
	await send.click();
	await expect(people.nth(1).getByLabel('Wine')).toBeFocused();
	expect(requests).toBe(0);
	await people.nth(1).getByLabel('Water').check();
	expect(await sent(page, 'Send RSVP')).toMatchObject({ answers: { drinks: '["Water"]' }, people: [{}, { answers: { drinks: '["Water"]' } }] });
});

test('a guest who replied before a question was there is not stuck', async ({ page }) => {
	const toast = { ...song, id: 'toast', label: 'Toast', required: true };
	const old = { event: named, attendee: { plusOnes: 1, children: 0 }, data: { questions: [drinks, toast] } };
	await openGuestPage(page, '/r/tok', 'light', old);
	await page.getByRole('button', { name: 'Edit' }).click();
	await page.getByText("Can't make it").click();
	expect(await sent(page, 'Save Changes')).toMatchObject({ rsvpStatus: 'declined', answers: {} });

	// Their own answers are enough, but somebody who joins needs one.
	await page.reload();
	await page.getByRole('button', { name: 'Edit' }).click();
	const people = page.getByRole('group', { name: 'Who is coming?' }).getByRole('listitem');
	await page.getByLabel('Toast').fill('Cheers');
	await page.getByRole('button', { name: 'Save Changes' }).click();
	await expect(people.nth(0).getByLabel('Wine')).toBeFocused();
	await people.nth(0).getByLabel('Wine').check();
	await page.getByRole('button', { name: 'Add an adult' }).click();
	await page.getByRole('button', { name: 'Save Changes' }).click();
	await expect(people.nth(2).getByLabel('Wine')).toBeFocused();
	await page.getByRole('button', { name: 'Remove Guest 3' }).click();
	expect(await sent(page, 'Save Changes')).toMatchObject({ plusOnes: 1, answers: { drinks: '["Wine"]', toast: 'Cheers' } });
});

test('without the option, a question for each person is asked once', async ({ page }) => {
	const people = [{ id: 'p0', name: '', child: false, dietaryNotes: '' }, { id: 'p1', name: 'Ben', child: false, dietaryNotes: '', answers: { drinks: '["Wine"]' } }];
	await openGuestPage(page, '/r/tok', 'light', { attendee: { plusOnes: 1, children: 0, people }, data: { questions: [drinks] } });
	await page.getByRole('button', { name: 'Edit' }).click();
	await expect(page.getByLabel('Wine')).toHaveCount(1);
	await page.getByLabel('Water').check();
	expect(await sent(page, 'Save Changes')).toMatchObject({ answers: { drinks: '["Water"]' }, people: [{}, { answers: { drinks: '["Wine"]' } }] });
});
