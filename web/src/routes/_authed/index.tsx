import { Select, Stack } from "@mantine/core";
import { createFileRoute, Link, useRouterState } from "@tanstack/react-router";
import { useEffect } from "react";
import { BiggestChanges } from "../../components/dashboard/BiggestChanges";
import { CategoryBars } from "../../components/dashboard/CategoryBars";
import classes from "../../components/dashboard/dashboard.module.css";
import { MonthlyTrend } from "../../components/dashboard/MonthlyTrend";
import { OtherCurrencies } from "../../components/dashboard/OtherCurrencies";
import { RecentPayments } from "../../components/dashboard/RecentPayments";
import { StatCards } from "../../components/dashboard/StatCards";
import { TopMerchants } from "../../components/dashboard/TopMerchants";
import { WeekStrips } from "../../components/dashboard/WeekStrips";
import { LoadError } from "../../components/LoadError";
import { StaleNotice } from "../../components/StaleNotice";
import { keepLast } from "../../lib/keep-last";
import { type Month, monthLabel, parseMonth } from "../../lib/sgt";
import { getDashboard } from "../../server/dashboard";
import type { DashboardPage } from "../../server/dashboard-logic";

const kept = keepLast<DashboardPage>();

export const Route = createFileRoute("/_authed/")({
	validateSearch: (raw: Record<string, unknown>): { month?: Month } => {
		const month = parseMonth(raw.month);
		return month ? { month } : {};
	},
	loaderDeps: ({ search }) => search,
	loader: ({ deps, cause }) =>
		kept.load(JSON.stringify(deps), cause, () => getDashboard({ data: deps })),
	head: () => ({ meta: [{ title: "Dashboard · kinji" }] }),
	component: Dashboard,
	errorComponent: LoadError,
});

function Dashboard() {
	const data = Route.useLoaderData();
	const deps = Route.useLoaderDeps();
	useEffect(() => kept.shown(JSON.stringify(deps), data));
	const navigate = Route.useNavigate();
	const loading = useRouterState({ select: (s) => s.isLoading });
	const { headline, uncategorized } = data;

	return (
		<Stack gap="lg">
			{data.stale && <StaleNotice />}

			<div className={classes.top}>
				<div>
					<h1 className={classes.headline}>
						{headline.before}
						{headline.amount && <strong>{headline.amount}</strong>}
						{headline.after}
					</h1>
					<p className={classes.comparison}>{data.comparison}</p>
				</div>
				<Select
					aria-label="Month"
					data={data.months.map((m) => ({ value: m, label: monthLabel(m) }))}
					value={data.month}
					onChange={(month) => navigate({ search: month ? { month } : {} })}
					allowDeselect={false}
					w={{ base: "100%", xs: 180 }}
				/>
			</div>

			<Stack
				gap={12}
				aria-busy={loading}
				style={{ opacity: loading ? 0.6 : 1, transition: "opacity 120ms" }}
			>
				<StatCards data={data} />
				{uncategorized > 0 && <NeedCategory count={uncategorized} />}
				<div className={classes.grid}>
					<div className={classes.gridColumn}>
						<CategoryBars data={data} />
						<MonthlyTrend data={data} />
						<WeekStrips data={data} />
					</div>
					<div className={classes.gridColumn}>
						<OtherCurrencies data={data} />
						<BiggestChanges data={data} />
						<TopMerchants data={data} />
						<RecentPayments data={data} />
					</div>
				</div>
			</Stack>
		</Stack>
	);
}

function NeedCategory({ count }: { count: number }) {
	const text =
		count === 1
			? "1 payment needs a category. It isn't counted in any total yet."
			: `${count} payments need a category. They aren't counted in any total yet.`;
	return (
		<div className={classes.review}>
			<p>{text}</p>
			<Link to="/review">{count === 1 ? "Review it" : "Review them"}</Link>
		</div>
	);
}
