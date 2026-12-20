import { createServerFn } from "@tanstack/react-start";
import { getRequest } from "@tanstack/react-start/server";
import { getAuth } from "./auth";

export class UnauthorizedError extends Error {
	constructor() {
		super("Not signed in");
		this.name = "UnauthorizedError";
	}
}

// The tested core: no session, no user id. App code calls requireSessionUserId below, which passes
// the real lookup, so user_id always comes from the session, never the request body or URL.
export async function requireUserId(
	getSession: () => Promise<{ user: { id: string } } | null>,
): Promise<string> {
	const session = await getSession();
	if (!session) throw new UnauthorizedError();
	return session.user.id;
}

// The session of whoever sent the current request, from its cookie. Server-only.
function currentSession() {
	return getAuth().api.getSession({ headers: getRequest().headers });
}

// What data-touching server functions call: the signed-in user's id, or UnauthorizedError.
// Takes no arguments, so the id can't be supplied by the caller.
export function requireSessionUserId(): Promise<string> {
	return requireUserId(currentSession);
}

// For route guards and the login page: who is signed in, or null.
export const getSessionUserId = createServerFn({ method: "GET" }).handler(
	async (): Promise<string | null> => {
		const session = await currentSession();
		return session?.user.id ?? null;
	},
);
