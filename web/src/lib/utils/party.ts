import type { Attendee, EventQuestion, Person } from '#lib/types/index.js';

/** A person in a form. The key stays while the list around the person changes. */
export interface PartyMember extends Person {
	key: number;
	answers: Record<string, string>;
}

/** The server takes no more people in one party than the guest and 20 others. */
export const maxPartySize = 21;

let nextKey = 0;

export function newMember(person: Partial<Person> = {}): PartyMember {
	return { name: '', child: false, dietaryNotes: '', ...person, answers: { ...person.answers }, key: nextKey++ };
}

/**
 * Returns the people of a party for a form. When only the number is known, they
 * have no name, and the last ones are the children, as in the server's lists.
 */
export function partyMembers(party: Pick<Attendee, 'plusOnes' | 'children' | 'people'>): PartyMember[] {
	if (party.people?.length) return party.people.map(newMember);
	const size = 1 + party.plusOnes;
	return Array.from({ length: size }, (_, i) => newMember({ child: i >= size - party.children }));
}

/**
 * Returns the party as the server wants it. The numbers are for an event that
 * stopped asking for names since the page was loaded. Without withAnswers, the
 * server keeps the answers it has.
 */
export function partyPayload(members: PartyMember[], withAnswers: boolean) {
	return {
		plusOnes: members.length - 1,
		children: members.filter((m) => m.child).length,
		// The diet note and the answers of the first person belong to the RSVP.
		people: members.map(({ id, name, child, dietaryNotes, answers }, i) => ({
			id,
			name: name.trim(),
			child,
			dietaryNotes: i === 0 ? '' : dietaryNotes.trim(),
			answers: withAnswers && i > 0 ? answers : undefined
		}))
	};
}

/** Describes a party as text, for example "2 adults, 1 child". */
export function partyLabel(adults: number, children: number): string {
	return `${adults} ${adults === 1 ? 'adult' : 'adults'}, ${children} ${children === 1 ? 'child' : 'children'}`;
}

/** The answers of one person as text, for example "Meal: Fish · Song: Waterloo". */
export function answersText(questions: EventQuestion[], answers: Record<string, string> = {}): string {
	return questions
		.map((q) => {
			let answer = answers[q.id] ?? '';
			if (q.type === 'checkbox' && answer) {
				try {
					answer = (JSON.parse(answer) as string[]).join(', ');
				} catch {
					// An answer from before the question had options.
				}
			}
			return answer && `${q.label}: ${answer}`;
		})
		.filter(Boolean)
		.join(' · ');
}

/** Everybody in a party with the name to show, for lists. */
export function partyNames(attendee: Attendee): PartyMember[] {
	return partyMembers(attendee).map((m, i) => ({
		...m,
		answers: i === 0 ? { ...attendee.answers } : m.answers,
		name: m.name || (i === 0 ? attendee.name : `Guest of ${attendee.name}`),
		dietaryNotes: i === 0 ? attendee.dietaryNotes : m.dietaryNotes
	}));
}
