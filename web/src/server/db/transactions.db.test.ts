import { afterAll, beforeEach, expect, test } from "vitest";
import type { TransactionValues } from "../../lib/transaction-form";
import { createSql } from "./client";
import {
	addTransaction,
	deleteTransaction,
	getTransaction,
	listCategories,
	listMonths,
	listTransactions,
	updateTransaction,
} from "./transactions";

function requiredUrl(name: string): string {
	const url = process.env[name];
	if (!url) throw new Error(`${name} is not set: run npm run test:db`);
	return url;
}

// admin seeds and inspects. app is what the functions under test get: it has the app role's grants
// and nothing more, so a missing grant fails here.
const admin = createSql(requiredUrl("TEST_ADMIN_URL"));
const app = createSql(requiredUrl("TEST_APP_URL"));

let me: string;
let other: string;

async function createUser(email: string): Promise<string> {
	const [user] = await admin<{ id: string }[]>`
		INSERT INTO users (name, email) VALUES ('Test', ${email}) RETURNING id`;
	if (!user) throw new Error("no user");
	return user.id;
}

interface Seed {
	user_id?: string;
	occurred_at?: string;
	merchant_raw?: string | null;
	merchant?: string | null;
	category?: string | null;
	status?: string;
	direction?: string;
	llm_category?: string | null;
	updated_at?: string;
}

async function seed(changes: Seed = {}): Promise<string> {
	const row = {
		user_id: me,
		occurred_at: "2026-12-22T02:42:37Z",
		merchant_raw: "SHOPEE  sg mp",
		merchant: "Shopee",
		amount_cents: 1230,
		direction: "outflow",
		category: "Shopping",
		status: "needs_review",
		...changes,
	};
	const [txn] = await admin<{ id: string }[]>`
		INSERT INTO transactions ${admin(row)} RETURNING id`;
	if (!txn) throw new Error("no transaction");
	return txn.id;
}

// The whole stored row, for checking what did and didn't change.
async function stored(id: string) {
	const [row] = await admin`SELECT * FROM transactions WHERE id = ${id}`;
	return row;
}

async function versionOf(id: string): Promise<string> {
	const row = await getTransaction(app, me, id);
	if (!row) throw new Error("no row");
	return row.version;
}

const aliases = () =>
	admin`SELECT raw_name, merchant, category, origin FROM merchant_aliases WHERE user_id = ${me}`;

const values: TransactionValues = {
	merchant: "Shopee SG",
	category: "Groceries",
	amountCents: 4500,
	direction: "inflow",
	occurredAt: "2026-12-20T01:15:00.000Z",
	notes: "new note",
};

const december = { month: "2026-12" };

beforeEach(async () => {
	await admin`TRUNCATE users CASCADE`;
	me = await createUser("me@example.com");
	other = await createUser("other@example.com");
});

afterAll(async () => {
	await Promise.all([admin.end(), app.end()]);
});

test("list: a row has every field in the shape the page expects", async () => {
	const id = await seed({
		llm_category: "Food",
		updated_at: "2026-12-23 10:00:00.123456+00",
	});
	expect(await listTransactions(app, me, december)).toEqual([
		{
			id,
			occurredAt: "2026-12-22T02:42:37.000Z",
			merchantRaw: "SHOPEE  sg mp",
			merchant: "Shopee",
			amountCents: 1230,
			currency: "SGD",
			direction: "outflow",
			category: "Shopping",
			card: null,
			status: "needs_review",
			llmCategory: "Food",
			notes: null,
			version: expect.stringContaining(".123456"),
		},
	]);
});

test("list: the month turns over at midnight SGT", async () => {
	const before = await seed({ occurred_at: "2026-11-30T15:59:59Z" });
	const after = await seed({ occurred_at: "2026-11-30T16:00:00Z" });
	const ids = async (month: string) =>
		(await listTransactions(app, me, { month })).map((t) => t.id);
	expect(await ids("2026-11")).toEqual([before]);
	expect(await ids("2026-12")).toEqual([after]);
});

