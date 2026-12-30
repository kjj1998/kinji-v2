import { expect, test } from "vitest";
import { buildDashboard, type DashboardRow } from "./dashboard";

const now = new Date("2026-12-20T04:00:00Z"); // 20 Dec, 12:00 SGT
const TYPES: Record<string, DashboardRow["type"]> = {
	Income: "income",
	Credit: "credit",
	Transfer: "transfer",
};
let nextId = 0;

// A payment at an SGT time, e.g. pay("2026-12-20T10:42", 560, "Food").
function pay(
	at: string,
	amountCents: number,
	category: string | null,
	changes: Partial<DashboardRow> = {},
): DashboardRow {
	return {
		id: String(nextId++),
		occurredAt: new Date(`${at}:00+08:00`),
		merchant: "Shop",
		merchantRaw: null,
		amountCents,
		currency: "SGD",
		direction: "outflow",
		category,
		type: category === null ? null : (TYPES[category] ?? "expense"),
		status: "provisional",
		...changes,
	};
}
const inflow = { direction: "inflow" } as const;

test("totals follow each category's type", () => {
	const d = buildDashboard(
		[
			pay("2026-12-05T10:00", 5000, "Food"),
			pay("2026-12-06T10:00", 1500, "Food", inflow),
			pay("2026-12-07T10:00", 520000, "Income", inflow),
			pay("2026-12-08T10:00", 300, "Credit", inflow),
			pay("2026-12-09T10:00", 9999, "Transfer"),
			pay("2026-12-10T10:00", 700, null),
			pay("2026-12-11T10:00", 800, "Food", { currency: "USD" }),
		],
		"2026-12",
		now,
	);
	expect(d.now).toEqual({
		spent: 3500,
		income: 520000,
		saved: 516800,
		payments: 2,
	});
	expect(d.uncategorized).toBe(1);
	expect(d.otherCurrencies).toEqual([
		{
			currency: "USD",
			cents: 800,
			payments: 1,
			mainCategory: "Food",
			categories: 1,
		},
	]);
	expect(d.isCurrent).toBe(true);
});

test("other currencies: spending in each, most payments first", () => {
	const at = "2026-12-05T10:00";
	const myr = { currency: "MYR" };
	const usd = { currency: "USD" };
	const d = buildDashboard(
		[
			pay(at, 3450, "Subscriptions", usd),
			pay(at, 800, "Shopping", usd),
			pay(at, 5000, "Food", myr),
			pay(at, 1000, "Food", { ...myr, ...inflow }),
			pay(at, 2000, "Transport", myr),
			pay(at, 9000, "Transfer", myr),
			pay(at, 9000, null, myr),
			pay(at, 9000, "Income", { currency: "EUR", ...inflow }),
			pay("2026-11-05T10:00", 100, "Food", { currency: "THB" }),
			pay(at, 700, "Food", { currency: "AUD" }),
			pay(at, 700, "Food", { currency: "AUD", ...inflow }),
		],
		"2026-12",
		now,
	);
	expect(d.otherCurrencies).toEqual([
		{
			currency: "MYR",
			cents: 6000,
			payments: 3,
			mainCategory: "Food",
			categories: 2,
		},
		{
			currency: "AUD",
			cents: 0,
			payments: 2,
			mainCategory: null,
			categories: 1,
		},
		{
			currency: "USD",
			cents: 4250,
			payments: 2,
			mainCategory: "Subscriptions",
			categories: 2,
		},
	]);
	expect(d.now.spent).toBe(0);
	expect(d.uncategorized).toBe(1);
});

test("a payment waiting for review counts once it has a category", () => {
	const row = pay("2026-12-05T10:00", 900, "Food", { status: "needs_review" });
	expect(buildDashboard([row], "2026-12", now).now.spent).toBe(900);
});

