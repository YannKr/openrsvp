import { test, expect, type Page } from '@playwright/test';
import { setTheme } from './helpers.js';

// The host's seating plan with a made-up server, like the guest pages here.

const person = (id: string, party: string, more = {}) => ({
	id, name: id, party, partyName: party, child: false, dietaryNotes: '', status: 'attending', ...more
});
const guests = [person('Anna', 'Anna'), person('Ben', 'Anna'), person('Carl', 'Carl', { dietaryNotes: 'nuts' }), person('Dora', 'Dora', { status: 'maybe' })];
const table = (id: string, seats: number, x: number) => ({
	id, name: `Table ${id}`, shape: 'round', seats, x, y: 50, turned: false, front: false, accessible: false, children: false
});

interface Saved { plan: { places: Record<string, { table: string; fixed?: boolean }>; tables: { id: string; x: number }[]; rules: unknown[]; include: string[] }; version: number }

/** Opens the plan. The list that it returns gets each saved plan. */
async function openPlan(page: Page, over: { tables?: unknown[]; places?: object; put?: () => { status: number } | undefined; suggestion?: object; issues?: unknown[]; guests?: unknown[]; questions?: unknown[]; path?: string } = {}) {
	const saved: Saved[] = [];
	const plan = { tables: over.tables ?? [table('1', 2, 30), table('2', 4, 70)], places: over.places ?? {}, rules: [], needs: {}, include: [] };
	await setTheme(page, 'light');
	await page.route('**/api/v1/**', (route) => {
		const request = route.request();
		const path = new URL(request.url()).pathname;
		if (path.endsWith('/auth/me')) return route.fulfill({ json: { data: { id: 'o', email: 'host@example.com', name: '', timezone: 'UTC' } } });
		if (path.endsWith('/suggest')) return route.fulfill({ json: { data: over.suggestion ?? { places: {}, moves: [], issues: [] } } });
		if (path.includes('/seating/event/') && request.method() === 'PUT') {
			const refused = over.put?.();
			if (refused) return route.fulfill({ status: refused.status, json: { error: 'x', message: 'x' } });
			saved.push(request.postDataJSON());
			return route.fulfill({ json: { data: { version: saved.length, issues: [] } } });
		}
		if (path.includes('/seating/event/')) return route.fulfill({ json: { data: { plan, version: 0, guests: over.guests ?? guests, questions: over.questions ?? [], issues: over.issues ?? [] } } });
		return route.fulfill({ json: { data: {} } });
	});
	await page.goto(over.path ?? '/events/e1/seating');
	if (!over.path) await page.getByRole('heading', { name: 'Seating plan' }).waitFor();
	return saved;
}

const card = (page: Page, name: string) => page.getByRole('listitem').filter({ has: page.getByRole('heading', { name }) });

test('a party sits down with the keyboard alone, and undo takes it back', async ({ page }) => {
	const saved = await openPlan(page);
	await page.getByRole('button', { name: /^People/ }).click();
	await page.locator('#no-place').getByRole('button', { name: 'Anna' }).press('Enter');
	await expect(page.getByRole('region', { name: 'Anna is selected' })).toContainText('Anna and Ben');
	await page.getByRole('button', { name: 'Tables', exact: true }).press('Enter');
	await page.getByRole('button', { name: 'Seat here, at Table 2' }).press('Enter');
	await expect(card(page, 'Table 2')).toContainText('2 of 4');
	await expect.poll(() => saved.at(-1)?.plan.places).toEqual({ Anna: { table: '2', fixed: true }, Ben: { table: '2', fixed: true } });

	await page.keyboard.press('Control+z');
	await expect(card(page, 'Table 2')).toContainText('0 of 4');
	await expect.poll(() => saved.at(-1)?.plan.places).toEqual({});
	expect(saved.map((s) => s.version)).toEqual([0, 1]);
	await page.getByRole('button', { name: 'Redo' }).click();
	await expect(card(page, 'Table 2')).toContainText('2 of 4');
});

test('one of a party can sit elsewhere, also where no place is free', async ({ page }) => {
	await openPlan(page, { places: { Anna: { table: '1' }, Ben: { table: '1' }, Carl: { table: '2' } } });
	await card(page, 'Table 2').getByRole('button', { name: /^Carl/ }).click();
	await page.getByLabel('Move to a table').selectOption('1');
	await expect(card(page, 'Table 1')).toContainText('3 of 2, 1 too many');
	await card(page, 'Table 1').getByRole('button', { name: 'Ben' }).click();
	await page.getByText('Only Ben').click();
	await page.getByRole('button', { name: 'Seat here, at Table 2' }).click();
	await expect(card(page, 'Table 1')).toContainText('2 of 2');
	await expect(card(page, 'Table 2').getByRole('button', { name: /^Ben/ })).toBeVisible();
});

