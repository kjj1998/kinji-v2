import { afterAll, beforeAll, beforeEach, expect, test } from "vitest";
import type { TransactionForm } from "../lib/transaction-form";
import { createSql } from "./db/client";
import { createFromForm, loadPage, saveFromForm } from "./transactions-logic";

const admin = createSql(process.env.TEST_ADMIN_URL ?? "");
const app = createSql(process.env.TEST_APP_URL ?? "");
const id = "0190a000-0000-7000-8000-000000000001";
const now = new Date("2026-12-23T04:00:00Z");
let me: string;

const form: TransactionForm = {
	merchant: "Ya Kun",
	category: "Food",
	amount: "12.30",
	direction: "outflow",
	occurredAt: "2026-11-22T10:42",
	notes: "",
};
const noFilter = { month: null, category: undefined, merchant: undefined };

beforeAll(() => {
	if (!process.env.TEST_APP_URL) throw new Error("run npm run test:db");
});
beforeEach(async () => {
	await admin`TRUNCATE users CASCADE`;
	const [user] = await admin<{ id: string }[]>`
		INSERT INTO users (name, email) VALUES ('Test', 'me@example.com') RETURNING id`;
	me = user?.id ?? "";
});
afterAll(async () => {
	await Promise.all([admin.end(), app.end()]);
});

test("the page defaults to the current month and offers the others", async () => {
	expect(await createFromForm(app, me, { id, form })).toEqual({
		result: "saved",
	});
	const page = await loadPage(app, me, noFilter, now);
	expect(page.month).toBe("2026-12");
	expect(page.months).toEqual(["2026-12", "2026-11"]);
	expect(page.rows).toEqual([]);
	expect(page.categories.length).toBeGreaterThan(10);

	const november = await loadPage(
		app,
		me,
		{ ...noFilter, month: "2026-11" },
		now,
	);
	expect(november.rows.map((t) => t.merchant)).toEqual(["Ya Kun"]);
});

test("a form edit saves; a bad form is refused before the database", async () => {
	await createFromForm(app, me, { id, form });
	const { rows } = await loadPage(
		app,
		me,
		{ ...noFilter, month: "2026-11" },
		now,
	);
	const key = { id, version: rows[0]?.version ?? "", remember: false };
	expect(
		await saveFromForm(app, me, { ...key, form: { ...form, amount: "0" } }),
	).toEqual({
		result: "invalid",
		errors: { amount: "Enter an amount above 0, like 12.30" },
	});
	expect(
		await saveFromForm(app, me, { ...key, form: { ...form, amount: "5" } }),
	).toEqual({ result: "saved" });
	expect(
		await saveFromForm(app, me, { ...key, form: { ...form, amount: "6" } }),
	).toEqual({ result: "changed" });
});

test("a category that no longer exists is a field error, not a crash", async () => {
	await createFromForm(app, me, { id, form });
	const { rows } = await loadPage(
		app,
		me,
		{ ...noFilter, month: "2026-11" },
		now,
	);
	const gone = { ...form, category: "Deleted" };
	const refused = {
		result: "invalid",
		errors: { category: "Pick a category" },
	};
	expect(
		await saveFromForm(app, me, {
			id,
			version: rows[0]?.version ?? "",
			form: gone,
			remember: true,
		}),
	).toEqual(refused);
	expect(
		await createFromForm(app, me, {
			id: "0190a000-0000-7000-8000-000000000002",
			form: gone,
		}),
	).toEqual(refused);
});
