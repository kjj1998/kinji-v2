// What every data server function runs through: the session's user id, a trip to login when there
// isn't one, and errors that are safe to show. TanStack Start sends a thrown error's message to
// the browser, and database errors can hold hostnames or the row's values.

import { isRedirect, redirect } from "@tanstack/react-router";
import { describeError } from "./describe-error";
import { UnauthorizedError } from "./session";

export const DATABASE_ERROR =
	"Couldn't reach the database. Try again in a minute.";

// returnTo: where login should lead back to. Only called when signed out.
export async function runAsUser<T>(
	getUserId: () => Promise<string>,
	work: (userId: string) => Promise<T>,
	returnTo: () => string = () => "/",
): Promise<T> {
	try {
		return await work(await getUserId());
	} catch (e) {
		if (isRedirect(e)) throw e;
		if (e instanceof UnauthorizedError) {
			throw redirect({
				to: "/login",
				search: { redirect: returnTo() },
			});
		}
		console.error(`data: request failed (${describeError(e)})`);
		throw new Error(DATABASE_ERROR);
	}
}
