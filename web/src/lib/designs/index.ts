import { version } from '$app/env';
import { declareFont, type FontKey } from './fonts.js';

// An illustrated invitation is three files with the design's id for a name:
// the drawing (static/designs/{id}.svg), the picture for link previews
// (static/designs/{id}.wide.svg) and its description, next to this file.

export interface TextStyle {
	font: FontKey;
	weight: number;
	case: 'none' | 'upper';
	/** The largest size, on a card 500 units wide. */
	max: number;
}

export interface Colorway {
	name: string;
	d: string[];
	ink: string;
	accent: string;
	paper: string;
}

export interface Design {
	id: string;
	name: string;
	occasions: string[];
	words: string[];
	look: string;
	/** The colourway for a memorial, on designs that suit one. */
	quiet?: string;
	/** Festive for any holiday: it shows none in particular. */
	neutral?: boolean;
	colorways: Colorway[];
	text: {
		box: [x: number, y: number, width: number, height: number];
		align: 'center' | 'left';
		paper: boolean;
		heading: TextStyle;
		title: TextStyle;
		details: TextStyle;
	};
	wide: { box: [number, number, number, number]; align: 'center' | 'left' };
}

// One small file for each design, so that a guest downloads only one.
const descriptions = import.meta.glob<Design>('./*.json', { import: 'default' });

/** Reports whether there is an illustrated design with this id. */
export const isDesign = (id: string) => Object.hasOwn(descriptions, `./${id}.json`);

/** The address of a design's drawing. It changes with every release. */
export const drawingURL = (id: string) => `/designs/${id}.svg?v=${version}`;

const drawings = new Map<string, Promise<string>>();

/** Loads a design's drawing as SVG text. */
export function loadDrawing(id: string): Promise<string> {
	let drawing = drawings.get(id);
	if (!drawing) {
		drawing = fetch(drawingURL(id)).then(async (answer) => {
			const text = await answer.text();
			// The server answers an unknown address with the app's own page.
			if (!answer.ok || !text.startsWith('<svg')) throw new Error(`No drawing for ${id}`);
			return text;
		});
		drawings.set(id, drawing);
		drawing.catch(() => drawings.delete(id));
	}
	return drawing;
}

/** Loads a design's description: enough for the text and the colour of the paper. */
export const loadDescription = (id: string): Promise<Design> => descriptions[`./${id}.json`]();

export function declareFonts({ text }: Design) {
	for (const style of [text.heading, text.title, text.details]) declareFont(style.font);
}

/** The colours a host chose, or the design's own. */
export function colorway(design: Design, name: unknown): Colorway {
	return design.colorways.find((c) => c.name === name) ?? design.colorways[0];
}

/** The CSS variables that colour a drawing. */
export const paint = (colors: Colorway) => colors.d.map((c, i) => `--d${i + 1}: ${c}`).join('; ');
