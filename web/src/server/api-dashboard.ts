// The dashboard as the iPhone app gets it. Sentences and amounts are text, so the app has no rules
// of its own; cents are only for the size of a bar.

import type { Change, WeekDay } from "../lib/dashboard";
import {
	type Badge,
	change,
	changeNote,
	currencyNote,
	dayText,
	type Headline,
	savingsRate,
} from "../lib/dashboard-text";
import { formatAmount, formatWholeDollars } from "../lib/money";
import { dayLabel, type Month } from "../lib/sgt";
import type { DashboardPage } from "./dashboard-logic";

export interface ApiDashboard {
	month: Month;
	months: Month[];
	isCurrent: boolean;
	headline: Headline;
	comparison: string;
	comparedWith: string;
	// allInReview: false when the review list doesn't have them all.
	uncategorized: { count: number; allInReview: boolean };
	figures: { label: string; value: string; badge: Badge | null }[];
	categories: { name: string; cents: number; amount: string }[];
	week: ApiWeek | null;
	trend: { month: Month; cents: number; amount: string }[];
	changes: {
		name: string;
		note: string;
		amount: string;
		tone: "good" | "bad" | null;
	}[];
	otherCurrencies: { currency: string; note: string; amount: string }[];
}

interface ApiWeek {
	title: string;
	range: string;
	total: string;
	days: {
		day: string;
		weekday: string;
		cents: number;
		amount: string;
		// For VoiceOver.
		label: string;
		payments: {
			time: string;
			name: string;
			amount: string;
			inflow: boolean;
			needsReview: boolean;
		}[];
	}[];
}

export function toApiDashboard(page: DashboardPage): ApiDashboard {
	const { now, before } = page;
	const spentNothing = now.payments === 0;
	return {
		month: page.month,
		months: page.months,
		isCurrent: page.isCurrent,
		headline: page.headline,
		comparison: page.comparison,
		comparedWith: page.comparedWith,
		uncategorized: {
			count: page.uncategorized,
			allInReview: page.uncategorizedReviewed === 0,
		},
		figures:
			spentNothing && now.income === 0 && now.saved === 0
				? []
				: [
						{
							label: "Income",
							value: formatWholeDollars(now.income),
							badge: null,
						},
						{
							label: "Saved",
							value: formatWholeDollars(now.saved),
							badge: change(now.saved, before.saved, "up"),
						},
						{ label: "Savings rate", value: savingsRate(now), badge: null },
					],
		categories: page.categories.map(({ name, cents }) => ({
			name,
			cents,
			amount: formatAmount(cents, "SGD"),
		})),
		week: week(page),
		trend: page.trend.some(({ cents }) => cents > 0)
			? page.trend.map(({ month, cents }) => ({
					month,
					cents,
					amount: formatWholeDollars(cents),
				}))
			: [],
		changes: spentNothing
			? []
			: page.changes.map((c) => ({
					name: c.name,
					note: changeNote(c, page.comparedWith),
					...difference(c),
				})),
		otherCurrencies: page.otherCurrencies.map((c) => ({
			currency: c.currency,
			note: currencyNote(c),
			amount: formatAmount(c.cents, c.currency),
		})),
	};
}

// As the web page's: a category with nothing before is neither good nor bad.
function difference({ cents, beforeCents }: Change) {
	const by = cents - beforeCents;
	const amount = formatAmount(by, "SGD");
	if (beforeCents === 0) return { amount, tone: null };
	return by > 0
		? { amount: `+${amount}`, tone: "bad" as const }
		: { amount, tone: "good" as const };
}

function week({ week: days, isCurrent, name }: DashboardPage): ApiWeek | null {
	if (days.every(({ marks }) => marks.length === 0)) return null;
	const total = days.reduce((sum, { cents }) => sum + cents, 0);
	return {
		title: isCurrent ? "This week" : `Last 7 days of ${name}`,
		range: range(days),
		total: formatAmount(total, "SGD"),
		days: days.map((day) => ({
			day: day.day,
			weekday: dayLabel(day.day, true).slice(0, 3),
			cents: day.cents,
			amount: formatWholeDollars(day.cents),
			label: dayText(day),
			payments: day.marks.map(({ time, name, amount, kind, inflow }) => ({
				time,
				name,
				amount,
				inflow,
				needsReview: kind === "review",
			})),
		})),
	};
}

// "14–20 Dec", "27 Nov – 3 Dec".
function range(days: WeekDay[]): string {
	const [first = "", last = ""] = [days[0], days.at(-1)].map((day) =>
		day ? dayLabel(day.day) : "",
	);
	const [date, month] = first.split(" ");
	return last.endsWith(` ${month}`) ? `${date}–${last}` : `${first} – ${last}`;
}
