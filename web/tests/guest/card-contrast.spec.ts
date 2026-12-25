import { test, expect } from '@playwright/test';
import { measureCard, openGuestPage, templates, type Theme } from './helpers.js';

// Every text on every template must be readable (WCAG AA) in both themes,
// whatever colours and photo the host picks.

const photo = (fill: string) =>
	`<svg xmlns="http://www.w3.org/2000/svg" width="400" height="600"><defs><pattern id="p" width="80" height="60" patternUnits="userSpaceOnUse"><path fill="#000" d="M0 0h20v60H0z"/><path fill="#fff" d="M20 0h20v60H20z"/><path fill="#00f" d="M40 0h20v60H40z"/><path fill="#ff0" d="M60 0h20v60H60z"/></pattern></defs><path fill="${fill}" d="M0 0h400v600H0z"/></svg>`;

const withPhoto = '{"backgroundImage":"/api/v1/uploads/photo.svg"}';

const looks: Record<string, Parameters<typeof openGuestPage>[3]> = {
	'the default colours': {},
	white: { invite: { primaryColor: '#ffffff', secondaryColor: '#ffffff' } },
	black: { invite: { primaryColor: '#000000', secondaryColor: '#000000' } },
	'yellow and green': { invite: { primaryColor: '#ffff00', secondaryColor: '#00ff00' } },
	'black and white in short form': { invite: { primaryColor: '#000', secondaryColor: '#fff' } },
	'a black photo': { invite: { customData: withPhoto }, photo: photo('#000') },
	'a white photo': { invite: { customData: withPhoto }, photo: photo('#fff') },
	'a busy photo and yellow': {
		invite: { customData: withPhoto, primaryColor: '#ffff00', secondaryColor: '#ffffff' },
		photo: photo('url(#p)')
	}
};

for (const theme of ['light', 'dark'] as Theme[]) {
	for (const [look, over] of Object.entries(looks)) {
		test(`${theme} theme, ${look}`, async ({ context }) => {
			test.slow();
			const bad: string[] = [];
			for (const templateId of templates) {
				const page = await context.newPage();
				await openGuestPage(page, '/i/tok', theme, { ...over, invite: { ...over?.invite, templateId } });
				const measured = await measureCard(page);
				expect(measured.map((m) => m.part)).toEqual([
					'card-heading', 'event-title', 'detail-row', 'detail-row', 'card-body', 'card-footer'
				]);
				if (process.env.SHOW_CONTRAST) {
					console.log([theme, look, templateId, ...measured.map((m) => m.ratio)].join('\t'));
				}
				bad.push(...measured.filter((m) => m.ratio < m.needed).map((m) => `${templateId} ${m.part}: ${m.ratio}, needs ${m.needed}`));
				await page.close();
			}
			expect(bad).toEqual([]);
		});
	}
}
