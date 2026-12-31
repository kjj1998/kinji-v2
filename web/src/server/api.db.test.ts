// The API with the real Better Auth and Postgres, as the app role. Requests carry what the iPhone
// app sends: no Cookie, Origin or Sec-Fetch headers.

import { betterAuth } from "better-auth";
import { hashPassword } from "better-auth/crypto";
import {
	afterAll,
	afterEach,
	beforeAll,
	beforeEach,
	expect,
	test,
	vi,
} from "vitest";
import {
	type ApiDeps,
	type ApiTransaction,
	apiAdd,
	apiApprove,
	apiCategories,
	apiDashboard,
	apiDelete,
	apiReview,
	apiSave,
	apiSaveTransaction,
	apiSearch,
	apiTransaction,
	apiTransactions,
} from "./api";
import { buildAuthOptions } from "./auth";
import { createSql } from "./db/client";

function requiredUrl(name: string): string {
	const url = process.env[name];
	if (!url) throw new Error(`${name} is not set: run npm run test:db`);
	return url;
}

const BASE = "https://example.test";
const PASSWORD = "correct horse battery";

const admin = createSql(requiredUrl("TEST_ADMIN_URL"));
const app = createSql(requiredUrl("TEST_APP_URL"));

function authOn(databaseUrl: string) {
	const options = buildAuthOptions({
		databaseUrl,
		authSecret: "x".repeat(32),
		authUrl: BASE,
	});
	return { auth: betterAuth(options), pool: options.database };
}
const { auth, pool } = authOn(requiredUrl("TEST_APP_URL"));
const deps: ApiDeps = {
	getSession: (headers) => auth.api.getSession({ headers }),
	sql: () => app,
};

let hash: string;
let me: string;
let other: string;

async function createUser(username: string): Promise<string> {
	const [user] = await admin<{ id: string }[]>`
		INSERT INTO users (name, email, username, display_username)
		VALUES ('Test', ${`${username}@example.com`}, ${username}, ${username})
		RETURNING id`;
	if (!user) throw new Error("no user");
	await admin`
		INSERT INTO account (user_id, account_id, provider_id, password)
		VALUES (${user.id}, ${user.id}, 'credential', ${hash})`;
	return user.id;
}

async function seed(changes: Record<string, unknown> = {}): Promise<string> {
	const row = {
		user_id: me,
		occurred_at: "2026-12-12T00:41:00Z",
		merchant_raw: "COS SG0002",
		merchant: "Cos",
		amount_cents: 5900,
		direction: "outflow",
		category: "Shopping",
		confidence: 0.5,
		status: "needs_review",
		...changes,
	};
	const [txn] = await admin<{ id: string }[]>`
		INSERT INTO transactions ${admin(row)} RETURNING id`;
	if (!txn) throw new Error("no transaction");
	return txn.id;
}

async function versionOf(id: string): Promise<string> {
	const [row] = await admin<{ version: string }[]>`
		SELECT updated_at::text AS version FROM transactions WHERE id = ${id}`;
	if (!row) throw new Error("no row");
	return row.version;
}

const post = (path: string, headers: Record<string, string>, body: unknown) =>
	new Request(`${BASE}${path}`, {
		method: "POST",
		headers: { "content-type": "application/json", ...headers },
		body: JSON.stringify(body),
	});

const signIn = (username: string, password = PASSWORD) =>
	auth.handler(post("/api/auth/sign-in/username", {}, { username, password }));

async function tokenFor(username: string): Promise<string> {
	const token = (await signIn(username)).headers.get("set-auth-token");
	if (!token) throw new Error("no token");
	return token;
}

const as = (token: string) => ({ authorization: `Bearer ${token}` });
const list = (token: string) =>
	apiReview(new Request(`${BASE}/api/v1/review`, { headers: as(token) }), deps);

async function send(
	action: typeof apiSave,
	token: string,
	id: string,
	body: unknown,
) {
	const response = await action(post("/", as(token), body), id, deps);
	return [response.status, await response.json()];
}

const log = vi.spyOn(console, "error");

beforeAll(async () => {
	hash = await hashPassword(PASSWORD);
});
beforeEach(async () => {
	log.mockImplementation(() => {});
	await admin`TRUNCATE users CASCADE`;
	me = await createUser("sam");
	other = await createUser("alex");
});
afterEach(() => {
	log.mockReset();
});
afterAll(async () => {
	await Promise.all([admin.end(), app.end(), pool.end()]);
});

