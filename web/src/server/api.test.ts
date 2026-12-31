import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
	type ApiDeps,
	apiAdd,
	apiApprove,
	apiCategories,
	apiChat,
	apiDashboard,
	apiDelete,
	apiReview,
	apiSave,
	apiSaveTransaction,
	apiSearch,
	apiTransaction,
	apiTransactions,
} from "./api";
import type { askChat } from "./chat";

const ID = "0190a000-0000-7000-8000-000000000001";
const VERSION = "2026-12-23 10:00:00.123456+00";

const log = vi.spyOn(console, "error");
beforeEach(() => {
	log.mockImplementation(() => {});
});
afterEach(() => {
	log.mockReset();
});

const getSession = vi.fn<ApiDeps["getSession"]>();
const sql = vi.fn<ApiDeps["sql"]>();
const deps = { getSession, sql };
const ask = vi.fn<typeof askChat>();
beforeEach(() => {
	getSession.mockReset().mockResolvedValue({ user: { id: "u1" } });
	sql.mockReset();
	ask.mockReset();
});

function request(headers: Record<string, string>, body?: string): Request {
	return new Request("https://example.test/api/v1/review", {
		method: body === undefined ? "GET" : "POST",
		headers,
		body,
	});
}
const bearer = { authorization: "Bearer abc.def" };

async function expectError(response: Response, status: number, error: string) {
	expect(response.status).toBe(status);
	expect(await response.json()).toEqual({ error });
	expect(response.headers.get("cache-control")).toBe("no-store");
	expect(response.headers.get("content-type")).toContain("application/json");
}

const calls: [string, (r: Request) => Promise<Response>][] = [
	["review", (r) => apiReview(r, deps)],
	["approve", (r) => apiApprove(r, ID, deps)],
	["save", (r) => apiSave(r, ID, deps)],
	["transactions", (r) => apiTransactions(r, deps)],
	["dashboard", (r) => apiDashboard(r, deps)],
	["search", (r) => apiSearch(r, deps)],
	["transaction", (r) => apiTransaction(r, ID, deps)],
	["add", (r) => apiAdd(r, deps)],
	["save transaction", (r) => apiSaveTransaction(r, ID, deps)],
	["delete", (r) => apiDelete(r, ID, deps)],
	["categories", (r) => apiCategories(r, deps)],
	["chat", (r) => apiChat(r, deps, ask)],
];

test.each(calls)("%s: only a bearer token counts", async (_name, call) => {
	for (const headers of [
		{},
		{ cookie: "better-auth.session_token=abc.def" },
		{ authorization: "Basic abc" },
		{ authorization: "Bearer " },
	] as Record<string, string>[])
		await expectError(await call(request(headers)), 401, "signed_out");
	expect(getSession).not.toHaveBeenCalled();
	expect(sql).not.toHaveBeenCalled();
});

test.each(calls)("%s: an unknown token", async (_name, call) => {
	getSession.mockResolvedValue(null);
	await expectError(await call(request(bearer)), 401, "signed_out");
	expect(sql).not.toHaveBeenCalled();
});

test("the session lookup never sees the cookie", async () => {
	await apiReview(request({ ...bearer, cookie: "a=b", "x-other": "1" }), deps);
	const [headers] = getSession.mock.calls[0] ?? [];
	expect([...(headers ?? [])]).toEqual([["authorization", "Bearer abc.def"]]);
});

test.each([
	["not JSON", ID, "{"],
	["not an object", ID, "[]"],
	["a bad version", ID, JSON.stringify({ version: "now", category: "Food" })],
	["a bad id", "1", JSON.stringify({ version: VERSION, category: "Food" })],
])("%s is a bad request", async (_name, id, body) => {
	const req = () => request(bearer, body);
	await expectError(await apiApprove(req(), id, deps), 400, "bad_request");
	await expectError(await apiSave(req(), id, deps), 400, "bad_request");
	await expectError(
		await apiSaveTransaction(req(), id, deps),
		400,
		"bad_request",
	);
	await expectError(await apiDelete(req(), id, deps), 400, "bad_request");
	expect(sql).not.toHaveBeenCalled();
});

test("save: needs a category", async () =>
	expectError(
		await apiSave(
			request(bearer, JSON.stringify({ version: VERSION })),
			ID,
			deps,
		),
		400,
		"bad_request",
	));

