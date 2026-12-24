// The dashboard's sentences and badges.

import type {
	Change,
	CurrencySpending,
	Dashboard,
	Totals,
	WeekDay,
} from "./dashboard";
import { formatAmount, formatWholeDollars } from "./money";
import {
	addMonths,
	comparisonRange,
	currentMonth,
	dayLabel,
	type Month,
	monthLabel,
	monthName,
} from "./sgt";

// amount is apart so the page can set it in bold. null when the sentence has none.
export interface Headline {
	before: string;
	amount: string | null;
	after: string;
}

// "December", or "December 2025" when that isn't this year.
function monthInSentence(month: Month, now: Date): string {
	return month.slice(0, 4) === currentMonth(now).slice(0, 4)
		? monthName(month)
		: monthLabel(month);
}

export function headline(d: Dashboard, now: Date): Headline {
	const { spent, payments } = d.now;
	const month = monthInSentence(d.month, now);
	if (payments === 0) {
		const before = d.isCurrent
			? `You haven't spent anything in ${month} yet.`
			: `You didn't spend anything in ${month}.`;
		return { before, amount: null, after: "" };
	}
	const amount = formatAmount(Math.abs(spent), "SGD");
	if (spent < 0)
		return {
			before: "You got back ",
			amount,
			after: ` more than you spent in ${month}.`,
		};
	return {
		before: d.isCurrent ? "You've spent " : "You spent ",
		amount,
		after: ` in ${month}, across ${countPayments(payments)}.`,
	};
}

// The line under the headline: how spending compares, then income.
export function comparison(d: Dashboard, now: Date): string {
	return [spendingCompared(d, now), incomeSentence(d)]
		.filter(Boolean)
		.join(" ");
}

// null when there was no spending to compare with.
function spendingCompared(d: Dashboard, now: Date): string | null {
	if (d.before.payments === 0) return null;
	const { throughDay } = comparisonRange(d.month, now);
	const month = monthName(addMonths(d.month, -1));
	const then =
		throughDay === null ? `in ${month}` : `by ${throughDay} ${month}`;
	const difference = d.now.spent - d.before.spent;
	if (Math.abs(difference) < 100) return `About the same as ${then}.`;
	const size = formatWholeDollars(Math.abs(difference));
	return `${size} ${difference < 0 ? "less" : "more"} than ${then}.`;
}

function incomeSentence({ isCurrent, now }: Dashboard): string {
	if (now.income === 0) return isCurrent ? "No income yet." : "No income.";
	const amount = formatAmount(now.income, "SGD");
	return isCurrent ? `Income so far is ${amount}.` : `Income was ${amount}.`;
}

// What the badges and changes are measured against: "vs 1–20 Nov", or "vs November" for all of it.
export function comparedWith(month: Month, now: Date): string {
	const { throughDay } = comparisonRange(month, now);
	const name = monthName(addMonths(month, -1));
	if (throughDay === null) return `vs ${name}`;
	const days = throughDay === 1 ? "1" : `1–${throughDay}`;
	return `vs ${days} ${name.slice(0, 3)}`;
}

export interface Badge {
	text: string;
	tone: "good" | "bad" | "same";
}

// Percent change. null when the earlier amount is zero or negative, or the new one is negative: a
// percentage means nothing then.
export function change(
	now: number,
	before: number,
	goodWhen: "up" | "down",
): Badge | null {
	if (before <= 0 || now < 0) return null;
	const percent = Math.round(((now - before) / before) * 100);
	if (percent === 0) return { text: "0%", tone: "same" };
	const up = percent > 0;
	const size = Math.abs(percent) > 999 ? "over 999" : Math.abs(percent);
	return {
		text: `${up ? "↑" : "↓"} ${size}%`,
		tone: up === (goodWhen === "up") ? "good" : "bad",
	};
}

export function savingsRate({ saved, income }: Totals): string {
	if (income <= 0) return "–";
	const rate = ((saved / income) * 100).toFixed(1);
	return `${rate === "-0.0" ? "0.0" : rate}%`;
}

function countPayments(n: number): string {
	return `${n} ${n === 1 ? "payment" : "payments"}`;
}

// compared: comparedWith's text. It names the days, because "last month" would be wrong when the
// spending came later in it.
export function changeNote(c: Change, compared: string): string {
	if (c.beforeCents === 0) return `None in ${compared.replace("vs ", "")}`;
	const direction = c.cents > c.beforeCents ? "up" : "down";
	return `${formatAmount(c.cents, "SGD")}, ${direction} from ${formatAmount(c.beforeCents, "SGD")}`;
}

export function currencyNote(c: CurrencySpending): string {
	const count = countPayments(c.payments);
	if (!c.mainCategory) return count;
	if (c.payments === 1) return `${count}, ${c.mainCategory}`;
	return `${count}, ${c.categories === 1 ? "all" : "mostly"} ${c.mainCategory}`;
}

// A day of the week panel for screen readers, in place of its marks.
export function dayText({ day, cents, marks }: WeekDay): string {
	const label = dayLabel(day, true);
	if (marks.length === 0) return `${label}, no payments`;
	return `${label}, ${countPayments(marks.length)}, ${formatAmount(cents, "SGD")}`;
}

// Why the spending panels are empty.
export function noSpending({ month, isCurrent, now }: Dashboard): string {
	const name = monthName(month);
	if (now.payments > 0) return `Refunds cancelled out the spending in ${name}.`;
	return isCurrent ? `No spending in ${name} yet.` : `No spending in ${name}.`;
}
