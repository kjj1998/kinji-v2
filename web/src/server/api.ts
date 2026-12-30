// The JSON API for the iPhone app: the review inbox. It reads only the Authorization header, never
// the cookie, so another website can't make a browser send a request that counts.
//
// Installed apps can be older than the server: within v1, only add fields.

import type postgres from "postgres";
import { canRemember } from "../lib/merchant";
import { getAuth } from "./auth";
import { sql } from "./db/client";
import type { Direction } from "./db/enums";
import { approveTransaction, type ReviewRow } from "./db/review";
import type { CategoryRow } from "./db/transactions";
import { describeError } from "./describe-error";
import { loadReview, parseRecategorize, recategorize } from "./review-logic";
import { fields, parseKey } from "./transactions-logic";

export interface ApiPayment {
	id: string;
	version: string;
	occurredAt: string;
	merchant: string | null;
	merchantRaw: string | null;
	amountCents: number;
	currency: string;
	direction: Direction;
	category: string | null;
	card: string | null;
	notes: string | null;
	confidence: number | null;
	// Whether "use this for future payments" can be offered.
	canRemember: boolean;
}

export interface ApiReview {
	payments: ApiPayment[];
	categories: CategoryRow[];
}

export interface ApiDeps {
	getSession: (headers: Headers) => Promise<{ user: { id: string } } | null>;
	sql: () => postgres.Sql;
}

const live: ApiDeps = {
	getSession: (headers) => getAuth().api.getSession({ headers }),
	sql,
};

function json(status: number, body: unknown): Response {
	return Response.json(body, {
		status,
		headers: { "cache-control": "no-store" },
	});
}

async function userIdOf(
	request: Request,
	getSession: ApiDeps["getSession"],
): Promise<string | null> {
	const authorization = request.headers.get("authorization") ?? "";
	if (!/^Bearer \S+$/i.test(authorization)) return null;
	const session = await getSession(new Headers({ authorization }));
	return session?.user.id ?? null;
}

// parse: throws on bad input, before anything touches the database.
async function answer<T>(
	request: Request,
	deps: ApiDeps,
	parse: () => Promise<T> | T,
	work: (userId: string, input: T) => Promise<unknown>,
): Promise<Response> {
	try {
		const userId = await userIdOf(request, deps.getSession);
		if (!userId) return json(401, { error: "signed_out" });
		let input: T;
		try {
			input = await parse();
		} catch {
			return json(400, { error: "bad_request" });
		}
		return json(200, await work(userId, input));
	} catch (e) {
		console.error(`api: request failed (${describeError(e)})`);
		return json(503, { error: "unavailable" });
	}
}

const toPayment = (row: ReviewRow): ApiPayment => ({
	id: row.id,
	version: row.version,
	occurredAt: row.occurredAt,
	merchant: row.merchant,
	merchantRaw: row.merchantRaw,
	amountCents: row.amountCents,
	currency: row.currency,
	direction: row.direction,
	category: row.category,
	card: row.card,
	notes: row.notes,
	confidence: row.confidence,
	canRemember: canRemember(row.merchantRaw),
});

export function apiReview(request: Request, deps = live): Promise<Response> {
	return answer(
		request,
		deps,
		() => null,
		async (userId): Promise<ApiReview> => {
			const { rows, categories } = await loadReview(deps.sql(), userId);
			return { payments: rows.map(toPayment), categories };
		},
	);
}

export function apiApprove(
	request: Request,
	id: string,
	deps = live,
): Promise<Response> {
	return answer(
		request,
		deps,
		async () => parseKey({ ...fields(await request.json()), id }),
		async (userId, { id, version }) => ({
			result: await approveTransaction(deps.sql(), userId, id, version),
		}),
	);
}

export function apiSave(
	request: Request,
	id: string,
	deps = live,
): Promise<Response> {
	return answer(
		request,
		deps,
		async () => parseRecategorize({ ...fields(await request.json()), id }),
		(userId, input) => recategorize(deps.sql(), userId, input),
	);
}
