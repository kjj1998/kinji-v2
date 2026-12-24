import { readFileSync } from "node:fs";
import { afterAll, beforeEach, expect, test } from "vitest";
import { monthRange } from "../../lib/sgt";
import { loadDashboard } from "../dashboard-logic";
import { createSql } from "./client";
import { listDashboardRows } from "./dashboard";

function requiredUrl(name: string): string {
	const url = process.env[name];
	if (!url) throw new Error(`${name} is not set: run npm run test:db`);
	return url;
}

// admin seeds and inspects; app has only the app role's grants.
const admin = createSql(requiredUrl("TEST_ADMIN_URL"));
const app = createSql(requiredUrl("TEST_APP_URL"));
const now = new Date("2026-12-20T04:00:00Z");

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
		occurred_at: "2026-12-05T02:00:00Z",
		merchant_raw: "YA KUN KAYA",
		merchant: "Ya Kun",
		amount_cents: 560,
		direction: "outflow",
		category: "Food",
		status: "provisional",
		...changes,
	};
	const [txn] = await admin<{ id: string }[]>`
		INSERT INTO transactions ${admin(row)} RETURNING id`;
	if (!txn) throw new Error("no transaction");
	return txn.id;
}

beforeEach(async () => {
	await admin`TRUNCATE users CASCADE`;
	me = await createUser("me@example.com");
	other = await createUser("other@example.com");
});
afterAll(async () => {
	await Promise.all([admin.end(), app.end()]);
});

const { start, end } = monthRange("2026-12");

test("rows: this user's, from start up to but not including end", async () => {
	const first = await seed({ occurred_at: "2026-11-30T16:00:00Z" });
	const last = await seed({ occurred_at: "2026-12-31T15:59:59Z" });
	await seed({ occurred_at: "2026-11-30T15:59:59Z" });
	await seed({ occurred_at: "2026-12-31T16:00:00Z" });
	await seed({ user_id: other });
	const rows = await listDashboardRows(app, me, start, end);
	expect(rows.map((row) => row.id).sort()).toEqual([first, last].sort());
});

test("rows: what the dashboard needs, with the category's type", async () => {
	const id = await seed({ status: "needs_review" });
	expect(await listDashboardRows(app, me, start, end)).toEqual([
		{
			id,
			occurredAt: new Date("2026-12-05T02:00:00Z"),
			merchant: "Ya Kun",
			merchantRaw: "YA KUN KAYA",
			amountCents: 560,
			currency: "SGD",
			direction: "outflow",
			category: "Food",
			type: "expense",
			status: "needs_review",
		},
	]);
});

test("rows: newest first, ties as on the Transactions page", async () => {
	const ids = [];
	for (let i = 0; i < 6; i++) ids.push(await seed());
	const rows = await listDashboardRows(app, me, start, end);
	expect(rows.map((row) => row.id)).toEqual(ids.sort().reverse());
});

test("rows: without a category there is no type", async () => {
	await seed({ category: null });
	const [row] = await listDashboardRows(app, me, start, end);
	expect(row).toMatchObject({ category: null, type: null });
});

test("page: the current month unless told otherwise, and always in the picker", async () => {
	await seed({ occurred_at: "2026-11-05T02:00:00Z" });
	const page = await loadDashboard(app, me, null, now);
	expect(page.month).toBe("2026-12");
	expect(page.months).toEqual(["2026-12", "2026-11"]);
	expect(page.headline.before).toBe(
		"You haven't spent anything in December yet.",
	);
	expect(page.comparedWith).toBe("vs 1–20 Nov");
	expect(page.comparison).toBe("$6 less than by 20 November. No income yet.");

	const november = await loadDashboard(app, me, "2026-11", now);
	expect(november.now.spent).toBe(560);
	expect(november.comparedWith).toBe("vs October");
	expect((await loadDashboard(app, me, "2026-10", now)).months).toContain(
		"2026-10",
	);
});

test("page: the trend reaches back six months and no further", async () => {
	await seed({ occurred_at: "2026-06-30T16:00:00Z", amount_cents: 700 });
	await seed({ occurred_at: "2026-06-30T15:59:59Z", amount_cents: 9000 });
	const { trend } = await loadDashboard(app, me, "2026-12", now);
	expect(trend[0]).toEqual({ month: "2026-07", cents: 700 });
});

// /spend in Telegram and this page must show the same total, so this runs the bot's own SQL.
test("total spent is the bot's", async () => {
	const go = readFileSync(
		new URL("../../../../lambdas/internal/db/review.sql.go", import.meta.url),
		"utf8",
	);
	const query = /const spendingTotal = `([^`]+)`/.exec(go)?.[1];
	if (!query) throw new Error("spendingTotal not found");

	for (const changes of [
		{},
		{ amount_cents: 200, direction: "inflow" },
		{ amount_cents: 5000, category: "Shopping", status: "needs_review" },
		{ amount_cents: 300, category: "Health", status: "confirmed" },
		{ amount_cents: 9000, category: "Transfer" },
		{ amount_cents: 9000, category: "Credit", direction: "inflow" },
		{ amount_cents: 9000, category: "Income", direction: "inflow" },
		{ amount_cents: 9000, category: null, status: "needs_review" },
		{ amount_cents: 9000, currency: "USD" },
		{ amount_cents: 11, occurred_at: "2026-11-30T16:00:00Z" },
		{ amount_cents: 22, occurred_at: "2026-12-31T15:59:59Z" },
		{ amount_cents: 9000, occurred_at: "2026-11-30T15:59:59Z" },
		{ amount_cents: 9000, occurred_at: "2026-12-31T16:00:00Z" },
		{ amount_cents: 9000, user_id: other },
	])
		await seed(changes);

	const rows = await admin.unsafe(query, [me, start, end, null, null]);
	const page = await loadDashboard(app, me, "2026-12", now);
	const bySpending = (currency: string) => {
		const row = rows.find((r) => r.currency === currency);
		return {
			cents: Number(row?.total_cents),
			payments: Number(row?.txn_count),
		};
	};
	expect(bySpending("SGD")).toEqual({ cents: 5693, payments: 6 });
	expect(page.now).toMatchObject({ spent: 5693, payments: 6 });
	expect(page.otherCurrencies).toMatchObject([
		{ currency: "USD", ...bySpending("USD") },
	]);
});