test("list: newest first", async () => {
	const older = await seed({ occurred_at: "2026-12-01T00:00:00Z" });
	const newer = await seed({ occurred_at: "2026-12-02T00:00:00Z" });
	const rows = await listTransactions(app, me, december);
	expect(rows.map((t) => t.id)).toEqual([newer, older]);
});

test("list: rows at the same time have a fixed order", async () => {
	const ids = [await seed(), await seed(), await seed()].sort().reverse();
	const rows = await listTransactions(app, me, december);
	expect(rows.map((t) => t.id)).toEqual(ids);
});

test("list: another user's rows never appear", async () => {
	const theirs = await seed({ user_id: other });
	expect(await listTransactions(app, me, december)).toEqual([]);
	expect(await getTransaction(app, me, theirs)).toBeNull();
	expect(await listMonths(app, me)).toEqual([]);
});

test("list: category and merchant filters combine", async () => {
	const match = await seed({ merchant: "Ya Kun", category: "Food" });
	await seed({ merchant: "Ya Kun", category: "Shopping" });
	await seed({ merchant: "Koufu", category: "Food" });
	const rows = await listTransactions(app, me, {
		...december,
		category: "Food",
		merchant: "ya k",
	});
	expect(rows.map((t) => t.id)).toEqual([match]);
});

test.each([
	["50%", "50% OFF", "500 STORE"],
	["a_b", "a_b", "axb"],
	["a\\b", "a\\b", "ab"],
])("list: %j in the merchant filter is literal", async (filter, hit, miss) => {
	await seed({ merchant: hit });
	await seed({ merchant: miss });
	const rows = await listTransactions(app, me, {
		...december,
		merchant: filter,
	});
	expect(rows.map((t) => t.merchant)).toEqual([hit]);
});

test("list: a payment is found by its own name and by the bank's", async () => {
	const id = await seed({
		merchant: "Dinner with mum",
		merchant_raw: "KOUFU PTE LTD",
	});
	for (const merchant of ["dinner", "koufu"]) {
		const rows = await listTransactions(app, me, { ...december, merchant });
		expect(rows.map((t) => t.id)).toEqual([id]);
	}
});

test("list: with no merchant, the bank's name is searched, as shown", async () => {
	const id = await seed({ merchant: null, merchant_raw: "KOUFU PTE LTD" });
	const rows = await listTransactions(app, me, {
		...december,
		merchant: "koufu",
	});
	expect(rows.map((t) => t.id)).toEqual([id]);
});

test("update: saves every field, with a microsecond updated_at", async () => {
	const id = await seed({
		llm_category: "Food",
		updated_at: "2026-12-23 10:00:00.123456+00",
	});
	const version = await versionOf(id);
	expect(await updateTransaction(app, me, id, version, values, false)).toBe(
		"saved",
	);
	const row = await stored(id);
	expect(row).toMatchObject({
		merchant: "Shopee SG",
		category: "Groceries",
		amount_cents: 4500,
		direction: "inflow",
		occurred_at: new Date("2026-12-20T01:15:00Z"),
		notes: "new note",
		// Left alone.
		merchant_raw: "SHOPEE  sg mp",
		llm_category: "Food",
		currency: "SGD",
	});
	expect(row?.reviewed_at).toBeInstanceOf(Date);
	expect(await versionOf(id)).not.toBe(version);
	expect(await aliases()).toHaveLength(0);
});

test.each([
	["needs_review", "provisional"],
	["provisional", "provisional"],
	["confirmed", "confirmed"],
	["flagged", "flagged"],
])("update: status %s becomes %s", async (from, to) => {
	const id = await seed({ status: from });
	await updateTransaction(app, me, id, await versionOf(id), values, false);
	expect((await stored(id))?.status).toBe(to);
});

test("update: a row changed elsewhere is not overwritten", async () => {
	const id = await seed();
	const version = await versionOf(id);
	await admin`UPDATE transactions SET category = 'Food', updated_at = now() WHERE id = ${id}`;
	const before = await stored(id);
	expect(await updateTransaction(app, me, id, version, values, true)).toBe(
		"changed",
	);
	expect(await stored(id)).toEqual(before);
	expect(await aliases()).toHaveLength(0);
});

