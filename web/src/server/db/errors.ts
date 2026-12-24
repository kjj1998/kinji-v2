// Reading what Postgres refused.

// A category can be deleted or renamed after the page listed it. It is the only foreign key that
// user input reaches.
export function isMissingCategory(e: unknown): boolean {
	return e instanceof Error && "code" in e && e.code === "23503";
}
