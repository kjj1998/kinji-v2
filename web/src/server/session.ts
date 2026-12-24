import { createServerFn, createServerOnlyFn } from "@tanstack/react-start";
import { getRequest } from "@tanstack/react-start/server";
import { returnPath } from "../lib/redirect";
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

// The session of whoever sent the current request, from its cookie. createServerOnlyFn strips the
// body from the client bundle (and throws if called there), since route files import this module.
const currentSession = createServerOnlyFn(() =>
	getAuth().api.getSession({ headers: getRequest().headers }),
);

// What data-touching server functions call: the signed-in user's id, or UnauthorizedError.
// Takes no arguments, so the id can't be supplied by the caller.
export const requireSessionUserId = createServerOnlyFn(
	(): Promise<string> => requireUserId(currentSession),
);

// Where login should lead back to when a server function finds the session gone.
export const currentPage = createServerOnlyFn((): string => {
	const { headers } = getRequest();
	return returnPath(headers.get("referer"), headers.get("host"));
});

// For route guards and the login page: who is signed in, or null.
export const getSessionUserId = createServerFn({ method: "GET" }).handler(
	async (): Promise<string | null> => {
		const session = await currentSession();
		return session?.user.id ?? null;
	},
);

export interface SessionUser {
	id: string;
	displayName: string;
}

// For the authenticated layout: the guard and the navbar's name, in one lookup.
export const getSessionUser = createServerFn({ method: "GET" }).handler(
	async (): Promise<SessionUser | null> => {
		const session = await currentSession();
		if (!session) return null;
		const { user } = session;
		return {
			id: user.id,
			displayName: user.displayUsername ?? user.username ?? user.name,
		};
	},
);
