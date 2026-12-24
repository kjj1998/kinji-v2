// Reading what Postgres refused.

const hasCode = (e: unknown, code: string) =>
	e instanceof Error && "code" in e && e.code === code;

// A category can be deleted or renamed after the page listed it. It is the only foreign key that
// user input reaches.
export function isMissingCategory(e: unknown): boolean {
	return hasCode(e, "23503");
}

// The same refusal, seen from the category: deleting one that rows still point to.
export const isCategoryInUse = isMissingCategory;

export function isDuplicate(e: unknown): boolean {
	return hasCode(e, "23505");
}
