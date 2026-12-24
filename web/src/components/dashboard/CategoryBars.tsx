import type { Dashboard } from "../../lib/dashboard";
import { noSpending } from "../../lib/dashboard-text";
import { formatAmount } from "../../lib/money";
import { Figures } from "../Figures";
import classes from "./dashboard.module.css";
import { Panel } from "./Panel";

export function CategoryBars({ data }: { data: Dashboard }) {
	const largest = data.categories[0]?.cents ?? 0;
	return (
		<Panel title="Spending by category" note="Top 5">
			{largest === 0 ? (
				<p className={classes.empty}>{noSpending(data)}</p>
			) : (
				<ul className={classes.list}>
					{data.categories.map(({ name, cents }, i) => (
						<li key={name} className={classes.category}>
							<span>{name}</span>
							<span
								className={classes.bar}
								data-accent={i === 0 || undefined}
								style={{ width: `${(cents / largest) * 100}%` }}
							/>
							<span className={classes.amount}>
								<Figures>{formatAmount(cents, "SGD")}</Figures>
							</span>
						</li>
					))}
				</ul>
			)}
		</Panel>
	);
}
