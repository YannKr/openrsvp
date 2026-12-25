import type { Design } from './index.js';

// All descriptions in one piece, for the host's designer. As text, because the
// same files as modules would end up in a hundred small downloads.
const files = import.meta.glob<string>('./*.json', { query: '?raw', import: 'default', eager: true });

export const catalog: Design[] = Object.values(files).map((text) => JSON.parse(text));
