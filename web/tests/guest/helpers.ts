import type { Page } from '@playwright/test';

export const templates = [
	'balloon-party', 'confetti', 'unicorn-magic', 'superhero', 'garden-picnic',
	'elegant-affair', 'clean-minimal', 'tropical-vibes', 'vintage-retro', 'chalkboard'
];

export type Theme = 'light' | 'dark';

const event = {
	id: 'e1',
	title: "Mia's 6th Birthday",
	description: '',
	eventDate: '2031-06-14T13:00:00Z',
	location: '12 Garden Lane, Springfield',
	timezone: 'Europe/Brussels',
	contactRequirement: 'email'
};

const invite = {
	templateId: 'balloon-party',
	heading: "You're Invited!",
	body: 'Join us for a wonderful celebration.\nBring your swimsuit.',
	footer: 'We hope to see you there!',
	// The colours the invite designer starts with.
	primaryColor: '#4F46E5',
	secondaryColor: '#EC4899',
	font: 'Inter',
	customData: '{}'
};

/** Opens a guest page with a made-up event instead of a backend. */
export async function openGuestPage(
	page: Page,
	path: '/i/tok' | '/r/tok',
	theme: Theme,
	over: { event?: Partial<typeof event>; invite?: Partial<typeof invite>; photo?: string } = {}
) {
	await page.addInitScript((t) => {
		localStorage.setItem('theme', t);
		// The card scatters its dots at random: the same way in every run.
		let seed = 1;
		Math.random = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
	}, theme);
	await page.route('**/api/v1/**', (route) => {
		const url = new URL(route.request().url());
		if (url.pathname.startsWith('/api/v1/uploads/')) {
			return route.fulfill({ contentType: 'image/svg+xml', body: over.photo ?? '' });
		}
		if (url.pathname.startsWith('/api/v1/rsvp/public/')) {
			return route.fulfill({
				json: {
					data: {
						event: { ...event, ...over.event },
						invite: { ...invite, ...over.invite },
						attendee: { id: 'a1', name: 'Sam', email: 'sam@example.com', rsvpStatus: 'attending', plusOnes: 0 },
						shareToken: 'tok'
					}
				}
			});
		}
		return route.fulfill({ json: { data: {} } });
	});
	await page.goto(path);
	await page.locator('.invite-card').waitFor();
	await page.evaluate(() => document.fonts.ready);
}

export interface Measured {
	part: string;
	ratio: number;
	needed: number;
}

/**
 * Measures the contrast of every text on the card as the browser draws it: one
 * picture with the text hidden, one with the text's own paint filling its box,
 * compared pixel by pixel where the letters are. Returns the worst pixel.
 */
export async function measureCard(page: Page): Promise<Measured[]> {
	const card = page.locator('.invite-card');
	await page.evaluate(() => {
		for (const a of document.getAnimations()) {
			// Halfway, floating dots are at their most opaque.
			const t = a.effect!.getComputedTiming();
			a.pause();
			a.currentTime = (t.delay ?? 0) + Number(t.duration) / 2;
		}
	});
	const css = (rules: string) => page.addStyleTag({ content: rules });
	const text = '.card-heading, .event-title, .detail-row span, .card-body p, .card-footer p';
	await css(`.invite-card :is(${text}) { text-shadow: none !important; }`);

	const parts = await card.evaluate((el, selector) => {
		const at = el.getBoundingClientRect();
		return [...el.querySelectorAll<HTMLElement>(selector)].map((node) => {
			const range = document.createRange();
			range.selectNodeContents(node);
			const style = getComputedStyle(node);
			const size = parseFloat(style.fontSize);
			const large = size >= 24 || (size >= 18.66 && Number(style.fontWeight) >= 700);
			return {
				part: (node.closest('.detail-row, .card-body, .card-footer') ?? node).className.split(' ')[0],
				needed: large ? 3 : 4.5,
				rects: [...range.getClientRects()].map((r) => [r.left - at.left, r.top - at.top, r.width, r.height])
			};
		});
	}, text);

	const hidden = await css(
		`.invite-card :is(${text}) { background: none !important; color: transparent !important; -webkit-text-fill-color: transparent !important; }`
	);
	const behind = (await card.screenshot()).toString('base64');
	await hidden.evaluate((el) => (el as HTMLElement).remove());

	// A gradient heading shows its gradient once it is no longer clipped to the
	// letters; any other text fills its box with its own colour.
	await card.evaluate((el, selector) => {
		for (const node of el.querySelectorAll<HTMLElement>(selector)) {
			const style = getComputedStyle(node);
			if (style.backgroundClip === 'text') {
				node.style.setProperty('background-clip', 'border-box', 'important');
				node.style.setProperty('-webkit-background-clip', 'border-box', 'important');
			} else {
				node.style.setProperty('background', style.color, 'important');
				node.style.setProperty('color', 'transparent', 'important');
			}
		}
	}, text);
	const ink = (await card.screenshot()).toString('base64');

	return page.evaluate(
		async ([a, b, list]) => {
			const pixels = async (png: string) => {
				const img = new Image();
				img.src = `data:image/png;base64,${png}`;
				await img.decode();
				const canvas = document.createElement('canvas');
				canvas.width = img.width;
				canvas.height = img.height;
				const ctx = canvas.getContext('2d')!;
				ctx.drawImage(img, 0, 0);
				return ctx.getImageData(0, 0, img.width, img.height);
			};
			const lum = (d: Uint8ClampedArray, i: number) => {
				const f = (v: number) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
				return 0.2126 * f(d[i]) + 0.7152 * f(d[i + 1]) + 0.0722 * f(d[i + 2]);
			};
			const [bg, fg] = [await pixels(a), await pixels(b)];
			return list.map(({ part, needed, rects }) => {
				let ratio = 21;
				for (const [left, top, w, h] of rects) {
					// One pixel in, so that the box's soft edge does not count.
					for (let y = Math.ceil(top) + 1; y < top + h - 2; y++) {
						for (let x = Math.ceil(left) + 1; x < left + w - 2; x++) {
							const i = (y * bg.width + x) * 4;
							const [p, q] = [lum(bg.data, i), lum(fg.data, i)];
							ratio = Math.min(ratio, (Math.max(p, q) + 0.05) / (Math.min(p, q) + 0.05));
						}
					}
				}
				return { part, needed, ratio: Math.round(ratio * 100) / 100 };
			});
		},
		[behind, ink, parts] as const
	);
}
