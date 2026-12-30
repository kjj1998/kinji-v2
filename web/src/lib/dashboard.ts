// The dashboard's arithmetic. Everything comes from one list of transactions, so the numbers agree
// with each other. Only SGD counts, except in otherCurrencies; months and days are Singapore's.

import type {
	CategoryType,
	Direction,
	TransactionStatus,
} from "../server/db/enums";
import {
	addMonths,
	comparisonRange,
	currentMonth,
	DAY_MS,
	formatSgt,
	type Month,
	monthInSentence,
	monthRange,
	sgtDay,
	sgtTime,
} from "./sgt";
import { merchantName, signedAmount } from "./transaction-display";

export interface DashboardRow {
	id: string;
	occurredAt: Date;
	merchant: string | null;
	merchantRaw: string | null;
	amountCents: number;
	currency: string;
	direction: Direction;
	category: string | null;
	// The category's. null without a category: such a payment counts in no total.
	type: CategoryType | null;
	status: TransactionStatus;
}

export interface Totals {
	// Expense categories, refunds subtracted: the bot's SpendingTotal.
	spent: number;
	income: number;
	// Income and credit, minus spent.
	saved: number;
	// How many transactions are behind `spent`.
	payments: number;
}

export interface Ranked {
	name: string;
	cents: number;
}

export interface Change extends Ranked {
	beforeCents: number;
}

// Spending in a currency other than SGD, which is in no other figure.
export interface CurrencySpending {
	currency: string;
	cents: number;
	payments: number;
	// The one with the most spending. null when refunds cancel it all out.
	mainCategory: string | null;
	// How many categories the payments are in.
	categories: number;
}

export interface Mark {
	// Minutes after midnight.
	minute: number;
	cents: number;
	kind: "spent" | "review" | "in";
	inflow: boolean;
	time: string;
	name: string;
	amount: string;
	// All of it in one line.
	label: string;
}

export interface WeekDay {
	day: string;
	// Money out, transfers left out.
	cents: number;
	marks: Mark[];
}

export interface RecentPayment {
	id: string;
	name: string | null;
	when: string;
	category: string | null;
	amount: string;
	inflow: boolean;
}

export interface Dashboard {
	month: Month;
	// For sentences.
	name: string;
	isCurrent: boolean;
	now: Totals;
	// The comparison period's.
	before: Totals;
	uncategorized: number;
	// Those of them that Review doesn't list, e.g. approved in Telegram without a category.
	uncategorizedReviewed: number;
	otherCurrencies: CurrencySpending[];
	categories: Ranked[];
	changes: Change[];
	trend: { month: Month; cents: number }[];
	merchants: Ranked[];
	week: WeekDay[];
	recent: RecentPayment[];
}

export const TREND_MONTHS = 6;
const TOP = 5;
const TOP_CHANGES = 3;

// rows: at least the TREND_MONTHS months ending with `month`, which cover the comparison and the
// week too.
export function buildDashboard(
	rows: DashboardRow[],
	month: Month,
	now: Date,
): Dashboard {
	const isCurrent = month === currentMonth(now);
	const all = within(rows, monthRange(month));
	const sgd = rows.filter((row) => row.currency === "SGD");
	const current = within(sgd, monthRange(month));
	const before = within(sgd, comparisonRange(month, now));
	const uncategorized = all.filter((row) => row.category === null);

	return {
		month,
		name: monthInSentence(month, now),
		isCurrent,
		now: totals(current),
		before: totals(before),
		uncategorized: uncategorized.length,
		uncategorizedReviewed: uncategorized.filter(
			(row) => row.status !== "needs_review",
		).length,
		otherCurrencies: otherCurrencies(all),
		categories: top(spendingBy(current, (row) => row.category)),
		changes: biggestChanges(current, before),
		trend: trend(sgd, month),
		merchants: top(spendingBy(current, merchantName)),
		week: week(sgd, isCurrent ? now : lastMoment(month)),
		recent: recent(all, now),
	};
}

function within(
	rows: DashboardRow[],
	{ start, end }: { start: Date; end: Date },
): DashboardRow[] {
	return rows.filter((row) => row.occurredAt >= start && row.occurredAt < end);
}

const isExpense = (row: DashboardRow) => row.type === "expense";

// Positive for money out.
function net(rows: DashboardRow[]): number {
	return rows.reduce(
		(sum, row) =>
			row.direction === "outflow"
				? sum + row.amountCents
				: sum - row.amountCents,
		0,
	);
}

function totals(rows: DashboardRow[]): Totals {
	const expenses = rows.filter(isExpense);
	const spent = net(expenses);
	// 0 - x, not -x, which makes -0 of nothing.
	const income = 0 - net(rows.filter((row) => row.type === "income"));
	const credit = 0 - net(rows.filter((row) => row.type === "credit"));
	return {
		spent,
		income,
		saved: income + credit - spent,
		payments: expenses.length,
	};
}