test("update and delete: another user's row is out of reach", async () => {
	const id = await seed({ user_id: other });
	const theirs = await getTransaction(app, other, id);
	const version = theirs?.version ?? "";
	const before = await stored(id);
	expect(await updateTransaction(app, me, id, version, values, true)).toBe(
		"gone",
	);
	expect(await deleteTransaction(app, me, id, version)).toBe("gone");
	expect(await stored(id)).toEqual(before);
});

test("update: the seconds survive unless the minute changes", async () => {
	const id = await seed({ occurred_at: "2026-12-22T02:42:37Z" });
	const save = async (occurredAt: string) => {
		const version = await versionOf(id);
		await updateTransaction(
			app,
			me,
			id,
			version,
			{ ...values, occurredAt },
			false,
		);
		return (await stored(id))?.occurred_at.toISOString();
	};
	expect(await save("2026-12-22T02:42:00.000Z")).toBe(
		"2026-12-22T02:42:37.000Z",
	);
	expect(await save("2026-12-22T02:43:00.000Z")).toBe(
		"2026-12-22T02:43:00.000Z",
	);
});

test("remember: writes a user alias under the normalized name, over an llm one", async () => {
	await admin`
		INSERT INTO merchant_aliases (user_id, raw_name, merchant, category, origin)
		VALUES (${me}, 'SHOPEE SG MP', 'shopee?', 'Shopping', 'llm')`;
	const id = await seed();
	await updateTransaction(app, me, id, await versionOf(id), values, true);
	expect([...(await aliases())]).toEqual([
		{
			raw_name: "SHOPEE SG MP",
			merchant: "Shopee SG",
			category: "Groceries",
			origin: "user",
		},
	]);
});

test("remember: a blank merchant falls back to the bank's name", async () => {
	const id = await seed();
	const blank = { ...values, merchant: null };
	await updateTransaction(app, me, id, await versionOf(id), blank, true);
	expect((await aliases())[0]?.merchant).toBe("SHOPEE  sg mp");
});

test.each([
	null,
	"Grab*A-123",
])("remember: %j saves but writes no alias", async (merchantRaw) => {
	const id = await seed({ merchant_raw: merchantRaw });
	expect(
		await updateTransaction(app, me, id, await versionOf(id), values, true),
	).toBe("saved");
	expect(await aliases()).toHaveLength(0);
});

test("update: if the save fails, nothing is written", async () => {
	const id = await seed();
	const before = await stored(id);
	const bad = { ...values, category: "No such category" };
	await expect(
		updateTransaction(app, me, id, await versionOf(id), bad, true),
	).rejects.toMatchObject({ code: "23503" });
	expect(await stored(id)).toEqual(before);
	expect(await aliases()).toHaveLength(0);
});

test("remember: if the alias can't be written, the edit is undone too", async () => {
	const id = await seed();
	const before = await stored(id);
	const version = await versionOf(id);
	await admin`ALTER TABLE merchant_aliases ADD CONSTRAINT test_refuse CHECK (false)`;
	try {
		await expect(
			updateTransaction(app, me, id, version, values, true),
		).rejects.toMatchObject({ code: "23514" });
	} finally {
		await admin`ALTER TABLE merchant_aliases DROP CONSTRAINT test_refuse`;
	}
	expect(await stored(id)).toEqual(before);
});

test("remember: if the edit fails at commit, no alias is left behind", async () => {
	const id = await seed();
	const before = await stored(id);
	const version = await versionOf(id);
	// A deferred trigger runs at COMMIT, after both writes have succeeded.
	await admin`
		CREATE FUNCTION test_refuse() RETURNS trigger LANGUAGE plpgsql
		AS 'BEGIN RAISE check_violation; END'`;
	await admin`
		CREATE CONSTRAINT TRIGGER test_refuse AFTER UPDATE ON transactions
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION test_refuse()`;
	try {
		await expect(
			updateTransaction(app, me, id, version, values, true),
		).rejects.toMatchObject({ code: "23514" });
	} finally {
		await admin`DROP FUNCTION test_refuse CASCADE`;
	}
	expect(await stored(id)).toEqual(before);
	expect(await aliases()).toHaveLength(0);
});