test('the mouse drags a party to a table', async ({ page }) => {
	await page.setViewportSize({ width: 1280, height: 900 });
	const saved = await openPlan(page);
	const from = (await page.locator('#no-place').getByRole('button', { name: 'Ben' }).boundingBox())!;
	const to = (await card(page, 'Table 1').boundingBox())!;
	await page.mouse.move(from.x + 10, from.y + 10);
	await page.mouse.down();
	await page.mouse.move(from.x + 40, from.y + 20, { steps: 3 });
	await page.mouse.move(to.x + 50, to.y + 50, { steps: 5 });
	await page.mouse.up();
	await expect(card(page, 'Table 1')).toContainText('2 of 2');
	await expect.poll(() => Object.keys(saved.at(-1)?.plan.places ?? {}).sort()).toEqual(['Anna', 'Ben']);
	await expect(page.getByRole('region', { name: 'is selected' })).toHaveCount(0);
});

test('tables move with the arrow keys', async ({ page }) => {
	const saved = await openPlan(page);
	await page.getByRole('button', { name: 'Room' }).click();
	const spot = page.getByRole('button', { name: 'Table 1, 0 of 2 places taken' });
	await spot.press('ArrowRight');
	await spot.press('ArrowRight');
	await expect.poll(() => saved.at(-1)?.plan.tables[0].x).toBe(34);
});

test('a suggestion changes nothing until it is taken', async ({ page }) => {
	const saved = await openPlan(page, {
		places: { Anna: { table: '1' } },
		issues: [{ kind: 'unseated', text: 'Ben and Carl have no place yet.', people: ['Ben', 'Carl'] }],
		suggestion: { places: { Anna: { table: '2' }, Ben: { table: '2' }, Carl: { table: '1' } }, moves: [{ person: 'Anna', from: '1', to: '2' }, { person: 'Ben', to: '2' }, { person: 'Carl', to: '1' }], issues: [] }
	});
	await page.getByRole('button', { name: 'Suggest changes' }).click();
	const suggestion = page.getByRole('region', { name: 'Suggestion' });
	await expect(suggestion.getByRole('listitem')).toHaveText(['Ben to Table 2', 'Carl to Table 1', 'Anna: from Table 1 to Table 2']);
	await suggestion.getByRole('button', { name: 'No, thanks' }).click();
	await expect(card(page, 'Table 1')).toContainText('1 of 2');
	expect(saved).toHaveLength(0);

	await page.getByRole('button', { name: 'Suggest changes' }).click();
	await suggestion.getByRole('button', { name: 'Do it' }).click();
	await expect(card(page, 'Table 2')).toContainText('2 of 4');
	await expect.poll(() => saved.length).toBe(1);
	await page.getByRole('button', { name: 'Undo', exact: true }).first().click();
	await expect(card(page, 'Table 1')).toContainText('1 of 2');
});

test('what could not be saved is said and saved later', async ({ page }) => {
	let down = true;
	const saved = await openPlan(page, { put: () => (down ? { status: 500 } : undefined) });
	await page.getByRole('button', { name: 'Add a table' }).click();
	await page.getByRole('dialog').getByLabel('Name').fill('Top table');
	await page.getByRole('dialog').getByRole('button', { name: 'Add', exact: true }).click();
	await expect(page.getByRole('alert')).toContainText('only on this device');
	down = false;
	await page.getByRole('button', { name: 'Save again' }).click();
	await expect(page.getByRole('alert')).toHaveCount(0);
	expect(saved).toHaveLength(1);
	expect(saved[0].plan.tables).toHaveLength(3);
});

