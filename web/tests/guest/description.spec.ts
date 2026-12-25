import { test, expect } from '@playwright/test';
import { openGuestPage } from './helpers.js';

for (const path of ['/i/tok', '/r/tok'] as const) {
	test.describe(path, () => {
		const box = 'section[aria-labelledby="event-description-title"]';

		test('shows the description with its line breaks', async ({ page }) => {
			await openGuestPage(page, path, 'light', { event: { description: 'Bring:\n- a towel\n- a friend\n' } });
			const text = page.locator(`${box} p`);
			await expect(text).toBeVisible();
			expect(await text.innerText()).toBe('Bring:\n- a towel\n- a friend');
		});

		test('shows nothing without a description', async ({ page }) => {
			await openGuestPage(page, path, 'light', { event: { description: ' \n ' } });
			await expect(page.locator(box)).toHaveCount(0);
		});

		test('links only web addresses, and never reads HTML', async ({ page }) => {
			await openGuestPage(page, path, 'light', {
				event: {
					description: [
						'Map (https://maps.example/a_(b)?q=1&r=2). See www.example.com!',
						'javascript:alert(1) data:text/html,x ftp://files.example/x',
						'https://bank.example@evil.example/ https://a\u202Emoc.example http://',
						'<img src=x onerror="window.hacked=1"><b>bold</b> <a href="javascript:window.hacked=1">x</a>'
					].join('\n')
				}
			});
			const links = page.locator(`${box} p a`);
			expect(await links.evaluateAll((all) => all.map((a) => [a.textContent, a.getAttribute('href')]))).toEqual([
				['https://maps.example/a_(b)?q=1&r=2', 'https://maps.example/a_(b)?q=1&r=2'],
				['www.example.com', 'https://www.example.com/'],
				['https://a', 'https://a/']
			]);
			await expect(links.first()).toHaveAttribute('rel', /noopener noreferrer/);
			await expect(page.locator(`${box} p :not(a)`)).toHaveCount(0);
			await expect(page.locator(`${box} p`)).toContainText('<b>bold</b>');
			expect(await page.evaluate(() => 'hacked' in window)).toBe(false);
		});

		test('folds a long description and never widens the page', async ({ page }) => {
			const url = `https://example.com/${'x'.repeat(300)}`;
			const description = `${'word '.repeat(110)}${url} ${'W'.repeat(2000)} the end`;
			await openGuestPage(page, path, 'light', { event: { description } });
			const text = page.locator(`${box} p`);
			// The fold does not cut the link in two.
			await expect(text.locator('a')).toHaveAttribute('href', url);
			await expect(text).not.toContainText('the end');
			await page.getByRole('button', { name: 'Show more' }).click();
			await expect(text).toContainText('the end');
			expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
			await page.getByRole('button', { name: 'Show less' }).click();
			await expect(text).not.toContainText('the end');
		});
	});
}