test("months turn over at midnight in Singapore", () => {
	const last = { occurredAt: new Date("2026-11-30T15:59:59Z") };
	const first = { occurredAt: new Date("2026-11-30T16:00:00Z") };
	const rows = [
		pay("2026-11-30T23:59", 100, "Food", last),
		pay("2026-12-01T00:00", 200, "Food", first),
	];
	expect(buildDashboard(rows, "2026-12", now).now.spent).toBe(200);
	expect(buildDashboard(rows, "2026-11", now).now.spent).toBe(100);
});

test("the current month is compared with the same days, a past one with all of the month before", () => {
	const rows = [
		pay("2026-11-20T23:59", 100, "Food"),
		pay("2026-11-21T00:00", 1000, "Food"),
		pay("2026-10-31T10:00", 7, "Food"),
	];
	expect(buildDashboard(rows, "2026-12", now).before.spent).toBe(100);
	const november = buildDashboard(rows, "2026-11", now);
	expect(november.before.spent).toBe(7);
	expect(november.isCurrent).toBe(false);
});

test("categories: the top 5 by net spending, ties by name", () => {
	const at = "2026-12-05T10:00";
	const d = buildDashboard(
		[
			pay(at, 100, "Utilities"),
			pay(at, 600, "Food"),
			pay(at, 300, "Travel"),
			pay(at, 300, "Health"),
			pay(at, 900, "Shopping"),
			pay(at, 400, "Shopping", inflow),
			pay(at, 200, "Transport"),
			pay(at, 50, "Taxes"),
			pay(at, 50, "Taxes", inflow),
			pay(at, 9000, "Insurance", inflow),
			pay(at, 9000, "Transfer"),
		],
		"2026-12",
		now,
	);
	expect(d.categories).toEqual([
		{ name: "Food", cents: 600 },
		{ name: "Shopping", cents: 500 },
		{ name: "Health", cents: 300 },
		{ name: "Travel", cents: 300 },
		{ name: "Transport", cents: 200 },
	]);
});

test("changes: the 3 largest, either way", () => {
	const dec = "2026-12-05T10:00";
	const nov = "2026-11-05T10:00";
	const d = buildDashboard(
		[
			pay(dec, 26490, "Shopping"),
			pay(nov, 16870, "Shopping"),
			pay(dec, 41230, "Food"),
			pay(nov, 47370, "Food"),
			pay(dec, 6870, "Health"),
			pay(dec, 500, "Transport"),
			pay(nov, 500, "Transport"),
			pay(dec, 200, "Taxes"),
			pay("2026-11-21T10:00", 99999, "Food"),
		],
		"2026-12",
		now,
	);
	expect(d.changes).toEqual([
		{ name: "Shopping", cents: 26490, beforeCents: 16870 },
		{ name: "Health", cents: 6870, beforeCents: 0 },
		{ name: "Food", cents: 41230, beforeCents: 47370 },
	]);
});

test("changes: a category with spending only before", () =>
	expect(
		buildDashboard([pay("2026-11-05T10:00", 800, "Travel")], "2026-12", now)
			.changes,
	).toEqual([{ name: "Travel", cents: 0, beforeCents: 800 }]));

test("trend: six whole months, empty ones included", () => {
	const d = buildDashboard(
		[
			pay("2026-12-05T10:00", 500, "Food"),
			pay("2026-11-29T10:00", 400, "Food"),
			pay("2026-07-01T00:00", 100, "Food"),
			pay("2026-06-30T23:59", 9999, "Food"),
		],
		"2026-12",
		now,
	);
	expect(d.trend).toEqual([
		{ month: "2026-07", cents: 100 },
		{ month: "2026-08", cents: 0 },
		{ month: "2026-09", cents: 0 },
		{ month: "2026-10", cents: 0 },
		{ month: "2026-11", cents: 400 },
		{ month: "2026-12", cents: 500 },
	]);
});

