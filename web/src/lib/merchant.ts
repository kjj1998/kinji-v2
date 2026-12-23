// The merchant_aliases key and the remember rule. Enrich looks aliases up by the key Go builds, so
// these must give the same answers as lambdas/internal/merchant/normalize.go and
// CanRememberMerchant in lambdas/internal/review/review.go.

// Go's unicode.IsSpace. JS's \s differs: it adds U+FEFF and leaves out U+0085.
const GO_SPACES =
	/[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+/u;

// Go uppercases one character to one character; JS turns "ß" into "SS".
function upper(char: string): string {
	const up = char.toUpperCase();
	return [...up].length === 1 ? up : char;
}

export function normalizeRawName(raw: string): string {
	const words = raw.split(GO_SPACES).filter((word) => word !== "");
	return [...words.join(" ")].map(upper).join("");
}

// Grab puts a different code after "GRAB*" every time and covers rides and food, so one alias
// would be wrong for the next charge.
export function canRemember(merchantRaw: string | null): boolean {
	if (merchantRaw === null) return false;
	const name = normalizeRawName(merchantRaw);
	return name !== "" && !name.startsWith("GRAB*");
}
