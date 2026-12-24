// An error as it may appear in the log: its SQLSTATE or network code, or for anything else its type
// and where it was thrown. Never its message, which can hold hostnames or a row's values.
export function describeError(e: unknown): string {
	if (!(e instanceof Error)) return "unknown";
	if ("code" in e && typeof e.code === "string") return e.code;
	const frame = e.stack?.split("\n").find((line) => /^\s+at /.test(line));
	return `${e.name}${frame ? ` ${frame.trim()}` : ""}`;
}
