import { test, expect, type Page } from '@playwright/test';
import { openGuestPage } from './helpers.js';

// The illustrated designs: the guest's card and its opening, the host's
// designer, and the page to print.

const templateId = 'dino-tea-party';
const title = 'Maya is turning 5';

test('the card shows the event, and the guest downloads one design only', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => asked.push(new URL(r.url()).pathname));
	await openGuestPage(page, '/i/tok', 'light', { event: { title }, invite: { templateId } });
	const card = page.locator('.invite-card');
	await expect(card.getByRole('heading', { name: title })).toBeVisible();
	await expect(card.getByRole('img', { name: /dinosaur/ }).first()).toBeVisible();
	await expect(card.getByText('Join us for a wonderful celebration.')).toBeVisible();
	await expect(card.getByText('We hope to see you there!')).toBeVisible();
	expect(asked.filter((path) => path.startsWith('/designs/'))).toEqual([`/designs/${templateId}.svg`]);
});

test('other cards download nothing of the designs', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => asked.push(r.url()));
	await openGuestPage(page, '/i/tok', 'light', { invite: { templateId: 'confetti' } });
	await page.waitForLoadState('networkidle');
	expect(asked.filter((url) => url.includes('/designs/') || /fraunces|baloo|fredoka/.test(url))).toEqual([]);
});

test('a card title and colours of the host’s choice', async ({ page }) => {
	await openGuestPage(page, '/i/tok', 'light', { event: { title: 'Party' }, invite: { templateId, customData: JSON.stringify({ title, colorway: 'Berry dusk' }) } });
	const card = page.locator('.invite-card');
	await expect(card.getByRole('heading', { name: title })).toBeVisible();
	expect(await card.locator('.drawing').evaluate((el) => getComputedStyle(el).getPropertyValue('--d1').trim())).toBe('#43264F');
});

test('the card looks the same in both themes', async ({ browser }) => {
	const shots: Buffer[] = [];
	for (const theme of ['light', 'dark'] as const) {
		const context = await browser.newContext({ reducedMotion: 'reduce', viewport: { width: 375, height: 900 } });
		const page = await context.newPage();
		await openGuestPage(page, '/i/tok', theme, { invite: { templateId } });
		await page.locator('.box.ready').waitFor();
		await page.waitForTimeout(400);
		// Inside the round corners, where the page shows.
		await page.addStyleTag({ content: '.invite-card .card { border-radius: 0 !important }' });
		const { x, y, width, height } = (await page.locator('.invite-card .card .card').boundingBox())!;
		shots.push(await page.screenshot({ clip: { x, y, width: Math.floor(width), height: Math.floor(height) } }));
		await context.close();
	}
	expect(shots[0].equals(shots[1])).toBe(true);
});

test('a design from another version shows a plain card', async ({ page }) => {
	await openGuestPage(page, '/i/tok', 'light', { event: { title }, invite: { templateId: 'no-such-design', heading: '' } });
	await expect(page.locator('.invite-card.default-template').getByRole('heading', { name: title })).toBeVisible();
});

test.describe('the opening', () => {
	const open = (page: Page) => openGuestPage(page, '/i/tok', 'light', { event: { title }, invite: { templateId } });
	const envelope = (page: Page) => page.locator('.envelope');

	test('plays once, and the reply form works from the start', async ({ page }) => {
		await open(page);
		await expect(envelope(page).first()).toBeAttached();
		const start = Date.now();
		// Nothing lies over the form.
		const field = page.getByLabel(/Your Name/);
		expect(await field.evaluate((el) => {
			el.scrollIntoView({ block: 'center' });
			const box = el.getBoundingClientRect();
			return document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2) === el;
		})).toBe(true);
		await expect(envelope(page)).toHaveCount(0, { timeout: 2600 });
		expect(Date.now() - start).toBeLessThan(2600);
		await page.reload();
		await page.locator('.box.ready').waitFor();
		await expect(envelope(page)).toHaveCount(0);
	});

	test('a tap skips it and nothing on the page moves', async ({ page }) => {
		await open(page);
		await expect(envelope(page).first()).toBeAttached();
		const form = page.getByRole('heading', { name: 'Your Response' });
		const before = await form.boundingBox();
		await page.mouse.click(180, 300);
		await expect(envelope(page)).toHaveCount(0, { timeout: 300 });
		await expect(page.getByRole('heading', { name: title })).toBeVisible();
		expect(await form.boundingBox()).toEqual(before);
	});

	test('people who ask for less motion get none', async ({ browser }) => {
		const context = await browser.newContext({ reducedMotion: 'reduce' });
		const page = await context.newPage();
		await open(page);
		await page.locator('.box.ready').waitFor();
		await expect(envelope(page)).toHaveCount(0);
		expect(await page.evaluate(() => document.getAnimations().filter((a) => a.effect && (a.effect as KeyframeEffect).target?.closest('.invite-card')).length)).toBe(0);
		await context.close();
	});
});

type Saved = Record<string, string>;

async function asHost(page: Page, path: string, invite: Saved | null, status = 'published') {
	const saved: Saved[] = [];
	await page.route('**/api/v1/**', (route) => {
		const { pathname } = new URL(route.request().url());
		const data = (json: unknown) => route.fulfill({ json: { data: json } });
		if (pathname.endsWith('/auth/me')) return data({ id: 'o1', email: 'host@example.com', name: 'Host', timezone: 'UTC' });
		if (pathname.endsWith('/invite/event/e1')) {
			if (route.request().method() !== 'PUT') return invite ? data(invite) : route.fulfill({ status: 404, json: { message: 'none' } });
			saved.push(route.request().postDataJSON());
			return data({});
		}
		if (pathname.endsWith('/events/e1'))
			return data({ id: 'e1', title: 'Birthday', status, shareToken: 'tok', eventDate: '2031-06-14T13:00:00Z', location: '12 Garden Lane', timezone: 'UTC' });
		return data([]);
	});
	await page.goto(path);
	return saved;
}

