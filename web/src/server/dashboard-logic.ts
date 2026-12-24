// What the dashboard's server function does, apart from it so tests can run it and the browser
// bundle never holds it.

import type postgres from "postgres";
import { buildDashboard, type Dashboard, TREND_MONTHS } from "../lib/dashboard";
import {
	comparedWith,
	comparison,
	type Headline,
	headline,
} from "../lib/dashboard-text";
import {
	addMonths,
	currentMonth,
	type Month,
	monthRange,
	parseMonth,
} from "../lib/sgt";
import { listDashboardRows } from "./db/dashboard";
import { listMonths } from "./db/transactions";
import { fields, pageMonths } from "./transactions-logic";

// The sentences are made here because they depend on today, which the browser may see differently.
export interface DashboardPage extends Dashboard {
	months: Month[];
	headline: Headline;
	comparison: string;
	comparedWith: string;
}

// A month that isn't one means the current month.
export function parseDashboardSearch(raw: unknown): { month?: Month } {
	return { month: parseMonth(fields(raw).month) ?? undefined };
}

export async function loadDashboard(
	sql: postgres.Sql,
	userId: string,
	chosen: Month | null,
	now: Date,
): Promise<DashboardPage> {
	const current = currentMonth(now);
	const month = chosen ?? current;
	const { start } = monthRange(addMonths(month, 1 - TREND_MONTHS));
	const { end } = monthRange(month);
	const [months, rows] = await Promise.all([
		listMonths(sql, userId),
		listDashboardRows(sql, userId, start, end),
	]);
	const dashboard = buildDashboard(rows, month, now);
	return {
		...dashboard,
		months: pageMonths([...months, month], current),
		headline: headline(dashboard, now),
		comparison: comparison(dashboard, now),
		comparedWith: comparedWith(month, now),
	};
}
