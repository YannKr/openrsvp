import { test, expect, type Page } from '@playwright/test';
import { createEventViaAPI, getOrCreateSession, setSessionInBrowser } from './helpers';

const BASE = 'http://localhost:8091';
const RUN_ID = Date.now();
const ORGANIZER_EMAIL = `e2e-guests-organizer-${RUN_ID}@example.com`;

let sessionToken: string;
let eventId: string;

async function openDialog(page: Page) {
	await page.getByRole('button', { name: 'Add Guests' }).click();
	await page.getByRole('menuitem', { name: 'Enter manually' }).click();
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByLabel('Name')).toBeFocused();
	return dialog;
}

async function paste(page: Page, text: string) {
	await page.evaluate((value) => {
		const clipboardData = new DataTransfer();
		clipboardData.setData('text/plain', value);
		document.activeElement!.dispatchEvent(
			new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true })
		);
	}, text);
}

test.describe.serial('Add guests by hand', () => {
	test.beforeAll(async () => {
		sessionToken = await getOrCreateSession(ORGANIZER_EMAIL);
		eventId = (await createEventViaAPI(sessionToken)).id as string;
	});

	test.beforeEach(async ({ page }) => {
		await setSessionInBrowser(page, sessionToken);
		await page.goto(`/events/${eventId}`);
	});

	test('one guest is added and invited, and the list updates', async ({ page }) => {
		const dialog = await openDialog(page);
		await dialog.getByLabel('Name').fill('Ana Ruiz');
		await dialog.getByLabel('Email', { exact: true }).fill('Ana@Example.com');
		await dialog.getByLabel('Send invitation emails').check();
		await dialog.getByRole('button', { name: 'Add Guest' }).click();

		await expect(dialog).toContainText('Added Ana Ruiz.');
		await expect(dialog).toContainText('Invitations on their way: 1.');
		await dialog.getByRole('button', { name: 'Done' }).click();
		await expect(page).toHaveURL(new RegExp(`/events/${eventId}$`));
		await expect(page.getByText('Ana@Example.com')).toBeVisible();
		await expect(page.getByRole('heading', { name: 'Email Delivery' })).toBeVisible();
	});

	test('a pasted list says who was added, who is a duplicate and what is wrong', async ({ page }) => {
		const dialog = await openDialog(page);
		await paste(
			page,
			'Ana <ana@example.com>, Ben Lee <ben@example.com>\nCy, +32 479 12 34 56\nDee, 0479 12 34 56\nEve'
		);
		await expect(dialog.getByLabel('Name')).toHaveCount(5);
		await dialog.getByLabel('Send invitation emails').check();
		await dialog.getByRole('button', { name: 'Add 5 Guests' }).click();

		await expect(dialog).toContainText('Added Ben Lee and Cy.');
		await expect(dialog).toContainText('No invitation for Cy: no email address.');
		await expect(dialog).toContainText('ana@example.com is already on the guest list (Ana Ruiz)');
		await expect(dialog).toContainText('include the country code');
		await expect(dialog).toContainText('an email or a phone number is required');

		// What was refused stays in the form and can be corrected.
		await expect(dialog.getByLabel('Name')).toHaveCount(3);
		await dialog.getByLabel('Phone').nth(1).fill('+32 479 65 43 21');
		await dialog.getByRole('button', { name: 'Remove guest 3' }).click();
		await dialog.getByRole('button', { name: 'Remove guest 1' }).click();
		await dialog.getByRole('button', { name: 'Add Guest' }).click();
		await expect(dialog).toContainText('Added Dee.');
		await dialog.getByRole('button', { name: 'Done' }).click();
		await expect(page.getByText('+32479654321')).toBeVisible();
	});

	test('guests added by hand have a private link and their own source', async () => {
		const res = await fetch(`${BASE}/api/v1/rsvp/event/${eventId}`, {
			headers: { Authorization: `Bearer ${sessionToken}` }
		});
		const guests = (await res.json()).data as Record<string, string>[];
		expect(guests).toHaveLength(4);
		for (const guest of guests) {
			expect(guest.importSource).toBe('manual');
			expect(guest.rsvpToken).toBeTruthy();
		}
	});

	test('the list updates when the dialog closes before the answer', async ({ page }) => {
		await page.route('**/import', async (route) => {
			await new Promise((r) => setTimeout(r, 700));
			await route.continue();
		});
		const dialog = await openDialog(page);
		await dialog.getByLabel('Name').fill('Fay');
		await dialog.getByLabel('Email', { exact: true }).fill('fay@example.com');
		await dialog.getByRole('button', { name: 'Add Guest' }).click();
		await dialog.getByRole('button', { name: 'Cancel' }).click();
		await expect(page.getByText('fay@example.com')).toBeVisible();
	});

	test('the menu leads to the CSV import', async ({ page }) => {
		await page.getByRole('button', { name: 'Add Guests' }).click();
		await page.getByRole('menuitem', { name: 'Import CSV' }).click();
		await expect(page.getByRole('heading', { name: 'Import Guest List' })).toBeVisible();
	});

	test('the actions fit on a phone', async ({ page }) => {
		await page.setViewportSize({ width: 360, height: 740 });
		await page.getByRole('button', { name: 'Add Guests' }).click();
		for (const target of [
			page.getByRole('menuitem', { name: 'Import CSV' }),
			page.getByRole('button', { name: 'Duplicate' }),
			page.getByRole('link', { name: 'Edit', exact: true }).first()
		]) {
			const box = (await target.boundingBox())!;
			expect(box.x).toBeGreaterThanOrEqual(0);
			expect(box.x + box.width).toBeLessThanOrEqual(360);
		}
		// The page as a whole must not scroll sideways either.
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
	});
});