test("merchants: by the name shown, refunds subtracted", () => {
	const at = "2026-12-05T10:00";
	const d = buildDashboard(
		[
			pay(at, 500, "Food", { merchant: "Grab" }),
			pay(at, 700, "Transport", { merchant: "Grab" }),
			pay(at, 200, "Food", { ...inflow, merchant: "Grab" }),
			pay(at, 300, "Food", { merchant: " ", merchantRaw: "KOUFU PTE" }),
			pay(at, 9000, "Food", { merchant: null }),
			pay(at, 9000, "Transfer", { merchant: "Bank" }),
			pay(at, 100, "Food", { ...inflow, merchant: "Refunder" }),
		],
		"2026-12",
		now,
	);
	expect(d.merchants).toEqual([
		{ name: "Grab", cents: 1000 },
		{ name: "KOUFU PTE", cents: 300 },
	]);
});

test("week: marks by time of day, totals of money out", () => {
	const d = buildDashboard(
		[
			pay("2026-12-20T10:42", 560, "Food", { merchant: "Ya Kun" }),
			pay("2026-12-20T09:00", 400, null, { status: "needs_review" }),
			pay("2026-12-20T11:00", 1800, "Food", inflow),
			pay("2026-12-20T11:30", 9999, "Transfer"),
			pay("2026-12-20T11:40", 800, "Food", { currency: "USD" }),
			pay("2026-12-13T23:59", 7777, "Food"),
			pay("2026-12-21T09:00", 7777, "Food"),
		],
		"2026-12",
		now,
	);
	expect(d.week.map((day) => day.day)).toEqual([
		"2026-12-14",
		"2026-12-15",
		"2026-12-16",
		"2026-12-17",
		"2026-12-18",
		"2026-12-19",
		"2026-12-20",
	]);
	expect(d.week[6]).toEqual({
		day: "2026-12-20",
		cents: 960,
		marks: [
			{
				minute: 540,
				cents: 400,
				kind: "review",
				inflow: false,
				time: "09:00",
				name: "Shop",
				amount: "$4.00",
				label: "09:00 Shop $4.00, needs review",
			},
			{
				minute: 642,
				cents: 560,
				kind: "spent",
				inflow: false,
				time: "10:42",
				name: "Ya Kun",
				amount: "$5.60",
				label: "10:42 Ya Kun $5.60",
			},
			{
				minute: 660,
				cents: 1800,
				kind: "in",
				inflow: true,
				time: "11:00",
				name: "Shop",
				amount: "+$18.00",
				label: "11:00 Shop +$18.00",
			},
		],
	});
	expect(d.week[0]).toEqual({ day: "2026-12-14", cents: 0, marks: [] });
});

test("week: early in a month it reaches back; a past month ends on its last day", () => {
	const third = new Date("2026-12-03T04:00:00Z");
	const days = (month: string, at: Date) =>
		buildDashboard([], month, at).week.map((day) => day.day);
	expect(days("2026-12", third)[0]).toBe("2026-11-27");
	expect(days("2026-12", third)[6]).toBe("2026-12-03");
	expect(days("2026-11", now)[0]).toBe("2026-11-24");
	expect(days("2026-11", now)[6]).toBe("2026-11-30");
});

test("recent: the 5 newest, any kind", () => {
	const d = buildDashboard(
		[
			pay("2026-12-01T09:00", 1, "Food"),
			pay("2026-12-17T09:00", 100, "Transfer"),
			pay("2026-12-18T09:00", 800, "Food", { currency: "USD" }),
			pay("2026-12-19T18:36", 1800, "Food", inflow),
			pay("2026-12-20T10:42", 560, "Food", { merchant: "Ya Kun" }),
			pay("2026-12-20T09:15", 3500, null, { merchant: null }),
		],
		"2026-12",
		now,
	);
	expect(d.recent.map(({ id: _id, ...shown }) => shown)).toEqual([
		{
			name: "Ya Kun",
			when: "Today 10:42",
			category: "Food",
			amount: "$5.60",
			inflow: false,
		},
		{
			name: null,
			when: "Today 09:15",
			category: null,
			amount: "$35.00",
			inflow: false,
		},
		{
			name: "Shop",
			when: "Yesterday 18:36",
			category: "Food",
			amount: "+$18.00",
			inflow: true,
		},
		{
			name: "Shop",
			when: "Fri 18 Dec, 09:00",
			category: "Food",
			amount: "USD 8.00",
			inflow: false,
		},
		{
			name: "Shop",
			when: "Thu 17 Dec, 09:00",
			category: "Transfer",
			amount: "$1.00",
			inflow: false,
		},
	]);
});

