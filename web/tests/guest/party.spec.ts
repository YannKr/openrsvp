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
