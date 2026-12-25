import { expect, type Browser, type BrowserContextOptions, type Page } from '@playwright/test';
import type { Instance } from './instance.js';

export const passphrase = 'violet kettle under seven stairs';

export interface HostedParty {
	page: Page;
	id: string;
	/** The invitation link. */
	link: string;
	code: string;
}

/** Signs the host in and creates a sealed event through the pages. */
export async function createParty(browser: Browser, server: Instance, fields: { title: string; place: string; description: string; passphrase?: string }, options: BrowserContextOptions = {}): Promise<HostedParty> {
	const context = await browser.newContext(options);
	await server.signInBrowser(context, 'host@example.com');
	const page = await context.newPage();
	await page.goto(`${server.url}/events/new`);
	await page.getByRole('link', { name: 'Create a sealed event' }).click();
	// The page before has fields with the same names.
	await expect(page.getByRole('heading', { name: 'Create a Sealed Event' })).toBeVisible();
	await page.getByLabel('Event Title').fill(fields.title);
	await page.getByLabel('Event Date').fill('2031-06-14T15:00');
	await page.getByLabel('Location').fill(fields.place);
	await page.getByLabel('Description').fill(fields.description);
	await page.getByRole('button', { name: 'Choose my own' }).click();
	await page.locator('#input-passphrase').fill(fields.passphrase ?? passphrase);
	await page.getByLabel('Repeat the passphrase').fill(fields.passphrase ?? passphrase);
	await page.getByRole('button', { name: 'Next: recovery code' }).click();
	const code = (await page.getByTestId('recovery-code').innerText()).trim();
	await page.getByLabel('Type the last four').fill(code.slice(-4).toLowerCase());
	await page.getByRole('button', { name: 'Create Sealed Event' }).click();
	const link = page.getByLabel('Invitation link');
	await expect(link).toHaveValue(/#1i\./);
	return { page, id: page.url().split('/').pop()!, link: await link.inputValue(), code };
}

export interface Answer {
	name: string;
	status?: "I'll be there" | 'Maybe' | "Can't make it";
	diet?: string;
	companion?: { name: string; diet?: string; child?: boolean };
	contact?: string;
	note?: string;
}

export async function fillAnswer(page: Page, answer: Answer) {
	await page.getByLabel('Your Name').fill(answer.name);
	if (answer.status) await page.getByText(answer.status, { exact: true }).click();
	if (answer.diet) await page.getByPlaceholder('Diet or allergies').first().fill(answer.diet);
	if (answer.companion) {
		await page.getByRole('button', { name: answer.companion.child ? 'Add a child' : 'Add an adult' }).click();
		await page.getByPlaceholder('Name, if you know it').last().fill(answer.companion.name);
		if (answer.companion.diet) await page.getByPlaceholder('Diet or allergies').last().fill(answer.companion.diet);
	}
	if (answer.contact) await page.getByLabel('How the host can reach you').fill(answer.contact);
	if (answer.note) await page.getByLabel('Message to the host').fill(answer.note);
}

/** Answers in a browser of their own and returns the page and the guest's link. */
export async function answerParty(browser: Browser, link: string, answer: Answer, options: BrowserContextOptions = {}): Promise<{ page: Page; own: string }> {
	const page = await (await browser.newContext(options)).newPage();
	await page.goto(link);
	await fillAnswer(page, answer);
	await page.getByRole('button', { name: 'Send my answer' }).click();
	const own = page.getByLabel('Your own link');
	await expect(own).toHaveValue(/#1r\./);
	return { page, own: await own.inputValue() };
}

/** Opens the event on a device that never saw it. */
export async function openElsewhere(browser: Browser, server: Instance, id: string, options: BrowserContextOptions = {}): Promise<Page> {
	const context = await browser.newContext(options);
	await server.signInBrowser(context, 'host@example.com');
	const page = await context.newPage();
	await page.goto(`${server.url}/events/sealed/${id}`);
	return page;
}