// The id in the path is the one that counts.
test("an id in the body is ignored", async () =>
	expectError(
		await apiApprove(
			request(bearer, JSON.stringify({ id: ID, version: VERSION })),
			"1",
			deps,
		),
		400,
		"bad_request",
	));

test("failures say nothing and log only the code", async () => {
	const failure = () =>
		Object.assign(new Error("connect ep-secret.neon.tech"), {
			code: "ECONNREFUSED",
		});
	getSession.mockRejectedValueOnce(failure());
	await expectError(await apiReview(request(bearer), deps), 503, "unavailable");
	sql.mockImplementation(() => {
		throw failure();
	});
	const body = JSON.stringify({ version: VERSION, category: "Food" });
	for (const response of [
		await apiReview(request(bearer), deps),
		await apiApprove(request(bearer, body), ID, deps),
		await apiSave(request(bearer, body), ID, deps),
	])
		await expectError(response, 503, "unavailable");
	expect(log.mock.calls).toEqual(
		Array(4).fill(["api: request failed (ECONNREFUSED)"]),
	);
});

test("transactions: bad ids", async () => {
	await expectError(
		await apiTransaction(request(bearer), "1", deps),
		400,
		"bad_request",
	);
	for (const body of ["{", "[]", JSON.stringify({ id: "1", form: {} })])
		await expectError(
			await apiAdd(request(bearer, body), deps),
			400,
			"bad_request",
		);
	expect(sql).not.toHaveBeenCalled();
});

test("transactions: an id in the body is ignored", async () => {
	const body = JSON.stringify({ id: ID, version: VERSION, form: {} });
	for (const action of [apiSaveTransaction, apiDelete])
		await expectError(
			await action(request(bearer, body), "1", deps),
			400,
			"bad_request",
		);
});

test.each([
	{},
	{ text: "" },
	{ text: " k " },
	{ text: "k\0" },
	{ text: 12 },
])("search needs two characters: %j", async (body) => {
	await expectError(
		await apiSearch(request(bearer, JSON.stringify(body)), deps),
		400,
		"bad_request",
	);
	expect(sql).not.toHaveBeenCalled();
});

const chat = (body: unknown) =>
	apiChat(request(bearer, JSON.stringify(body)), deps, ask);

test("chat: the user comes from the token", async () => {
	ask.mockResolvedValue({ text: "Hello." });
	const response = await chat({ text: " hi ", user_id: "u2", userId: "u2" });
	expect(await response.json()).toEqual({ text: "Hello." });
	expect(response.headers.get("cache-control")).toBe("no-store");
	expect(ask.mock.calls).toEqual([["u1", { text: "hi", history: [] }]]);
	expect(sql).not.toHaveBeenCalled();
});

test("chat: bad requests never reach the Lambda", async () => {
	for (const body of [{}, { text: "" }, { text: "hi", history: {} }])
		await expectError(await chat(body), 400, "bad_request");
	await expectError(
		await chat({ text: "hi", history: ["x".repeat(600_000)] }),
		400,
		"bad_request",
	);
	expect(ask).not.toHaveBeenCalled();
});

test("chat: a failure logs only its code", async () => {
	ask.mockRejectedValue(
		Object.assign(new Error("private words"), { code: "CHAT_503" }),
	);
	await expectError(await chat({ text: "hi" }), 503, "unavailable");
	expect(log.mock.calls).toEqual([["api: request failed (CHAT_503)"]]);
});

test.each([
	"",
	"sgd",
	"RINGGIT",
	12,
	null,
])("add: currency %j", async (currency) => {
	const body = JSON.stringify({ id: ID, form: {}, currency });
	await expectError(
		await apiAdd(request(bearer, body), deps),
		400,
		"bad_request",
	);
});

// The form is refused before anything is written.
test.each([undefined, null, {}, "form"])("a bad form: %j", async (form) => {
	const body = JSON.stringify({ id: ID, version: VERSION, form });
	for (const response of [
		await apiAdd(request(bearer, body), deps),
		await apiSaveTransaction(request(bearer, body), ID, deps),
	]) {
		expect(response.status).toBe(200);
		const answer = await response.json();
		expect(answer.result).toBe("invalid");
		expect(answer.errors.amount).toBe("Enter an amount above 0, like 12.30");
	}
});
