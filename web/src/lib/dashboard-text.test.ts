import { expect, test } from "vitest";
import { buildDashboard, type Dashboard, type Totals } from "./dashboard";
import {
	change,
	changeNote,
	comparedWith,
	comparison,
	currencyNote,
	dayText,
	headline,
	noSpending,
	savingsRate,
} from "./dashboard-text";

const now = new Date("2026-12-20T04:00:00Z");
const zero: Totals = { spent: 0, income: 0, saved: 0, payments: 0 };

function dashboard(
	month: string,
	current: Partial<Totals>,
	before: Partial<Totals> = {},
): Dashboard {
	return {
		...buildDashboard([], month, now),
		now: { ...zero, ...current },
		before: { ...zero, ...before },
	};
}

test.each([
	[
		"2026-12",
		{ spent: 127240, payments: 96 },
		"You've spent $1,272.40 in December, across 96 payments.",
	],
	[
		"2026-12",
		{ spent: 560, payments: 1 },
		"You've spent $5.60 in December, across 1 payment.",
	],
	[
		"2026-11",
		{ spent: 183000, payments: 80 },
		"You spent $1,830.00 in November, across 80 payments.",
	],
	[
		"2025-12",
		{ spent: 100, payments: 2 },
		"You spent $1.00 in December 2025, across 2 payments.",
	],
	["2026-12", {}, "You haven't spent anything in December yet."],
	["2026-10", {}, "You didn't spend anything in October."],
	[
		"2026-12",
		{ spent: -2000, payments: 2 },
		"You got back $20.00 more than you spent in December.",
	],
])("headline for %s %j", (month, totals, text) => {
	const h = headline(dashboard(month, totals), now);
	expect(h.before + (h.amount ?? "") + h.after).toBe(text);
});

test("the amount is separate, to set in bold", () =>
	expect(
		headline(dashboard("2026-12", { spent: 560, payments: 1 }), now).amount,
	).toBe("$5.60"));

const spent = (cents: number, income = 0) => ({
	spent: cents,
	income,
	payments: 5,
});

test.each([
	[
		"2026-12",
		spent(127240, 520000),
		spent(183000),
		"$558 less than by 20 November. Income so far is $5,200.00.",
	],
	[
		"2026-11",
		spent(183000, 520000),
		spent(127240),
		"$558 more than in October. Income was $5,200.00.",
	],
	[
		"2026-12",
		spent(10050),
		spent(10000),
		"About the same as by 20 November. No income yet.",
	],
	[
		"2026-11",
		spent(10000),
		spent(10000),
		"About the same as in October. No income.",
	],
	["2026-12", spent(10000), {}, "No income yet."],
])("comparison for %s %#", (month, current, before, text) =>
	expect(comparison(dashboard(month, current, before), now)).toBe(text));

test.each([
	[127240, 183000, "down", { text: "↓ 30%", tone: "good" }],
	[120, 100, "down", { text: "↑ 20%", tone: "bad" }],
	[120, 100, "up", { text: "↑ 20%", tone: "good" }],
	[80, 100, "up", { text: "↓ 20%", tone: "bad" }],
	[1001, 1000, "up", { text: "0%", tone: "same" }],
	[999, 1000, "down", { text: "0%", tone: "same" }],
	[100, 0, "up", null],
	[100, -50, "up", null],
	[-2000, 100, "down", null],
	[5000, 100, "down", { text: "↑ over 999%", tone: "bad" }],
] as const)("change(%i, %i, good when %s)", (after, before, goodWhen, badge) =>
	expect(change(after, before, goodWhen)).toEqual(badge));

test.each([
	[394000, 520000, "75.8%"],
	[-6000, 50000, "-12.0%"],
	[-1, 520000, "0.0%"],
	[100, 0, "–"],
	[-100, -5, "–"],
])("savings rate: %i of %i is %s", (saved, income, text) =>
	expect(savingsRate({ ...zero, saved, income })).toBe(text));

test.each([
	["2026-12", "2026-12-20T04:00Z", "vs 1–20 Nov"],
	["2026-12", "2026-12-01T04:00Z", "vs 1 Nov"],
	["2026-03", "2026-03-31T04:00Z", "vs February"],
	["2026-01", "2026-12-20T04:00Z", "vs December"],
])("comparedWith(%s) at %s = %s", (month, at, text) =>
	expect(comparedWith(month, new Date(at))).toBe(text));

test.each([
	[26490, 16870, "$264.90, up from $168.70"],
	[41230, 47370, "$412.30, down from $473.70"],
	[0, 800, "$0.00, down from $8.00"],
	[6870, 0, "None in 1–20 Nov"],
])("changeNote(%i, %i) = %s", (cents, beforeCents, text) =>
	expect(changeNote({ name: "Food", cents, beforeCents }, "vs 1–20 Nov")).toBe(
		text,
	));

test.each([
	[5, "Food", 2, "5 payments, mostly Food"],
	[3, "Food", 1, "3 payments, all Food"],
	[1, "Food", 1, "1 payment, Food"],
	[2, null, 1, "2 payments"],
])("currencyNote: %i, %s, %i", (payments, mainCategory, categories, text) =>
	expect(
		currencyNote({
			currency: "MYR",
			cents: 1,
			payments,
			mainCategory,
			categories,
		}),
	).toBe(text));

test("dayText is a day of the week panel in words", () => {
	const mark = { minute: 0, cents: 1, kind: "spent", label: "" } as const;
	const day = "2026-12-16";
	expect(dayText({ day, cents: 9000, marks: [mark, mark] })).toBe(
		"Wed 16 Dec, 2 payments, $90.00",
	);
	expect(dayText({ day, cents: 100, marks: [mark] })).toBe(
		"Wed 16 Dec, 1 payment, $1.00",
	);
	expect(dayText({ day, cents: 0, marks: [] })).toBe("Wed 16 Dec, no payments");
});

test("noSpending says why a panel is empty", () => {
	expect(noSpending(dashboard("2026-12", {}))).toBe(
		"No spending in December yet.",
	);
	expect(noSpending(dashboard("2026-10", {}))).toBe("No spending in October.");
	expect(noSpending(dashboard("2026-10", { payments: 2 }))).toBe(
		"Refunds cancelled out the spending in October.",
	);
});
