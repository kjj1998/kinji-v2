import { readFileSync } from "node:fs";
import { afterAll, beforeEach, expect, test } from "vitest";
import { FIXED } from "../../lib/category-form";
import { hashToken } from "../token";
import { createSql } from "./client";
import {
	addCategory,
	createToken,
	deleteAlias,
	deleteCategory,
	listAliases,
	listCategorySettings,
	listTokens,
	revokeToken,
	updateAlias,
	updateCategory,
} from "./settings";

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

// A query sqlc generated for the Lambdas, to check that both sides agree.
function goQuery(file: string, name: string): string {
	const go = readFileSync(
		new URL(`../../../../lambdas/internal/db/${file}.sql.go`, import.meta.url),
		"utf8",
	);
	const query = new RegExp(`const ${name} = \`([^\`]+)\``).exec(go)?.[1];
	if (!query) throw new Error(`${name} not found`);
	return query;
}

async function onlyToken(userId: string) {
	const [row, ...more] = await listTokens(app, userId);
	if (!row || more.length > 0) throw new Error("expected one token");
	return row;
}

beforeEach(async () => {
	await admin`TRUNCATE users CASCADE`;
	await admin`DELETE FROM categories WHERE description = 'test'`;
	me = await createUser("me@example.com");
	other = await createUser("other@example.com");
});
afterAll(async () => {
	await Promise.all([admin.end(), app.end()]);
});

test("create: stores the hash and never the token", async () => {
	const token = await createToken(app, me, "iPhone");
	const rows = await admin`SELECT * FROM api_tokens`;
	expect(rows).toHaveLength(1);
	expect(rows[0]).toMatchObject({
		user_id: me,
		name: "iPhone",
		scope: "ingest",
		token_hash: hashToken(token),
	});
	expect(JSON.stringify(rows)).not.toContain(token.slice(4));
});

test("ingest accepts a new token, and refuses it once revoked", async () => {
	const lookup = goQuery("ingest", "getActiveTokenByHash");
	const token = await createToken(app, me, "iPhone");
	const find = () => admin.unsafe(lookup, [hashToken(token)]);
	expect(await find()).toMatchObject([{ user_id: me }]);
	const { id } = await onlyToken(me);
	expect(await revokeToken(app, me, id)).toBe("revoked");
	expect(await find()).toHaveLength(0);
});

test("list: this user's, active ones first, then newest", async () => {
	await createToken(app, other, "Not mine");
	await admin`
		INSERT INTO api_tokens (user_id, token_hash, scope, name, created_at, revoked_at, last_used_at)
		SELECT ${me}, sha256(name::bytea), 'ingest', name, created::timestamptz, revoked::timestamptz,
			used::timestamptz
		FROM (VALUES
			('old', '2026-12-01T00:00Z', NULL, '2026-12-05T01:02Z'),
			('revoked', '2026-12-03T00:00Z', '2026-12-04T00:00Z', NULL),
			('new', '2026-12-02T00:00Z', NULL, NULL)) v (name, created, revoked, used)`;
	const rows = await listTokens(app, me);
	expect(rows.map((row) => row.name)).toEqual(["new", "old", "revoked"]);
	expect(rows[1]).toEqual({
		id: expect.any(String),
		name: "old",
		createdAt: "2026-12-01T00:00:00.000Z",
		lastUsedAt: "2026-12-05T01:02:00.000Z",
		revokedAt: null,
	});
	expect(rows[2]?.revokedAt).toBe("2026-12-04T00:00:00.000Z");
});

test("revoke: only once, and only this user's", async () => {
	await createToken(app, other, "Not mine");
	const theirs = await onlyToken(other);
	expect(await revokeToken(app, me, theirs.id)).toBe("gone");
	expect((await onlyToken(other)).revokedAt).toBeNull();

	await createToken(app, me, "Mine");
	const mine = await onlyToken(me);
	expect(await revokeToken(app, me, mine.id)).toBe("revoked");
	const { revokedAt } = await onlyToken(me);
	expect(await revokeToken(app, me, mine.id)).toBe("gone");
	expect((await onlyToken(me)).revokedAt).toBe(revokedAt);
});

// --- Remembered merchants ---

