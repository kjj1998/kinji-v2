import { VisuallyHidden } from "@mantine/core";
import { type Badge, change, savingsRate } from "../../lib/dashboard-text";
import { formatAmount } from "../../lib/money";
import type { DashboardPage } from "../../server/dashboard-logic";
import classes from "./dashboard.module.css";

export function StatCards({ data }: { data: DashboardPage }) {
	const { now, before, comparedWith } = data;
	const spentChange = change(now.spent, before.spent, "down");
	return (
		<dl className={classes.cards}>
			<Card
				label="Total income"
				value={formatAmount(now.income, "SGD")}
				note="Salary and other income"
			/>
			<Card
				label="Total spent"
				value={formatAmount(now.spent, "SGD")}
				badge={spentChange}
				note={spentChange ? comparedWith : "Refunds subtracted"}
			/>
			<Card
				label="Net savings"
				value={formatAmount(now.saved, "SGD")}
				badge={change(now.saved, before.saved, "up")}
				note="Income + credit − spent"
			/>
			<Card label="Savings rate" value={savingsRate(now)} note="Of income" />
		</dl>
	);
}

function Card({
	label,
	value,
	badge,
	note,
}: {
	label: string;
	value: string;
	badge?: Badge | null;
	note: string;
}) {
	return (
		<div className={classes.card}>
			<dt>{label}</dt>
			<dd className={classes.value}>
				{value}
				{badge && (
					<span className={classes.badge} data-tone={badge.tone}>
						<span aria-hidden>{badge.text}</span>
						<VisuallyHidden>
							{badge.text.replace("↑", "up").replace("↓", "down")}
						</VisuallyHidden>
					</span>
				)}
			</dd>
			<dd className={classes.note}>{note}</dd>
		</div>
	);
}
