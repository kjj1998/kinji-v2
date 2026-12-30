import { afterAll, beforeEach, expect, test } from "vitest";
import { createSql } from "./client";
import {
	approveTransaction,
	countReview,
	listReview,
	recategorizeTransaction,
} from "./review";

function requiredUrl(name: string): string {
	const url = process.env[name];
	if (!url) throw new Error(`${name} is not set: run npm run test:db`);
	return url;
}

// admin seeds and inspects; app has only the app role's grants.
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

async function seed(changes: Record<string, unknown> = {}): Promise<string> {
	const row = {
		user_id: me,
		occurred_at: "2026-12-22T02:42:37Z",
		merchant_raw: "SHOPEE  sg mp",
		merchant: "Shopee",
		amount_cents: 1230,
		direction: "outflow",
		category: "Shopping",
		llm_category: "Shopping",
		confidence: 0.62,
		status: "needs_review",
		updated_at: "2026-12-23 10:00:00.123456+00",
		...changes,
	};
	const [txn] = await admin<{ id: string }[]>`
		INSERT INTO transactions ${admin(row)} RETURNING id`;
	if (!txn) throw new Error("no transaction");
	return txn.id;
}

async function stored(id: string) {
	const [row] = await admin`SELECT * FROM transactions WHERE id = ${id}`;
	return row;
}

async function versionOf(id: string): Promise<string> {
	const [row] = await admin<{ version: string }[]>`
		SELECT updated_at::text AS version FROM transactions WHERE id = ${id}`;
	if (!row) throw new Error("no row");
	return row.version;
}

const aliases = async () => [
	...(await admin`SELECT raw_name, merchant, category, origin FROM merchant_aliases WHERE user_id = ${me}`),
];

// The two ways to clear a payment, for the rules they share.
const actions = {
	approve: (id: string, version: string) =>
		approveTransaction(app, me, id, version),
	recategorize: (id: string, version: string) =>
		recategorizeTransaction(app, me, id, version, "Food", true),
};
const both = Object.entries(actions);

beforeEach(async () => {
	await admin`TRUNCATE users CASCADE`;
	me = await createUser("me@example.com");
	other = await createUser("other@example.com");
});

afterAll(async () => {
	await Promise.all([admin.end(), app.end()]);
});

test("list and count: only what needs review, oldest first", async () => {
	// Same time, larger id first, so insertion order can't pass for id order.
	const [low, high] = [
		"0190a000-0000-7000-8000-000000000001",
		"0190a000-0000-7000-8000-000000000002",
	];
	await seed({ id: high, occurred_at: "2026-12-22T00:00:00Z" });
	await seed({ id: low, occurred_at: "2026-12-22T00:00:00Z" });
	const older = await seed({ occurred_at: "2026-11-01T00:00:00Z" });
	for (const status of ["provisional", "confirmed", "flagged"])
		await seed({ status });
	await seed({ user_id: other });

	const rows = await listReview(app, me);
	expect(rows.map((t) => t.id)).toEqual([older, low, high]);
	expect(await countReview(app, me)).toBe(3);
});

test("list: a row has what the card shows", async () => {
	const id = await seed({ card: "1234", notes: "hi" });
	expect(await listReview(app, me)).toEqual([
		{
			id,
			occurredAt: "2026-12-22T02:42:37.000Z",
			merchantRaw: "SHOPEE  sg mp",
			merchant: "Shopee",
			amountCents: 1230,
			currency: "SGD",
			direction: "outflow",
			category: "Shopping",
			card: "1234",
			status: "needs_review",
			llmCategory: "Shopping",
			notes: "hi",
			confidence: 0.62,
			version: expect.stringContaining(".123456"),
		},
	]);
});

test("nothing to review", async () => {
	expect(await listReview(app, me)).toEqual([]);
	expect(await countReview(app, me)).toBe(0);
});

test("approve: clears the review and changes nothing else", async () => {
	const id = await seed();
	const before = await stored(id);
	expect(await approveTransaction(app, me, id, await versionOf(id))).toBe(
		"saved",
	);
	const after = await stored(id);
	expect(after).toEqual({
		...before,
		status: "provisional",
		reviewed_at: expect.any(Date),
		updated_at: expect.any(Date),
	});
	expect(after?.updated_at).not.toEqual(before?.updated_at);
	expect(await aliases()).toEqual([]);
});

test("approve: refused without a category", async () => {
	const id = await seed({ category: null });
	const before = await stored(id);
	expect(await approveTransaction(app, me, id, await versionOf(id))).toBe(
		"uncategorized",
	);
	expect(await stored(id)).toEqual(before);
});

