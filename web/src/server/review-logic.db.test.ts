import { afterAll, beforeAll, beforeEach, expect, test } from "vitest";
import { createSql } from "./db/client";
import { loadReview, recategorize } from "./review-logic";

const admin = createSql(process.env.TEST_ADMIN_URL ?? "");
const app = createSql(process.env.TEST_APP_URL ?? "");
let me: string;

beforeAll(() => {
	if (!process.env.TEST_APP_URL) throw new Error("run npm run test:db");
});
beforeEach(async () => {
	await admin`TRUNCATE users CASCADE`;
	const [user] = await admin<{ id: string }[]>`
		INSERT INTO users (name, email) VALUES ('Test', 'me@example.com') RETURNING id`;
	me = user?.id ?? "";
	await admin`
		INSERT INTO transactions (user_id, occurred_at, merchant_raw, amount_cents, direction, status)
		VALUES (${me}, now(), 'YA KUN', 560, 'outflow', 'needs_review')`;
});
afterAll(async () => {
	await Promise.all([admin.end(), app.end()]);
});

async function onlyRow() {
	const { rows } = await loadReview(app, me);
	const [row] = rows;
	if (!row || rows.length > 1) throw new Error("expected one row");
	return row;
}

test("the page has the payments and the categories to pick from", async () => {
	const page = await loadReview(app, me);
	expect(page.rows.map((t) => t.merchantRaw)).toEqual(["YA KUN"]);
	expect(page.categories.map((c) => c.name)).toContain("Food");
});

test("a picked category is saved and the payment leaves the list", async () => {
	const { id, version } = await onlyRow();
	const input = { id, version, category: "Food", remember: false };
	expect(await recategorize(app, me, input)).toEqual({ result: "saved" });
	expect((await loadReview(app, me)).rows).toEqual([]);
});

test("a category deleted meanwhile is refused and nothing changes", async () => {
	const before = await onlyRow();
	const { id, version } = before;
	const input = { id, version, category: "No such", remember: true };
	expect(await recategorize(app, me, input)).toEqual({ result: "invalid" });
	expect(await onlyRow()).toEqual(before);
});
