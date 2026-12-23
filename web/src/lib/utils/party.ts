/** Describes a party as text, for example "2 adults, 1 child". */
export function partyLabel(adults: number, children: number): string {
	return `${adults} ${adults === 1 ? 'adult' : 'adults'}, ${children} ${children === 1 ? 'child' : 'children'}`;
}