test("sign in, list, sign out", async () => {
	const id = await seed({ card: "1234", notes: "low confidence" });
	const grab = await seed({
		merchant_raw: "GRAB*A-123",
		occurred_at: "2026-12-13T00:00:00Z",
	});
	await seed({ user_id: other });
	await seed({ status: "provisional" });
	const token = await tokenFor("sam");

	const response = await list(token);
	expect(response.status).toBe(200);
	expect(response.headers.get("cache-control")).toBe("no-store");
	const page = await response.json();
	expect(page.payments).toEqual([
		{
			id,
			version: await versionOf(id),
			occurredAt: "2026-12-12T00:41:00.000Z",
			merchant: "Cos",
			merchantRaw: "COS SG0002",
			amountCents: 5900,
			currency: "SGD",
			direction: "outflow",
			category: "Shopping",
			card: "1234",
			notes: "low confidence",
			confidence: 0.5,
			canRemember: true,
		},
		expect.objectContaining({ id: grab, canRemember: false }),
	]);
	expect(page.categories).toContainEqual({ name: "Food", type: "expense" });

	const out = await auth.handler(post("/api/auth/sign-out", as(token), {}));
	expect(out.status).toBe(200);
	expect((await list(token)).status).toBe(401);
	expect(await admin`SELECT 1 FROM session`).toHaveLength(0);
});

test("a wrong password gives 401 and no token", async () => {
	const response = await signIn("sam", "not the password");
	expect(response.status).toBe(401);
	expect(response.headers.get("set-auth-token")).toBeNull();
});

test("a session token from the database isn't a login", async () => {
	await tokenFor("sam");
	const [row] = await admin<{ token: string }[]>`SELECT token FROM session`;
	expect((await list(row?.token ?? "")).status).toBe(401);
	expect((await list(`${row?.token}.${"A".repeat(43)}`)).status).toBe(401);
});

test("an expired login", async () => {
	const token = await tokenFor("sam");
	await admin`UPDATE session SET expires_at = now() - interval '1 minute'`;
	expect((await list(token)).status).toBe(401);
});

test("using the app renews the login", async () => {
	const token = await tokenFor("sam");
	await admin`UPDATE session SET expires_at = now() + interval '3 days'`;
	expect((await list(token)).status).toBe(200);
	expect(
		await admin`SELECT 1 FROM session WHERE expires_at > now() + interval '6 days'`,
	).toHaveLength(1);
	expect((await list(token)).status).toBe(200);
});

// The app must not take an outage for a log-out.
test("with the database down, a login is unavailable, not signed out", async () => {
	const token = await tokenFor("sam");
	const down = authOn("postgres://u:p@127.0.0.1:1/db");
	try {
		const response = await apiReview(
			new Request(BASE, { headers: as(token) }),
			{
				getSession: (headers) => down.auth.api.getSession({ headers }),
				sql: () => app,
			},
		);
		expect(response.status).toBe(503);
	} finally {
		await down.pool.end();
	}
});

test("approve: every answer", async () => {
	const token = await tokenFor("sam");
	const id = await seed();
	const version = await versionOf(id);
	const blank = await seed({ category: null });
	const theirs = await seed({ user_id: other });

	const approve = (of: string, v: string) =>
		send(apiApprove, token, of, { version: v });
	expect(await approve(blank, await versionOf(blank))).toEqual([
		200,
		{ result: "uncategorized" },
	]);
	expect(await approve(theirs, await versionOf(theirs))).toEqual([
		200,
		{ result: "gone" },
	]);
	expect(await approve(id, "2020-01-01 00:00:00+00")).toEqual([
		200,
		{ result: "changed" },
	]);
	expect(await approve(id, version)).toEqual([200, { result: "saved" }]);
	expect(await approve(id, version)).toEqual([200, { result: "reviewed" }]);
	expect(
		await admin`SELECT 1 FROM transactions WHERE id = ${theirs} AND status = 'needs_review'`,
	).toHaveLength(1);
});

test("save: a new name and category, remembered", async () => {
	const token = await tokenFor("sam");
	const id = await seed();
	const body = {
		version: await versionOf(id),
		category: "Travel",
		merchant: " COS ",
		remember: true,
	};
	expect(
		await send(apiSave, token, id, { ...body, category: "No such" }),
	).toEqual([200, { result: "invalid" }]);
	expect(await send(apiSave, token, id, body)).toEqual([
		200,
		{ result: "saved" },
	]);
	expect(await send(apiSave, token, id, body)).toEqual([
		200,
		{ result: "reviewed" },
	]);
	const [row] = await admin`
		SELECT merchant, merchant_raw, category, status FROM transactions WHERE id = ${id}`;
	expect(row).toEqual({
		merchant: "COS",
		merchant_raw: "COS SG0002",
		category: "Travel",
		status: "provisional",
	});
	expect([
		...(await admin`SELECT user_id, merchant, category FROM merchant_aliases`),
	]).toEqual([{ user_id: me, merchant: "COS", category: "Travel" }]);
});

// --- Transactions ---