async function seedAlias(userId: string, rawName: string, merchant = "Koufu") {
	await admin`
		INSERT INTO merchant_aliases (user_id, raw_name, merchant, category, origin, updated_at)
		VALUES (${userId}, ${rawName}, ${merchant}, 'Food', 'llm', '2026-12-01T00:00:00.123456Z')`;
}

const alias = async (userId: string, rawName: string) =>
	(await listAliases(app, userId)).find((row) => row.rawName === rawName);

test("aliases: this user's, by the name shown", async () => {
	await seedAlias(me, "ZARA", "Zara");
	await seedAlias(me, "KOUFU 2");
	await seedAlias(me, "KOUFU 1");
	await seedAlias(me, "YA KUN", "apple");
	await seedAlias(other, "NOT MINE");
	expect((await listAliases(app, me)).map((row) => row.rawName)).toEqual([
		"YA KUN",
		"KOUFU 1",
		"KOUFU 2",
		"ZARA",
	]);
	expect(await alias(me, "ZARA")).toEqual({
		rawName: "ZARA",
		merchant: "Zara",
		category: "Food",
		origin: "llm",
		version: expect.stringContaining(".123456"),
	});
});

test("alias update: becomes the user's own, and only theirs changes", async () => {
	await seedAlias(me, "KOUFU");
	await seedAlias(other, "KOUFU");
	const before = await alias(me, "KOUFU");
	if (!before) throw new Error("no alias");
	const values = { merchant: "Koufu Tampines", category: "Groceries" };
	expect(await updateAlias(app, me, { ...before, ...values })).toBe("saved");
	const after = await alias(me, "KOUFU");
	expect(after).toMatchObject({ ...values, origin: "user" });
	expect(after?.version).not.toBe(before.version);
	expect(await alias(other, "KOUFU")).toMatchObject({
		merchant: "Koufu",
		origin: "llm",
	});

	// The page still holds the old version.
	expect(await updateAlias(app, me, { ...before, merchant: "Late" })).toBe(
		"changed",
	);
	expect(await deleteAlias(app, me, before)).toBe("changed");
	expect(await alias(me, "KOUFU")).toEqual(after);
});

test("alias update: a category that no longer exists changes nothing", async () => {
	await seedAlias(me, "KOUFU");
	const before = await alias(me, "KOUFU");
	if (!before) throw new Error("no alias");
	expect(await updateAlias(app, me, { ...before, category: "Gone" })).toBe(
		"missing_category",
	);
	expect(await alias(me, "KOUFU")).toEqual(before);
});

test("alias delete: once, and only this user's", async () => {
	await seedAlias(me, "KOUFU");
	await seedAlias(other, "KOUFU");
	const mine = await alias(me, "KOUFU");
	if (!mine) throw new Error("no alias");
	expect(await deleteAlias(app, me, mine)).toBe("deleted");
	expect(await deleteAlias(app, me, mine)).toBe("gone");
	expect(await updateAlias(app, me, mine)).toBe("gone");
	expect(await alias(other, "KOUFU")).toBeDefined();
});

// --- Categories. The description 'test' marks the ones to clean up. ---

const pets = { name: "Pets", type: "expense", description: "test" } as const;

const category = async (name: string) =>
	(await listCategorySettings(app)).find((row) => row.name === name);

// A payment in one category that the AI first put in another.
async function seedPayment(name: string, guess: string) {
	const [row] = await admin<{ id: string }[]>`
		INSERT INTO transactions (user_id, occurred_at, amount_cents, currency, direction, category,
			llm_category, status, updated_at)
		VALUES (${me}, now(), 100, 'SGD', 'outflow', ${name}, ${guess}, 'confirmed', '2026-12-01Z')
		RETURNING id`;
	if (!row) throw new Error("no payment");
	return row.id;
}

test("category add: once, whatever the capitals", async () => {
	expect(await addCategory(app, pets)).toBe("saved");
	expect(await addCategory(app, { ...pets, name: "PETS" })).toBe("taken");
	expect(await addCategory(app, pets)).toBe("taken");
	expect(await category("Pets")).toEqual({
		...pets,
		payments: 0,
		merchants: 0,
		guesses: 0,
	});
});

test("category counts: the AI's first picks count wherever the payment is now", async () => {
	await addCategory(app, pets);
	await seedPayment("Pets", "Pets");
	await seedPayment("Pets", "Food");
	await seedPayment("Food", "Pets");
	await seedAlias(me, "VET");
	await admin`UPDATE merchant_aliases SET category = 'Pets'`;
	expect(await category("Pets")).toMatchObject({
		payments: 2,
		merchants: 1,
		guesses: 2,
	});
});

