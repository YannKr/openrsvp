import { test, expect, type Page } from '@playwright/test';
import { measurePage, openGuestPage, setTheme, type Theme } from './helpers.js';

// Every text on the guest pages must be readable (WCAG AA) in both themes, in
// each state a guest can meet.

type Over = NonNullable<Parameters<typeof openGuestPage>[3]>;
type State = [name: string, open: (page: Page, theme: Theme) => Promise<unknown>];

const fail = (message: string) => ({ status: 400, json: { error: 'x', message } });
const invite = (over: Over = {}) => (page: Page, theme: Theme) => openGuestPage(page, '/i/tok', theme, over);
const manage = (over: Over = {}) => (page: Page, theme: Theme) => openGuestPage(page, '/r/tok', theme, over);

const description = `See https://example.com for the map. ${'word '.repeat(200)}`;
const questions = [
	{ id: 'q1', type: 'text', label: 'Favourite song', options: [], required: true },
	{ id: 'q2', type: 'select', label: 'Main course', options: ['Fish', 'Pasta'], required: false },
	{ id: 'q3', type: 'checkbox', label: 'Extras', options: ['Cake'], required: true }
];
const attendance = { headcount: 60, names: Array.from({ length: 60 }, (_, i) => `Guest ${i}`) };
const comments = {
	json: { data: { comments: [{ id: 'c1', authorName: 'Sam', body: 'See you!', createdAt: '2031-01-01T10:00:00Z' }], hasMore: true, nextCursor: 'x' } }
};
const messages = {
	json: {
		data: [
			{ id: 'm1', senderType: 'attendee', subject: 'Parking', body: 'Is there any?', createdAt: '2031-01-01T10:00:00Z' },
			{ id: 'm2', senderType: 'organizer', subject: 'Parking', body: 'Yes.', createdAt: '2031-01-02T10:00:00Z' }
		]
	}
};
const soon = () => new Date(Date.now() + 5 * 3600_000).toISOString();

async function reply(page: Page) {
	await page.getByLabel(/Your Name/).fill('Sam');
	await page.getByLabel(/Email Address/).fill('sam@example.com');
	await page.getByRole('button', { name: 'Send RSVP' }).click();
}

async function unsubscribe(page: Page, theme: Theme, path: string, get?: object, post?: object) {
	await setTheme(page, theme);
	await page.route('**/api/v1/**', (route) => route.fulfill((route.request().method() === 'POST' ? post : get) ?? { json: { data: {} } }));
	await page.goto(path);
	await page.getByRole('heading').waitFor();
}
const link = { json: { data: { email: 'sam@example.com' } } };

const states: State[] = [
	['/i, with everything', invite({
		event: { description, rsvpDeadline: soon(), maxCapacity: 100, spotsLeft: 40, commentsEnabled: true },
		data: { attendance, questions },
		answers: { '/comments/public/tok': comments }
	})],
	['/i, nobody yet', invite({ data: { attendance: { headcount: 0 } }, event: { commentsEnabled: true }, answers: { '/comments/public/tok': { json: { data: { comments: [] } } } } })],
	['/i, full', invite({ event: { atCapacity: true, maxCapacity: 10, spotsLeft: 0 } })],
	['/i, waitlist', invite({ event: { atCapacity: true, waitlistEnabled: true } })],
	['/i, closed', invite({ event: { rsvpsClosed: true } })],
	['/i, replied', async (page, theme) => {
		await invite({ event: { commentsEnabled: true }, answers: { '/comments/public/tok': comments } })(page, theme);
		await reply(page);
		await page.getByText('RSVP Received!').waitFor();
		await page.getByPlaceholder('Leave a message...').fill('Hello');
	}],
	['/i, errors', async (page, theme) => {
		await invite({ answers: { '/lookup': fail('Please try again later.') } })(page, theme);
		await page.route('**/rsvp/public/tok', (route) => route.fulfill(fail('That did not work.')));
		await reply(page);
		await page.getByText('That did not work.').waitFor();
		await page.getByRole('button', { name: /Already RSVP/ }).click();
		await page.locator('#lookup-email').fill('sam@example.com');
		await page.getByRole('button', { name: 'Send me a link' }).click();
		await page.getByText('Please try again later.').waitFor();
	}],
	['/i, not found', async (page, theme) => {
		await setTheme(page, theme);
		await page.route('**/api/v1/**', (route) => route.fulfill({ status: 404, json: { error: 'x', message: 'x' } }));
		await page.goto('/i/tok');
		await page.getByText('Invitation Not Found').waitFor();
	}],
	['/i, reporting a problem', async (page, theme) => {
		await invite()(page, theme);
		await page.getByRole('button', { name: 'Report a problem' }).click();
	}],
	['/r, attending', manage({ event: { description }, data: { attendance }, answers: { '/messages/attendee/tok': messages } })],
	['/r, maybe', manage({ attendee: { rsvpStatus: 'maybe', dietaryNotes: 'No nuts' }, answers: { '/messages/attendee/tok': { json: { data: [] } } } })],
	['/r, declined, full and closed', manage({ attendee: { rsvpStatus: 'declined' }, event: { atCapacity: true, rsvpsClosed: true } })],
	['/r, waitlisted', manage({ attendee: { rsvpStatus: 'waitlisted' }, data: { waitlistPosition: 2 }, event: { atCapacity: true, waitlistEnabled: true } })],
	['/r, editing', async (page, theme) => {
		await manage({ data: { questions }, attendee: { rsvpStatus: 'declined' }, event: { atCapacity: true } })(page, theme);
		await page.getByRole('button', { name: 'Edit' }).click();
		await page.route('**/rsvp/public/token/tok', (route) => route.fulfill(fail('That did not work.')));
		await page.getByLabel('Favourite song').fill('Yes');
		await page.getByRole('button', { name: 'Save Changes' }).click();
		await page.getByText('That did not work.').waitFor();
		await page.getByRole('button', { name: 'New Message' }).click();
	}],
	['/i, naming the party', async (page, theme) => {
		await invite({ event: { namedGuestsEnabled: true, childCountEnabled: true } })(page, theme);
		await page.getByRole('button', { name: 'Add a child' }).click();
	}],
	['/r, a named party', manage({
		event: { namedGuestsEnabled: true, childCountEnabled: true },
		attendee: { plusOnes: 1, children: 1, people: [{ id: 'a', name: '', child: false, dietaryNotes: '' }, { id: 'b', name: 'Tom', child: true, dietaryNotes: 'Nuts' }] }
	})],
	['/unsubscribe, confirm', (page, theme) => unsubscribe(page, theme, '/unsubscribe?token=t', link)],
	['/unsubscribe, bad link', (page, theme) => unsubscribe(page, theme, '/unsubscribe')],
	['/unsubscribe, done', async (page, theme) => {
		await unsubscribe(page, theme, '/unsubscribe?token=t', link);
		await page.getByRole('button', { name: 'Unsubscribe' }).click();
		await page.getByText("You've been unsubscribed").waitFor();
	}],
	['/unsubscribe, failed', async (page, theme) => {
		await unsubscribe(page, theme, '/unsubscribe?token=t', link, fail('Please try again later.'));
		await page.getByRole('button', { name: 'Unsubscribe' }).click();
		await page.getByText('Something went wrong').waitFor();
	}]
];