test("recategorize: changes only the category, even on a 0.00 capture", async () => {
	const id = await seed({ amount_cents: 0, category: null });
	const before = await stored(id);
	expect(
		await recategorizeTransaction(
			app,
			me,
			id,
			await versionOf(id),
			"Food",
			false,
		),
	).toBe("saved");
	expect(await stored(id)).toEqual({
		...before,
		category: "Food",
		status: "provisional",
		reviewed_at: expect.any(Date),
		updated_at: expect.any(Date),
	});
	expect(await aliases()).toEqual([]);
});

// The version is current, so only the status can be what stops these.
test.each(both)("%s: already reviewed, nothing happens", async (_n, act) => {
	const id = await seed({ status: "provisional" });
	const before = await stored(id);
	expect(await act(id, await versionOf(id))).toBe("reviewed");
	expect(await stored(id)).toEqual(before);
	expect(await aliases()).toEqual([]);
});

test.each(both)("%s: handled in Telegram meanwhile", async (_n, act) => {
	const id = await seed({ category: null });
	const version = await versionOf(id);
	await admin`UPDATE transactions SET status = 'provisional', reviewed_at = now(), updated_at = now() WHERE id = ${id}`;
	expect(await act(id, version)).toBe("reviewed");
});

test.each(both)("%s: changed but still waiting", async (_n, act) => {
	const id = await seed();
	const version = await versionOf(id);
	await admin`UPDATE transactions SET category = 'Travel', updated_at = now() WHERE id = ${id}`;
	const before = await stored(id);
	expect(await act(id, version)).toBe("changed");
	expect(await stored(id)).toEqual(before);
	expect(await aliases()).toEqual([]);
});

test.each(both)("%s: another user's or a deleted row", async (_n, act) => {
	const theirs = await seed({ user_id: other });
	const before = await stored(theirs);
	expect(await act(theirs, await versionOf(theirs))).toBe("gone");
	expect(await stored(theirs)).toEqual(before);

	const mine = await seed();
	const version = await versionOf(mine);
	await admin`DELETE FROM transactions WHERE id = ${mine}`;
	expect(await act(mine, version)).toBe("gone");
});

test.each([
	["Shopee", "Shopee"],
	[null, "SHOPEE  sg mp"],
])("remember: merchant %j is stored as %j", async (merchant, want) => {
	const id = await seed({ merchant });
	await recategorizeTransaction(app, me, id, await versionOf(id), "Food", true);
	expect(await aliases()).toEqual([
		{
			raw_name: "SHOPEE SG MP",
			merchant: want,
			category: "Food",
			origin: "user",
		},
	]);
});

test.each([
	null,
	"Grab*A-123",
])("remember: %j saves but writes no alias", async (merchantRaw) => {
	const id = await seed({ merchant_raw: merchantRaw });
	expect(await actions.recategorize(id, await versionOf(id))).toBe("saved");
	expect(await aliases()).toEqual([]);
});

test("remember: if the alias can't be written, the category stays", async () => {
	const id = await seed();
	const before = await stored(id);
	const version = await versionOf(id);
	await admin`ALTER TABLE merchant_aliases ADD CONSTRAINT test_refuse CHECK (false)`;
	try {
		await expect(actions.recategorize(id, version)).rejects.toMatchObject({
			code: "23514",
		});
	} finally {
		await admin`ALTER TABLE merchant_aliases DROP CONSTRAINT test_refuse`;
	}
	expect(await stored(id)).toEqual(before);
});

test("rename: changes the name and category, never the bank's name", async () => {
	const id = await seed();
	const before = await stored(id);
	expect(
		await recategorizeTransaction(
			app,
			me,
			id,
			await versionOf(id),
			"Food",
			false,
			"Corner Shop",
		),
	).toBe("saved");
	expect(await stored(id)).toEqual({
		...before,
		merchant: "Corner Shop",
		category: "Food",
		status: "provisional",
		reviewed_at: expect.any(Date),
		updated_at: expect.any(Date),
	});
	expect(await aliases()).toEqual([]);
});

test("rename and remember: the alias has the new name", async () => {
	const id = await seed();
	const version = await versionOf(id);
	await recategorizeTransaction(app, me, id, version, "Food", true, "Shop");
	expect(await aliases()).toEqual([
		{
			raw_name: "SHOPEE SG MP",
			merchant: "Shop",
			category: "Food",
			origin: "user",
		},
	]);
});

test("rename: if the alias can't be written, the name stays", async () => {
	const id = await seed();
	const before = await stored(id);
	const version = await versionOf(id);
	await admin`ALTER TABLE merchant_aliases ADD CONSTRAINT test_refuse CHECK (false)`;
	try {
		await expect(
			recategorizeTransaction(app, me, id, version, "Food", true, "Shop"),
		).rejects.toMatchObject({ code: "23514" });
	} finally {
		await admin`ALTER TABLE merchant_aliases DROP CONSTRAINT test_refuse`;
	}
	expect(await stored(id)).toEqual(before);
});
