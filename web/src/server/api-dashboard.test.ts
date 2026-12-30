import { expect, test } from "vitest";
import { buildDashboard, type DashboardRow } from "../lib/dashboard";
import { comparedWith, comparison, headline } from "../lib/dashboard-text";
import { toApiDashboard } from "./api-dashboard";

const now = new Date("2026-12-20T04:00:00Z");
let count = 0;

function pay(
	at: string,
	amountCents: number,
	category: string | null = "Food",
	changes: Partial<DashboardRow> = {},
): DashboardRow {
	return {
		id: String(count++),
		occurredAt: new Date(`${at}:00+08:00`),
		merchant: "Shop",
		merchantRaw: null,
		amountCents,
		currency: "SGD",
		direction: "outflow",
		category,
		type:
			category === null ? null : category === "Salary" ? "income" : "expense",
		status: "confirmed",
		...changes,
	};
}
const salary = (at: string, cents: number) =>
	pay(at, cents, "Salary", { direction: "inflow" });

function dashboard(rows: DashboardRow[], month = "2026-12") {
	const d = buildDashboard(rows, month, now);
	return toApiDashboard({
		...d,
		months: ["2026-12", "2026-11"],
		headline: headline(d),
		comparison: comparison(d, now),
		comparedWith: comparedWith(month, now),
	});
}

test("a month with everything", () => {
	const d = dashboard([
		salary("2026-12-01T09:00", 520000),
		salary("2026-11-01T09:00", 520000),
		pay("2026-12-16T19:10", 128430),
		pay("2026-12-20T08:05", 760, null, { status: "needs_review" }),
		pay("2026-12-18T08:05", 14850, "Food", { currency: "MYR" }),
		pay("2026-11-05T08:00", 100000),
		pay("2026-11-06T08:00", 5000, "Travel"),
	]);
	expect(d).toMatchObject({
		month: "2026-12",
		months: ["2026-12", "2026-11"],
		isCurrent: true,
		headline: { amount: "$1,284.30" },
		comparedWith: "vs 1–20 Nov",
		uncategorized: { count: 1, allInReview: true },
		figures: [
			{ label: "Income", value: "$5,200", badge: null },
			{ label: "Saved", value: "$3,916", badge: { text: "↓ 6%", tone: "bad" } },
			{ label: "Savings rate", value: "75.3%", badge: null },
		],
		categories: [{ name: "Food", cents: 128430, amount: "$1,284.30" }],
		changes: [
			{
				name: "Food",
				note: "$1,284.30, up from $1,000.00",
				amount: "+$284.30",
				tone: "bad",
			},
			{
				name: "Travel",
				note: "$0.00, down from $50.00",
				amount: "-$50.00",
				tone: "good",
			},
		],
		otherCurrencies: [
			{ currency: "MYR", note: "1 payment, Food", amount: "MYR 148.50" },
		],
	});
	expect(d.trend).toHaveLength(6);
	expect(d.trend[5]).toEqual({
		month: "2026-12",
		cents: 128430,
		amount: "$1,284",
	});
	expect(d.week).toMatchObject({
		title: "This week",
		range: "14–20 Dec",
		total: "$1,291.90",
	});
	expect(d.week?.days.map((day) => day.weekday).join()).toBe(
		"Mon,Tue,Wed,Thu,Fri,Sat,Sun",
	);
	expect(d.week?.days[6]).toEqual({
		day: "2026-12-20",
		weekday: "Sun",
		cents: 760,
		amount: "$8",
		label: "Sun 20 Dec, 1 payment, $7.60 out, 1 needs review",
		payments: [
			{
				time: "08:05",
				name: "Shop",
				amount: "$7.60",
				inflow: false,
				needsReview: true,
			},
		],
	});
});

test("a category with nothing before has no tone", () => {
	const [change] = dashboard([pay("2026-12-16T19:10", 1000)]).changes;
	expect(change).toEqual({
		name: "Food",
		note: "$0.00 in 1–20 Nov",
		amount: "$10.00",
		tone: null,
	});
});

test("a week in two months", () => {
	const d = dashboard([pay("2026-10-31T10:00", 100)], "2026-10");
	expect(d.week).toMatchObject({
		title: "Last 7 days of October",
		range: "25–31 Oct",
	});
	const early = new Date("2026-12-03T04:00:00Z");
	const page = buildDashboard([pay("2026-12-01T10:00", 100)], "2026-12", early);
	expect(
		toApiDashboard({
			...page,
			months: [],
			headline: headline(page),
			comparison: "",
			comparedWith: "",
		}).week?.range,
	).toBe("27 Nov – 3 Dec");
});

test("nothing spent this month: no figures, categories or changes", () => {
	const d = dashboard([pay("2026-11-05T08:00", 1000)]);
	expect(d.figures).toEqual([]);
	expect(d.categories).toEqual([]);
	expect(d.changes).toEqual([]);
	expect(d.week).toBeNull();
	expect(d.trend).toHaveLength(6);
});

test("no payments at all: only the sentences", () => {
	const d = dashboard([]);
	expect(d.trend).toEqual([]);
	expect(d.week).toBeNull();
	expect(d.headline.before).toBe("You haven't spent anything in December yet.");
});

test("income alone still has figures", () => {
	expect(dashboard([salary("2026-12-01T09:00", 5000)]).figures).toHaveLength(3);
});

test("refunds larger than spending", () => {
	const d = dashboard([
		pay("2026-12-16T19:10", 1000, "Food", { direction: "inflow" }),
	]);
	expect(d.categories).toEqual([]);
	expect(d.trend).toEqual([]);
	expect(d.figures[1]?.value).toBe("$10");
});
