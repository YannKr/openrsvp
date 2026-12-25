import { test, expect, type Page } from '@playwright/test';
import { openGuestPage, templates } from './helpers.js';

const decorations = '.decor-emoji, [class*="decor-"], [class*="confetti-dot"], [class*="sparkle"], [class*="chalk-dot"]';
const emoji = /\p{Extended_Pictographic}/u;

for (const path of ['/i/tok', '/r/tok'] as const) {
	test(`${path} respects the decorations switch`, async ({ context }) => {
		for (const templateId of templates) {
			for (const customData of ['{}', '{"decorations":false}']) {
				const page = await context.newPage();
				await openGuestPage(page, path, 'light', { invite: { templateId, customData } });
				const card = page.locator('.invite-card');
				const shown = (await card.locator(decorations).count()) > 0;
				expect(shown, `${templateId} ${customData}`).toBe(customData === '{}' && templateId !== 'clean-minimal');
				if (!shown) expect(await card.innerText()).not.toMatch(emoji);
				await page.close();
			}
		}
	});
}

async function openDesigner(page: Page, customData: string) {
	const saved: Record<string, unknown>[] = [];
	await page.route('**/api/v1/**', (route) => {
		const path = new URL(route.request().url()).pathname;
		if (path.endsWith('/auth/me')) return route.fulfill({ json: { data: { id: 'o1', email: 'host@example.com', name: 'Host' } } });
		if (path.endsWith('/invite/event/e1')) {
			if (route.request().method() === 'PUT') saved.push(JSON.parse(route.request().postDataJSON().customData));
			return route.fulfill({ json: { data: { templateId: 'confetti', customData } } });
		}
		if (path.endsWith('/events/e1')) return route.fulfill({ json: { data: { id: 'e1', title: 'Party', status: 'draft' } } });
		return route.fulfill({ json: { data: [] } });
	});
	await page.goto('/events/e1/invite');
	const save = async () => {
		await page.getByRole('button', { name: 'Save Invite Design' }).click();
		await expect(page.getByText('Design saved', { exact: true })).toBeVisible();
	};
	return { saved, save, box: page.getByLabel(/Show decorations/), dots: page.locator('.invite-card .confetti-dot') };
}

test('the designer turns decorations off and keeps the rest', async ({ page }) => {
	const { saved, save, box, dots } = await openDesigner(page, '{"backgroundImage":"/api/v1/uploads/a.png","other":1}');
	await expect(box).toBeChecked();
	await expect(dots).toHaveCount(20);
	await box.uncheck();
	await expect(dots).toHaveCount(0);
	await save();
	expect(saved).toEqual([{ backgroundImage: '/api/v1/uploads/a.png', other: 1, decorations: false }]);
});

test('the designer loads the switch and turns decorations back on', async ({ page }) => {
	const { saved, save, box } = await openDesigner(page, '{"decorations":false}');
	await expect(box).not.toBeChecked();
	await box.check();
	await save();
	expect(saved).toEqual([{}]);
});