test.describe('the designer', () => {
	const describeIt = 'dinosaur tea party for Maya, turning 5, purple';
	const sentence = (page: Page) => page.getByLabel('Describe your party, or search');
	const design = (page: Page) => page.getByRole('button', { name: 'Dinosaur tea party', exact: true });
	const save = async (page: Page) => {
		await page.getByRole('button', { name: 'Save Invite Design' }).click();
		await expect(page.getByText('Design saved', { exact: true })).toBeVisible();
	};

	test('one sentence gives a design, colours and words', async ({ page }) => {
		const saved = await asHost(page, '/events/e1/invite', null);
		await sentence(page).fill(describeIt);
		await expect(page.getByText('The best matches come first.')).toBeVisible();
		await expect(page.locator('.thumb').first()).toHaveAccessibleName('Dinosaur tea party');
		await design(page).click();
		await expect(page.locator('.invite-card').getByRole('heading', { name: title })).toBeVisible();
		await save(page);
		expect(saved[0]).toMatchObject({ templateId, heading: 'You’re invited to a dinosaur tea party' });
		expect(JSON.parse(saved[0].customData)).toEqual({ title, colorway: 'Berry dusk' });
	});

	test('it says so when nothing fits', async ({ page }) => {
		await asHost(page, '/events/e1/invite', null);
		await sentence(page).fill('zorbing with accordions and a helicopter');
		await expect(page.getByText('No design shows “helicopter” yet. These come closest.')).toBeVisible();
		await sentence(page).fill('qwertz');
		await expect(page.getByText(/We found nothing in that/)).toBeVisible();
	});

	test('choosing a design keeps the host’s own words and earlier choices', async ({ page }) => {
		const mine = { templateId: 'confetti', heading: 'Come over', body: 'Bring cake', footer: 'Bye', primaryColor: '#112233', secondaryColor: '#445566', font: 'Georgia', customData: '{"backgroundImage":"/api/v1/uploads/a.png","other":1}' };
		const saved = await asHost(page, '/events/e1/invite', mine);
		await sentence(page).fill(describeIt);
		await expect(page.getByText('The best matches come first.')).toBeVisible();
		await design(page).click();
		await save(page);
		const { customData, ...rest } = saved[0];
		expect(rest).toEqual({ ...mine, templateId, customData: undefined });
		expect(JSON.parse(customData)).toEqual({ backgroundImage: '/api/v1/uploads/a.png', other: 1, colorway: 'Berry dusk' });

		// The proposal is one button away, and so is the way back.
		await page.getByRole('button', { name: 'Use these words' }).click();
		await expect(page.getByLabel('Heading')).toHaveValue('You’re invited to a dinosaur tea party');
		await expect(page.getByLabel('Title on the card')).toHaveValue(title);
		await page.getByRole('button', { name: 'Put them back' }).click();
		await expect(page.getByLabel('Heading')).toHaveValue('Come over');
		await expect(page.getByLabel('Title on the card')).toHaveValue('');

		// Back to the card with the photo, which is still there.
		await page.getByRole('button', { name: 'Classic', exact: true }).click();
		await page.getByRole('button', { name: /Chalkboard/ }).click();
		await expect(page.getByAltText('Background preview')).toBeVisible();
		await save(page);
		expect(saved[1]).toMatchObject({ templateId: 'chalkboard', heading: 'Come over', primaryColor: '#112233', font: 'Georgia' });
	});

	test('it fits a phone', async ({ page }) => {
		await asHost(page, '/events/e1/invite', { templateId, heading: 'Hi', customData: '{}' });
		await page.locator('.thumb').first().waitFor();
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(375);
		await page.getByRole('button', { name: /See the preview/ }).click();
		await expect(page.locator('.invite-card')).toBeInViewport();
	});
});

test('the printed card has its size, bleed, marks and a QR code', async ({ page }) => {
	await asHost(page, '/events/e1/invite/print', { templateId, heading: 'Hi', body: 'Bring cake', footer: '', customData: '{}' });
	const inches = async (selector: string) => {
		const box = (await page.locator(selector).first().boundingBox())!;
		return [box.width / 96, box.height / 96].map((v) => Math.round(v * 1000) / 1000);
	};
	await page.locator('.code svg').waitFor();
	expect(await inches('.sheet .card')).toEqual([5, 7]);
	expect(await inches('.bleed')).toEqual([5.25, 7.25]);
	expect(await inches('.sheet')).toEqual([6, 8]);
	expect((await inches('.code svg'))[0]).toBeCloseTo(0.8, 1);
	await expect(page.locator('.marks path')).toHaveCount(1);
	// The code does not cover the words.
	const code = (await page.locator('.code').boundingBox())!;
	for (const line of await page.locator('.card .content > *').all()) {
		const box = (await line.boundingBox())!;
		expect(box.x + box.width <= code.x || box.y + box.height <= code.y).toBe(true);
	}
	await page.getByLabel('QR code').selectOption('back');
	await expect(page.locator('.sheet')).toHaveCount(2);
	await expect(page.locator('.back')).toContainText('Bring cake');
});

test('a card without a drawing is not for print', async ({ page }) => {
	await asHost(page, '/events/e1/invite/print', { templateId: 'confetti', customData: '{}' });
	await expect(page.getByText(/Only the illustrated designs can be printed/)).toBeVisible();
});