test("an empty month is zeros and empty lists", () => {
	const d = buildDashboard([], "2026-10", now);
	const zero = { spent: 0, income: 0, saved: 0, payments: 0 };
	expect(d).toMatchObject({
		now: zero,
		before: zero,
		categories: [],
		changes: [],
		merchants: [],
		otherCurrencies: [],
		recent: [],
	});
	expect(d.trend).toHaveLength(6);
	expect(d.week).toHaveLength(7);
	expect(JSON.stringify(d)).not.toMatch(/null|NaN/);
});

// Everything here must stay out of every SGD spending figure.
test("other currencies, income, transfers and other months stay out of spending", () => {
	const noise = (month: string) => {
		const at = `${month}-05T10:00`;
		return [
			pay(at, 90000, "Food", { currency: "USD", merchant: "Foreign" }),
			pay(at, 80000, "Travel", { currency: "USD", merchant: "Foreign" }),
			pay(at, 70000, "Income", { ...inflow, merchant: "Employer" }),
			pay(at, 60000, "Transfer", { merchant: "Bank" }),
		];
	};
	const d = buildDashboard(
		[
			pay("2026-12-05T10:00", 500, "Food"),
			pay("2026-11-05T10:00", 300, "Food"),
			pay("2026-11-06T10:00", 100, "Health"),
			pay("2026-12-06T10:00", 100, "Health"),
			...noise("2026-12"),
			...noise("2026-11"),
		],
		"2026-12",
		now,
	);
	expect(d.now.spent).toBe(600);
	expect(d.before.spent).toBe(400);
	expect(d.categories).toEqual([
		{ name: "Food", cents: 500 },
		{ name: "Health", cents: 100 },
	]);
	expect(d.changes).toEqual([{ name: "Food", cents: 500, beforeCents: 300 }]);
	expect(d.merchants).toEqual([{ name: "Shop", cents: 600 }]);
	expect(d.trend.slice(-2).map((m) => m.cents)).toEqual([400, 600]);
	expect(d.recent).toHaveLength(5);
	expect(d.recent.every((r) => r.when.includes("Dec"))).toBe(true);
});

test("income or credit paid back is subtracted", () => {
	const d = buildDashboard(
		[
			pay("2026-12-05T10:00", 1000, "Income", inflow),
			pay("2026-12-05T10:00", 300, "Income"),
			pay("2026-12-05T10:00", 50, "Credit"),
		],
		"2026-12",
		now,
	);
	expect(d.now).toMatchObject({ income: 700, saved: 650 });
});

test("week: days are Singapore's, and only needs_review waits for review", () => {
	const d = buildDashboard(
		[pay("2026-12-19T02:00", 100, "Food", { status: "flagged" })],
		"2026-12",
		now,
	);
	expect(d.week[5]).toMatchObject({
		day: "2026-12-19",
		marks: [{ minute: 120, kind: "spent" }],
	});
});

test("counts the uncategorized payments that Review doesn't list", () => {
	const d = buildDashboard(
		[
			pay("2026-12-05T10:00", 1, null, { status: "needs_review" }),
			pay("2026-12-05T10:00", 1, null),
		],
		"2026-12",
		now,
	);
	expect(d.uncategorized).toBe(2);
	expect(d.uncategorizedReviewed).toBe(1);
});

test("the month's name has its year when that isn't this one", () => {
	expect(buildDashboard([], "2026-10", now).name).toBe("October");
	expect(buildDashboard([], "2025-12", now).name).toBe("December 2025");
});
