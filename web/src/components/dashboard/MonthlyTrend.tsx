import type { Dashboard } from "../../lib/dashboard";
import { formatWholeDollars } from "../../lib/money";
import { monthName } from "../../lib/sgt";
import classes from "./dashboard.module.css";
import { Panel } from "./Panel";

// Room above the tallest bar for its amount, in px.
const LABEL_ROOM = 24;

export function MonthlyTrend({ data }: { data: Dashboard }) {
	const largest = Math.max(...data.trend.map(({ cents }) => cents));
	return (
		<Panel
			title="Monthly trend"
			note={
				data.isCurrent
					? `Total spent, last ${data.trend.length} months`
					: `Total spent, ${data.trend.length} months to ${data.name}`
			}
		>
			{largest <= 0 ? (
				<p className={classes.empty}>No net SGD spending in these months.</p>
			) : (
				<ul className={classes.trend}>
					{data.trend.map(({ month, cents }) => {
						const selected = month === data.month;
						const partial = selected && data.isCurrent;
						const share = Math.max(0, cents) / largest;
						return (
							<li key={month} data-selected={selected || undefined}>
								<span className={classes.columnMonth}>
									{monthName(month).slice(0, 3)}
									{partial && " so far"}
								</span>
								<div className={classes.column}>
									<span>{formatWholeDollars(cents)}</span>
									<div
										className={classes.columnBar}
										data-partial={partial || undefined}
										style={{
											height: `calc((100% - ${LABEL_ROOM}px) * ${share})`,
										}}
									/>
								</div>
							</li>
						);
					})}
				</ul>
			)}
		</Panel>
	);
}
