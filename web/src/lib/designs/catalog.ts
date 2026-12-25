import type { Design } from './index.js';

// All descriptions in one piece, for the host's designer. As text, because the
// same files as modules would end up in a hundred small downloads.
const files = import.meta.glob<string>('./*.json', { query: '?raw', import: 'default', eager: true });

const all: Design[] = Object.values(files).map((text) => JSON.parse(text));

/** Every design. They take turns by occasion, so that the first ones show a bit of everything. */
export const catalog = mixed(all);

function mixed(designs: Design[]): Design[] {
	const seen = new Map<string, number>();
	const turn = new Map(
		designs.map((design) => {
			const [occasion] = design.occasions;
			seen.set(occasion, (seen.get(occasion) ?? 0) + 1);
			return [design, seen.get(occasion)!];
		})
	);
	return [...designs].sort((a, b) => turn.get(a)! - turn.get(b)!);
}