const FORM = {
	merchant: "COS",
	category: "Shopping",
	amount: "59.00",
	direction: "outflow",
	occurredAt: "2026-12-12T08:41",
	notes: "",
};

async function get(token: string, query = "") {
	const url = `${BASE}/api/v1/transactions${query}`;
	const response = await apiTransactions(
		new Request(url, { headers: as(token) }),
		deps,
	);
	expect(response.status).toBe(200);
	expect(response.headers.get("cache-control")).toBe("no-store");
	return response.json();
}
async function one(token: string, id: string) {
	const request = new Request(`${BASE}/`, { headers: as(token) });
	return (await apiTransaction(request, id, deps)).json();
}
async function search(token: string, text: string) {
	const response = await apiSearch(post("/", as(token), { text }), deps);
	expect(response.status).toBe(200);
	return response.json();
}
const names = (page: { payments: ApiTransaction[] }) =>
	page.payments.map((p) => p.merchant);

test("transactions: one month, one category, only mine", async () => {
	const token = await tokenFor("sam");
	const id = await seed();
	await seed({ merchant: "Koufu", category: "Food", status: "confirmed" });
	// 00:30 on 1 December in Singapore, still November in UTC.
	await seed({ merchant: "Late", occurred_at: "2026-11-30T16:30:00Z" });
	await seed({ merchant: "Older", occurred_at: "2026-10-05T00:00:00Z" });
	await seed({ merchant: "Theirs", user_id: other });

	const page = await get(token, "?month=2026-12");
	expect(names(page).sort()).toEqual(["Cos", "Koufu", "Late"]);
	expect(page.month).toBe("2026-12");
	expect(page.months).toEqual(expect.arrayContaining(["2026-12", "2026-10"]));
	expect(page.categories).toContainEqual({ name: "Food", type: "expense" });
	const cos = page.payments.find((p: ApiTransaction) => p.id === id);
	expect(cos).toEqual({
		id,
		version: await versionOf(id),
		occurredAt: "2026-12-12T00:41:00.000Z",
		merchant: "Cos",
		merchantRaw: "COS SG0002",
		amountCents: 5900,
		currency: "SGD",
		direction: "outflow",
		category: "Shopping",
		card: null,
		notes: null,
		status: "needs_review",
		canRemember: true,
	});
	expect(names(await get(token, "?month=2026-12&category=Food"))).toEqual([
		"Koufu",
	]);
	expect((await get(token, "?month=nonsense")).month).toMatch(/^\d{4}-\d{2}$/);
});

test("search: both names, every month, newest first, only mine", async () => {
	const token = await tokenFor("sam");
	await seed({ merchant: "Koufu", occurred_at: "2026-10-05T00:00:00Z" });
	await seed({ merchant: "Lunch", merchant_raw: "KOUFU PTE LTD" });
	await seed({ merchant: "100% Juice", merchant_raw: null });
	await seed({ merchant: "a_b", merchant_raw: null });
	await seed({ merchant: "Koufu", user_id: other });

	expect(await search(token, " kOuF ")).toMatchObject({ more: false });
	expect(names(await search(token, " kOuF "))).toEqual(["Lunch", "Koufu"]);
	expect(names(await search(token, "0%"))).toEqual(["100% Juice"]);
	expect(names(await search(token, "%%"))).toEqual([]);
	expect(names(await search(token, "a_"))).toEqual(["a_b"]);
});

test("search: says when there are more than 100", async () => {
	const token = await tokenFor("sam");
	for (let i = 0; i < 100; i++) await seed({ merchant: "Koufu" });
	let found = await search(token, "koufu");
	expect([found.payments.length, found.more]).toEqual([100, false]);
	const oldest = await seed({
		merchant: "Koufu",
		occurred_at: "2020-01-01T00:00:00Z",
	});
	found = await search(token, "koufu");
	expect([found.payments.length, found.more]).toEqual([100, true]);
	expect(found.payments.map((p: ApiTransaction) => p.id)).not.toContain(oldest);
});

test("add: the same form sent twice is one payment", async () => {
	const token = await tokenFor("sam");
	const id = crypto.randomUUID();
	const add = async (form: unknown) =>
		(await apiAdd(post("/", as(token), { id, form }), deps)).json();
	expect(await add(FORM)).toEqual({ result: "saved" });
	expect(await add({ ...FORM, amount: "60" })).toEqual({ result: "saved" });
	const page = await get(token, "?month=2026-12");
	expect(page.payments).toHaveLength(1);
	expect(page.payments[0]).toMatchObject({
		id,
		amountCents: 6000,
		status: "confirmed",
		occurredAt: "2026-12-12T00:41:00.000Z",
	});
	expect(await add({ ...FORM, category: "Nope" })).toEqual({
		result: "invalid",
		errors: { category: "Pick a category" },
	});
	// Someone else sending my payment's id changes nothing.
	const theirs = await apiAdd(
		post("/", as(await tokenFor("alex")), { id, form: FORM }),
		deps,
	);
	expect(await theirs.json()).toEqual({ result: "gone" });
	expect((await one(token, id)).payment.amountCents).toBe(6000);
});