test('a change by a co-host is not overwritten', async ({ page }) => {
	const saved = await openPlan(page, { put: () => ({ status: 409 }) });
	await page.getByRole('button', { name: 'Add a table' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Add', exact: true }).click();
	await expect(page.getByText('Somebody else changed the seating plan at the same time.')).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Table 3' })).toHaveCount(0);
	expect(saved).toHaveLength(0);
	await expect(page.getByRole('button', { name: 'Undo', exact: true })).toBeDisabled();
});

test('the first visit asks for the tables', async ({ page }) => {
	const saved = await openPlan(page, { tables: [], suggestion: { places: { Anna: { table: 'x' } }, moves: [], issues: [] } });
	await page.getByLabel('who said maybe (1)').check();
	await page.getByRole('button', { name: 'Fewer places' }).click();
	await expect(page.getByText('7 places for 4 people.')).toBeVisible();
	await page.getByRole('button', { name: 'Only set up the tables' }).click();
	await expect(card(page, 'Table 1')).toContainText('0 of 7');
	await expect.poll(() => saved.at(-1)?.plan.include).toEqual(['maybe']);
});

test('undo cannot bring back what a co-host changed meanwhile', async ({ page }) => {
	// The answer takes a while, and the host goes on in that time.
	let refuse = () => {};
	const held = new Promise<void>((resolve) => (refuse = resolve));
	const saved = await openPlan(page, { put: () => ({ status: 409 }) });
	let loads = 0;
	await page.route('**/api/v1/seating/event/e1', async (route) => {
		if (route.request().method() === 'GET') {
			loads++;
			await held;
		}
		return route.fallback();
	});
	await page.getByRole('button', { name: 'Room' }).click();
	const spot = page.getByRole('button', { name: 'Table 1, 0 of 2 places taken' });
	await spot.press('ArrowRight');
	await expect.poll(() => loads).toBe(1);
	await spot.press('ArrowRight');
	refuse();
	await expect(page.getByText('Somebody else changed the seating plan at the same time.')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Undo', exact: true }).first()).toBeDisabled();
	await page.waitForTimeout(700); // The first change after 400 ms would be saved now.
	expect(saved).toHaveLength(0);
	await expect(page.getByText('Somebody else changed')).toBeVisible();
});

test('a suggestion is for the plan it was made for', async ({ page }) => {
	const saved = await openPlan(page, {
		places: { Anna: { table: '1' } },
		issues: [{ kind: 'unseated', text: 'Ben and Carl have no place yet.', people: ['Ben', 'Carl'] }],
		suggestion: { places: { Anna: { table: '1' }, Ben: { table: '1' }, Carl: { table: '2' } }, moves: [{ person: 'Ben', to: '1' }, { person: 'Carl', to: '2' }], issues: [] }
	});
	await page.getByRole('button', { name: 'Suggest changes' }).click();
	await expect(page.getByRole('region', { name: 'Suggestion' })).toBeVisible();
	await page.getByRole('button', { name: 'Change Table 2' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click();
	await expect(page.getByRole('heading', { name: 'Table 2' })).toHaveCount(0);
	await expect(page.getByRole('region', { name: 'Suggestion' })).toHaveCount(0);
	await expect.poll(() => saved.at(-1)?.plan.places).toEqual({ Anna: { table: '1' } });
});

test('what the server refuses is said, and not sent again and again', async ({ page }) => {
	let sent = 0;
	await openPlan(page, { put: () => (sent++, { status: 400 }) });
	await page.getByRole('button', { name: 'Add a table' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Add', exact: true }).click();
	await expect(page.getByRole('alert')).toContainText('The server does not accept this plan');
	await page.getByRole('button', { name: 'Undo', exact: true }).first().click();
	await expect(page.getByRole('alert')).toHaveCount(0);
	expect(sent).toBe(1);
});

test('the caterer sheet has the answers for a whole party', async ({ page }) => {
	await openPlan(page, {
		path: '/events/e1/seating/print',
		places: { Anna: { table: '1' }, Ben: { table: '2' }, Carl: { table: '2' } },
		guests: [
			person('Anna', 'Anna', { replied: true, answers: { all: 'nuts', meal: 'Fish' } }),
			person('Ben', 'Anna', { answers: { meal: 'Pasta' } }),
			person('Carl', 'Carl', { replied: true, dietaryNotes: 'vegan' })
		],
		questions: [{ id: 'meal', label: 'Meal', perPerson: true }, { id: 'all', label: 'Any allergies?', perPerson: false }]
	});
	await page.getByRole('button', { name: 'Caterer sheet' }).click();
	const sheet = page.locator('main');
	await expect(sheet).toContainText('Any allergies? (for the party): 1 nuts, 1 no answer');
	await expect(sheet).toContainText('Meal: 1 Fish, 1 Pasta, 1 no answer');
	await expect(sheet).toContainText('1 person has a diet note. Notes and answers can also be about others in the party.');
	await expect(sheet.getByRole('row', { name: /^Anna/ })).toContainText('Any allergies? (for the party): nuts');
	// Ben sits at another table than Anna, who answered for him too.
	await expect(sheet.getByRole('row', { name: /^Ben/ })).toContainText('Anna answered for the party: Any allergies? nuts');
	await expect(sheet.getByRole('row', { name: /^Carl/ })).not.toContainText('allergies');
});