// Net spending per name. Rows without one are left out.
function spendingBy(
	rows: DashboardRow[],
	nameOf: (row: DashboardRow) => string | null,
): Map<string, number> {
	const sums = new Map<string, number>();
	for (const row of rows.filter(isExpense)) {
		const name = nameOf(row);
		if (name) sums.set(name, (sums.get(name) ?? 0) + net([row]));
	}
	return sums;
}

// Most payments first: amounts in different currencies can't be ranked.
function otherCurrencies(all: DashboardRow[]): CurrencySpending[] {
	const foreign = all.filter((row) => row.currency !== "SGD" && isExpense(row));
	return [...new Set(foreign.map((row) => row.currency))]
		.map((currency) => {
			const rows = foreign.filter((row) => row.currency === currency);
			const [main] = top(spendingBy(rows, (row) => row.category));
			return {
				currency,
				cents: net(rows),
				payments: rows.length,
				mainCategory: main?.name ?? null,
				categories: new Set(rows.map((row) => row.category)).size,
			};
		})
		.sort(
			(a, b) => b.payments - a.payments || (a.currency < b.currency ? -1 : 1),
		);
}

const byName = (a: Ranked, b: Ranked) => (a.name < b.name ? -1 : 1);

function top(sums: Map<string, number>): Ranked[] {
	return [...sums]
		.map(([name, cents]) => ({ name, cents }))
		.filter(({ cents }) => cents > 0)
		.sort((a, b) => b.cents - a.cents || byName(a, b))
		.slice(0, TOP);
}

function biggestChanges(
	current: DashboardRow[],
	before: DashboardRow[],
): Change[] {
	const now = spendingBy(current, (row) => row.category);
	const then = spendingBy(before, (row) => row.category);
	const size = (c: Change) => Math.abs(c.cents - c.beforeCents);
	return [...new Set([...now.keys(), ...then.keys()])]
		.map((name) => ({
			name,
			cents: now.get(name) ?? 0,
			beforeCents: then.get(name) ?? 0,
		}))
		.filter((c) => size(c) > 0)
		.sort((a, b) => size(b) - size(a) || byName(a, b))
		.slice(0, TOP_CHANGES);
}

function trend(sgd: DashboardRow[], month: Month): Dashboard["trend"] {
	return Array.from({ length: TREND_MONTHS }, (_, i) => {
		const m = addMonths(month, i - TREND_MONTHS + 1);
		return {
			month: m,
			cents: net(within(sgd, monthRange(m)).filter(isExpense)),
		};
	});
}

function lastMoment(month: Month): Date {
	return new Date(monthRange(month).end.getTime() - 1);
}

// The 7 days ending on `last`'s.
function week(sgd: DashboardRow[], last: Date): WeekDay[] {
	return Array.from({ length: 7 }, (_, i) => {
		const day = sgtDay(new Date(last.getTime() - (6 - i) * DAY_MS));
		const rows = sgd.filter(
			(row) => row.type !== "transfer" && sgtDay(row.occurredAt) === day,
		);
		return {
			day,
			cents: net(rows.filter((row) => row.direction === "outflow")),
			marks: rows.map(mark).sort((a, b) => a.minute - b.minute),
		};
	});
}

function mark(row: DashboardRow): Mark {
	const time = sgtTime(row.occurredAt);
	const name = merchantName(row) ?? "Unknown merchant";
	const amount = signedAmount(row);
	const inflow = row.direction === "inflow";
	const review = row.status === "needs_review";
	return {
		minute: Number(time.slice(0, 2)) * 60 + Number(time.slice(3)),
		cents: row.amountCents,
		kind: review ? "review" : inflow ? "in" : "spent",
		inflow,
		time,
		name,
		amount,
		label: `${time} ${name} ${amount}${review ? ", needs review" : ""}`,
	};
}

function recent(all: DashboardRow[], now: Date): RecentPayment[] {
	return [...all]
		.sort((a, b) => b.occurredAt.getTime() - a.occurredAt.getTime())
		.slice(0, TOP)
		.map((row) => ({
			id: row.id,
			name: merchantName(row),
			when: whenLabel(row.occurredAt, now),
			category: row.category,
			amount: signedAmount(row),
			inflow: row.direction === "inflow",
		}));
}

// "Today 10:42", "Yesterday 18:36", "Fri 18 Dec, 09:00".
function whenLabel(at: Date, now: Date): string {
	const day = sgtDay(at);
	if (day === sgtDay(now)) return `Today ${sgtTime(at)}`;
	if (day === sgtDay(new Date(now.getTime() - DAY_MS)))
		return `Yesterday ${sgtTime(at)}`;
	return formatSgt(at.toISOString());
}