test("add: another currency, from the chat", async () => {
	const token = await tokenFor("sam");
	const id = crypto.randomUUID();
	const body = { id, form: FORM, currency: "MYR" };
	for (let i = 0; i < 2; i++) {
		const added = await apiAdd(post("/", as(token), body), deps);
		expect(await added.json()).toEqual({ result: "saved" });
	}
	expect((await one(token, id)).payment.currency).toBe("MYR");
	const version = await versionOf(id);
	await send(apiSaveTransaction, token, id, { version, form: FORM });
	expect((await one(token, id)).payment.currency).toBe("MYR");
});

test("categories: the picker's list", async () => {
	const response = await apiCategories(
		new Request(`${BASE}/`, { headers: as(await tokenFor("sam")) }),
		deps,
	);
	const { categories } = await response.json();
	expect(categories).toContainEqual({ name: "Food", type: "expense" });
	expect(categories).toContainEqual({ name: "Transfer", type: "transfer" });
});

test("edit: every result", async () => {
	const token = await tokenFor("sam");
	const id = await seed();
	const version = await versionOf(id);
	const save = (body: unknown, at = id) =>
		send(apiSaveTransaction, token, at, body);

	expect(
		await save({ version, form: { ...FORM, amount: "0" }, remember: true }),
	).toEqual([
		200,
		{
			result: "invalid",
			errors: { amount: "Enter an amount above 0, like 12.30" },
		},
	]);
	expect(await save({ version, form: FORM, remember: true })).toEqual([
		200,
		{ result: "saved" },
	]);
	const { payment } = await one(token, id);
	expect(payment).toMatchObject({ merchant: "COS", status: "provisional" });
	expect(
		await admin`SELECT raw_name, merchant, category FROM merchant_aliases`,
	).toEqual([
		{ raw_name: "COS SG0002", merchant: "COS", category: "Shopping" },
	]);
	expect(await save({ version, form: FORM })).toEqual([
		200,
		{ result: "changed" },
	]);
	await admin`DELETE FROM transactions WHERE id = ${id}`;
	expect(await save({ version: payment.version, form: FORM })).toEqual([
		200,
		{ result: "gone" },
	]);
	expect(await one(token, id)).toEqual({ payment: null });
});

test("delete: every result", async () => {
	const token = await tokenFor("sam");
	const id = await seed();
	const old = await versionOf(id);
	await admin`UPDATE transactions SET updated_at = now() + interval '1 s' WHERE id = ${id}`;
	const remove = (version: string) => send(apiDelete, token, id, { version });
	expect(await remove(old)).toEqual([200, { result: "changed" }]);
	const version = await versionOf(id);
	expect(await remove(version)).toEqual([200, { result: "deleted" }]);
	expect(await remove(version)).toEqual([200, { result: "gone" }]);
});

test("someone else's payment can't be seen, edited or deleted", async () => {
	const token = await tokenFor("sam");
	const id = await seed({ user_id: other });
	const version = await versionOf(id);
	expect(await one(token, id)).toEqual({ payment: null });
	expect(
		await send(apiSaveTransaction, token, id, { version, form: FORM }),
	).toEqual([200, { result: "gone" }]);
	expect(await send(apiDelete, token, id, { version })).toEqual([
		200,
		{ result: "gone" },
	]);
	expect(await versionOf(id)).toBe(version);
});

test("dashboard: one month, only mine", async () => {
	await seed({ amount_cents: 5900 });
	await seed({ amount_cents: 1000, occurred_at: "2026-11-12T00:41:00Z" });
	await seed({ user_id: other, amount_cents: 7777 });
	const token = await tokenFor("sam");
	const get = async (query: string) =>
		(
			await apiDashboard(
				new Request(`${BASE}/api/v1/dashboard${query}`, {
					headers: { authorization: `Bearer ${token}` },
				}),
				deps,
			)
		).json();
	const december = await get("?month=2026-12");
	expect(december).toMatchObject({
		month: "2026-12",
		headline: { amount: "$59.00" },
		categories: [{ name: "Shopping", cents: 5900 }],
		changes: [{ name: "Shopping", amount: "+$49.00" }],
	});
	expect(JSON.stringify(december)).not.toContain("77.77");
	expect((await get("?month=2026-11")).headline.amount).toBe("$10.00");
	expect(await get("?month=nonsense")).toEqual(await get(""));
});
