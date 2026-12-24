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
	const changing = useRouterState({ select: (s) => s.isLoading });
	// Also refetched in the background, e.g. on coming back from Review.
	const refetching = Route.useMatch({ select: (m) => Boolean(m.isFetching) });
	const loading = changing || refetching;
	const dim = { opacity: loading ? 0.6 : 1, transition: "opacity 120ms" };
	// The month just picked, while its numbers load.
	const picked = useRouterState({
		select: ({ location }) =>
			location.pathname === "/"
				? parseMonth((location.search as { month?: unknown }).month)
				: null,
	});
	const { headline } = data;

	return (
		<Stack gap="lg">
			{data.stale && <StaleNotice />}

			<div className={classes.top}>
				<div aria-live="polite" aria-busy={loading} style={dim}>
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
					value={picked ?? data.month}
					onChange={(month) => navigate({ search: month ? { month } : {} })}
					allowDeselect={false}
					w={{ base: "100%", xs: 180 }}
				/>
			</div>

			<Stack gap={12} aria-busy={loading} style={dim}>
				<StatCards data={data} />
				{data.uncategorized > 0 && <NeedCategory data={data} />}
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

function NeedCategory({ data }: { data: DashboardPage }) {
	const one = data.uncategorized === 1;
	return (
		<div className={classes.review}>
			<p>
				<strong>
					{one
						? "1 payment needs a category."
						: `${data.uncategorized} payments need a category.`}
				</strong>{" "}
				{one ? "It isn't" : "They aren't"} in the totals above yet.
			</p>
			{data.uncategorizedReviewed === 0 ? (
				<Link to="/review">{one ? "Review it" : "Review them"}</Link>
			) : (
				<Link to="/transactions" search={{ month: data.month }}>
					{one ? "Find it in Transactions" : "Find them in Transactions"}
				</Link>
			)}
		</div>
	);
}
