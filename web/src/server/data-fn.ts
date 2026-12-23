// What every data server function runs through: the session's user id, a trip to login when there
// isn't one, and errors that are safe to show. TanStack Start sends a thrown error's message to
// the browser, and database errors can hold hostnames or the row's values.

import { isRedirect, redirect } from "@tanstack/react-router";
import { UnauthorizedError } from "./session";

export const DATABASE_ERROR =
	"Couldn't reach the database. Try again in a minute.";

export async function runAsUser<T>(
	getUserId: () => Promise<string>,
	work: (userId: string) => Promise<T>,
): Promise<T> {
	try {
		return await work(await getUserId());
	} catch (e) {
		if (isRedirect(e)) throw e;
		if (e instanceof UnauthorizedError) {
			throw redirect({
				to: "/login",
				search: { redirect: "/transactions" },
			});
		}
		console.error(`data: request failed (${describe(e)})`);
		throw new Error(DATABASE_ERROR);
	}
}

// The SQLSTATE or network code; for anything else the error's type and where it was thrown. Never
// its message.
function describe(e: unknown): string {
	if (!(e instanceof Error)) return "unknown";
	if ("code" in e && typeof e.code === "string") return e.code;
	const frame = e.stack?.split("\n").find((line) => /^\s+at /.test(line));
	return `${e.name}${frame ? ` ${frame.trim()}` : ""}`;
}
