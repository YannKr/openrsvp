import { test, expect } from '@playwright/test';
import { openGuestPage, templates } from './helpers.js';

test('long words stay inside the card', async ({ context }) => {
	const long = 'Donaudampfschifffahrtsgesellschaft'.repeat(3);
	for (const templateId of templates) {
		const page = await context.newPage();
		await openGuestPage(page, '/i/tok', 'light', {
			event: { title: long, location: long },
			invite: { templateId, heading: `The ${long}`, body: long, footer: long }
		});
		const outside = await page.locator('.invite-card').evaluate((card) => {
			const { left, right } = card.getBoundingClientRect();
			return [...card.querySelectorAll('h1, p, .detail-row span')].filter((el) => {
				const range = document.createRange();
				range.selectNodeContents(el);
				const text = range.getBoundingClientRect();
				return text.left < left || text.right > right;
			}).length;
		});
		expect(outside, templateId).toBe(0);
		await page.close();
	}
});