for (const theme of ['light', 'dark'] as Theme[]) {
	for (const [name, open] of states) {
		test(`${theme} theme, ${name}`, async ({ page }) => {
			await open(page, theme);
			const measured = await measurePage(page);
			expect(measured.length).toBeGreaterThan(0);
			const bad = measured.filter((m) => m.ratio < m.needed);
			expect([...new Set(bad.map((m) => `${m.part}: ${m.ratio}, needs ${m.needed}`))]).toEqual([]);
		});
	}

	test(`${theme} theme, attendance options`, async ({ page }) => {
		for (const path of ['/i/tok', '/r/tok'] as const) {
			await page.setViewportSize({ width: 375, height: 812 });
			await page.unrouteAll();
			await openGuestPage(page, path, theme, { event: { atCapacity: true }, attendee: { rsvpStatus: 'maybe' } });
			if (path === '/r/tok') await page.getByRole('button', { name: 'Edit' }).click();
			const radio = (value: string) => page.locator(`.rsvp-option input[value="${value}"]`);
			await expect(radio('attending')).toBeDisabled();

			const surface = await page.locator('form').first().evaluate((el) => getComputedStyle(el.parentElement!).backgroundColor);
			for (const value of ['maybe', 'declined']) {
				await radio(value).focus();
				await page.keyboard.press('Space');
				await expect(radio(value)).toBeChecked();
				// The edges tell which are options, which one is chosen, and which has the focus.
				const edges = await page.locator('.rsvp-option').evaluateAll((all) =>
					all.map((el) => {
						const style = getComputedStyle(el);
						return { border: style.borderTopColor, outline: style.outlineStyle === 'none' ? null : style.outlineColor };
					})
				);
				for (const { border } of edges) expect(ratio(border, surface), border).toBeGreaterThanOrEqual(3);
				const focused = edges.filter((e) => e.outline);
				expect(focused).toHaveLength(1);
				expect(ratio(focused[0].outline!, surface)).toBeGreaterThanOrEqual(3);

				const texts = (await measurePage(page)).filter((m) => /^(I'll be there!|Attending|Full|Maybe|Can't make it)$/.test(m.part));
				expect(texts).toHaveLength(4);
				for (const m of texts) expect(m.ratio, `${path} ${value} ${m.part}`).toBeGreaterThanOrEqual(4.5);
			}
		}
	});
}

function ratio(a: string, b: string): number {
	const [x, y] = [a, b].map((color) => {
		const [r, g, bl] = color.match(/[\d.]+/g)!.slice(0, 3).map((v) => (Number(v) / 255 <= 0.04045 ? Number(v) / 255 / 12.92 : ((Number(v) / 255 + 0.055) / 1.055) ** 2.4));
		return 0.2126 * r + 0.7152 * g + 0.0722 * bl;
	});
	return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}
