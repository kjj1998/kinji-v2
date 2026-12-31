// The JSON API for the iPhone app: the dashboard, the review inbox, transactions and chat. It reads only the
// Authorization header, never the cookie, so another website can't make a browser send a request
// that counts.
//
// Installed apps can be older than the server: within v1, only add fields.

import type postgres from "postgres";
import { canRemember } from "../lib/merchant";
import { toApiDashboard } from "./api-dashboard";
import { getAuth } from "./auth";
import { askChat, parseChat } from "./chat";
import { loadDashboard, parseDashboardSearch } from "./dashboard-logic";
import { sql } from "./db/client";
import type { Direction, TransactionStatus } from "./db/enums";
import { approveTransaction, type ReviewRow } from "./db/review";
import {
	type CategoryRow,
	deleteTransaction,
	getTransaction,
	listCategories,
	searchTransactions,
	type TransactionRow,
} from "./db/transactions";
import { describeError } from "./describe-error";
import { loadReview, parseRecategorize, recategorize } from "./review-logic";
import {
	createFromForm,
	fields,
	loadPage,
	parseCreate,
	parseId,
	parseKey,
	parsePageSearch,
	parseSave,
	parseSearchText,
	saveFromForm,
} from "./transactions-logic";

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

export type ApiTransaction = Omit<ApiPayment, "confidence"> & {
	status: TransactionStatus;
};

const SEARCH_LIMIT = 100;

// Five turns with long payments in them fit well within this.
const MAX_CHAT_LENGTH = 256 * 1024;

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

const common = (row: TransactionRow) => ({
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
	canRemember: canRemember(row.merchantRaw),
});

const toPayment = (row: ReviewRow): ApiPayment => ({
	...common(row),
	confidence: row.confidence,
});

const toTransaction = (row: TransactionRow): ApiTransaction => ({
	...common(row),
	status: row.status,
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

// One month, the current one by default.
export function apiDashboard(request: Request, deps = live): Promise<Response> {
	return answer(
		request,
		deps,
		() =>
			parseDashboardSearch({
				month: new URL(request.url).searchParams.get("month"),
			}),
		async (userId, { month }) =>
			toApiDashboard(
				await loadDashboard(deps.sql(), userId, month ?? null, new Date()),
			),
	);
}

// One month, the current one by default.
export function apiTransactions(
	request: Request,
	deps = live,
): Promise<Response> {
	return answer(
		request,
		deps,
		() => {
			const query = new URL(request.url).searchParams;
			return parsePageSearch({
				month: query.get("month"),
				category: query.get("category"),
			});
		},
		async (userId, search) => {
			const { rows, ...page } = await loadPage(
				deps.sql(),
				userId,
				search,
				new Date(),
			);
			return { ...page, payments: rows.map(toTransaction) };
		},
	);
}

// Every month. A POST, so the merchant isn't in the URL, where a log could keep it.
export function apiSearch(request: Request, deps = live): Promise<Response> {
	return answer(
		request,
		deps,
		async () => parseSearchText(await request.json()),
		async (userId, text) => {
			const { rows, more } = await searchTransactions(
				deps.sql(),
				userId,
				text,
				SEARCH_LIMIT,
			);
			return { payments: rows.map(toTransaction), more };
		},
	);
}

export function apiTransaction(
	request: Request,
	id: string,
	deps = live,
): Promise<Response> {
	return answer(
		request,
		deps,
		() => parseId(id),
		async (userId, key) => {
			const row = await getTransaction(deps.sql(), userId, key);
			return { payment: row && toTransaction(row) };
		},
	);
}

export function apiAdd(request: Request, deps = live): Promise<Response> {
	return answer(
		request,
		deps,
		async () => parseCreate(await request.json()),
		(userId, input) => createFromForm(deps.sql(), userId, input),
	);
}

// For the category picker on a payment typed in the chat.
export function apiCategories(
	request: Request,
	deps = live,
): Promise<Response> {
	return answer(
		request,
		deps,
		() => null,
		async () => ({ categories: await listCategories(deps.sql()) }),
	);
}

export function apiChat(
	request: Request,
	deps = live,
	ask: (...args: Parameters<typeof askChat>) => Promise<unknown> = askChat,
): Promise<Response> {
	return answer(
		request,
		deps,
		async () => {
			const body = await request.text();
			if (body.length > MAX_CHAT_LENGTH) throw new Error("Invalid request");
			return parseChat(JSON.parse(body));
		},
		(userId, input) => ask(userId, input),
	);
}

export function apiSaveTransaction(
	request: Request,
	id: string,
	deps = live,
): Promise<Response> {
	return answer(
		request,
		deps,
		async () => parseSave({ ...fields(await request.json()), id }),
		(userId, input) => saveFromForm(deps.sql(), userId, input),
	);
}

export function apiDelete(
	request: Request,
	id: string,
	deps = live,
): Promise<Response> {
	return answer(
		request,
		deps,
		async () => parseKey({ ...fields(await request.json()), id }),
		async (userId, { id, version }) => ({
			result: await deleteTransaction(deps.sql(), userId, id, version),
		}),
	);
}