test("category rename: everything follows, and no payment counts as edited", async () => {
	await addCategory(app, pets);
	const id = await seedPayment("Pets", "Pets");
	await seedAlias(me, "VET");
	await admin`UPDATE merchant_aliases SET category = 'Pets'`;
	const renamed = { ...pets, name: "Animals" };
	expect(await updateCategory(app, pets, renamed)).toBe("saved");
	const [row] = await admin`
		SELECT category, llm_category, updated_at FROM transactions WHERE id = ${id}`;
	expect(row).toEqual({
		category: "Animals",
		llm_category: "Animals",
		updated_at: new Date("2026-12-01Z"),
	});
	expect(await alias(me, "VET")).toMatchObject({ category: "Animals" });
	expect(await category("Pets")).toBeUndefined();
	// Only the capitals: still the same category.
	expect(await updateCategory(app, renamed, { ...pets, name: "animals" })).toBe(
		"saved",
	);
});

test("category update: refused when taken, or changed since it was loaded", async () => {
	await addCategory(app, pets);
	expect(await updateCategory(app, pets, { ...pets, name: "food" })).toBe(
		"taken",
	);
	for (const old of [
		{ ...pets, type: "income" },
		{ ...pets, description: "older" },
		{ ...pets, name: "Deleted" },
	] as const)
		expect(await updateCategory(app, old, { ...pets, name: "Animals" })).toBe(
			"changed",
		);
	expect(await category("Pets")).toMatchObject(pets);
});

test("category update: saves the type and description", async () => {
	await addCategory(app, pets);
	const value = { ...pets, type: "transfer" } as const;
	expect(await updateCategory(app, pets, value)).toBe("saved");
	expect(await category("Pets")).toMatchObject(value);
	const described = { ...value, description: "test " };
	expect(await updateCategory(app, value, described)).toBe("saved");
	expect(await category("Pets")).toMatchObject(described);
	await admin`DELETE FROM categories WHERE name = 'Pets'`;
});

test("fixed categories: only the description changes", async () => {
	for (const name of FIXED) {
		const row = await category(name);
		if (!row) throw new Error(`no ${name}`);
		const { type, description } = row;
		const original = { name, type, description };
		const other = type === "expense" ? "income" : "expense";
		for (const change of [{ name: "Other" }, { type: other }] as const)
			expect(
				await updateCategory(app, original, { ...original, ...change }),
			).toBe("fixed");
		expect(await deleteCategory(app, name)).toBe("fixed");

		const edited = { ...original, description: "Edited." };
		expect(await updateCategory(app, original, edited)).toBe("saved");
		expect(await updateCategory(app, edited, original)).toBe("saved");
	}
});

test("category delete: refused while a payment, a guess or an alias uses it", async () => {
	await addCategory(app, pets);
	const payment = await seedPayment("Pets", "Food");
	expect(await deleteCategory(app, "Pets")).toBe("in_use");
	await admin`UPDATE transactions SET category = 'Food', llm_category = 'Pets' WHERE id = ${payment}`;
	expect(await deleteCategory(app, "Pets")).toBe("in_use");
	await admin`DELETE FROM transactions WHERE id = ${payment}`;
	await seedAlias(me, "VET");
	await admin`UPDATE merchant_aliases SET category = 'Pets'`;
	expect(await deleteCategory(app, "Pets")).toBe("in_use");
	await admin`DELETE FROM merchant_aliases`;
	expect(await deleteCategory(app, "Pets")).toBe("deleted");
	expect(await deleteCategory(app, "Pets")).toBe("gone");
});

// If this fails, the prompt started or stopped naming a category: update FIXED.
test("the fixed categories are the ones enrich's prompt names", async () => {
	const prompt = readFileSync(
		new URL("../../../../lambdas/internal/llm/prompt.go", import.meta.url),
		"utf8",
	);
	const rules = /systemTemplate = `([^`]+)`/.exec(prompt)?.[1] ?? "";
	const named = (await listCategorySettings(app))
		.map((row) => row.name)
		.filter((name) => new RegExp(`\\b${name}\\b`).test(rules));
	expect(named.sort()).toEqual([...FIXED].sort());
});