test("delete: takes the source link, keeps the capture event", async () => {
	const id = await seed();
	await admin`
		WITH event AS (
			INSERT INTO capture_events (user_id, source, payload, dedupe_key)
			VALUES (${me}, 'bank_sms', '{}', sha256('x')) RETURNING id
		)
		INSERT INTO transaction_sources (capture_event_id, transaction_id)
		SELECT id, ${id} FROM event`;
	const version = await versionOf(id);
	expect(await deleteTransaction(app, me, id, version)).toBe("deleted");
	expect(await stored(id)).toBeUndefined();
	expect(await admin`SELECT 1 FROM transaction_sources`).toHaveLength(0);
	expect(await admin`SELECT 1 FROM capture_events`).toHaveLength(1);
	expect(await deleteTransaction(app, me, id, version)).toBe("gone");
});

test("delete: a row changed elsewhere stays", async () => {
	const id = await seed();
	const version = await versionOf(id);
	await admin`UPDATE transactions SET updated_at = now() WHERE id = ${id}`;
	expect(await deleteTransaction(app, me, id, version)).toBe("changed");
	expect(await stored(id)).toBeDefined();
});

test("add: a confirmed SGD row, and only one however often it is sent", async () => {
	const id = "0190a000-0000-7000-8000-000000000001";
	await addTransaction(app, me, id, values);
	await addTransaction(app, me, id, values);
	expect(await listTransactions(app, me, december)).toHaveLength(1);
	expect(await stored(id)).toMatchObject({
		user_id: me,
		merchant: "Shopee SG",
		category: "Groceries",
		amount_cents: 4500,
		direction: "inflow",
		occurred_at: new Date("2026-12-20T01:15:00Z"),
		notes: "new note",
		status: "confirmed",
		currency: "SGD",
		merchant_raw: null,
		card: null,
		confidence: null,
	});
});

test("add: sent again with a correction, the correction wins", async () => {
	const id = "0190a000-0000-7000-8000-000000000001";
	expect(await addTransaction(app, me, id, values)).toBe("saved");
	const corrected = { ...values, amountCents: 750, notes: null };
	expect(await addTransaction(app, me, id, corrected)).toBe("saved");
	expect(await listTransactions(app, me, december)).toHaveLength(1);
	expect(await stored(id)).toMatchObject({ amount_cents: 750, notes: null });
});

test("add: sent again after the row was edited elsewhere, the edit stays", async () => {
	const id = "0190a000-0000-7000-8000-000000000001";
	await addTransaction(app, me, id, values);
	// As the bot's CorrectCategory does.
	await admin`UPDATE transactions SET category = 'Travel', reviewed_at = now(), updated_at = now() WHERE id = ${id}`;
	expect(await addTransaction(app, me, id, values)).toBe("changed");
	expect((await stored(id))?.category).toBe("Travel");
});

test("add: another user's id is out of reach", async () => {
	const id = await seed({ user_id: other });
	const before = await stored(id);
	expect(await addTransaction(app, me, id, values)).toBe("gone");
	expect(await stored(id)).toEqual(before);
});

test("months: distinct SGT months, newest first", async () => {
	await seed({ occurred_at: "2026-10-05T00:00:00Z" });
	await seed({ occurred_at: "2026-11-30T16:00:00Z" });
	await seed({ occurred_at: "2026-12-05T00:00:00Z" });
	expect(await listMonths(app, me)).toEqual(["2026-12", "2026-10"]);
});

test("categories: names and types, by name", async () => {
	const categories = await listCategories(app);
	expect(categories[0]).toEqual({ name: "Accommodation", type: "expense" });
	expect(categories).toContainEqual({ name: "Transfer", type: "transfer" });
});
