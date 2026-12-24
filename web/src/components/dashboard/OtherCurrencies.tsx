import type { Dashboard } from "../../lib/dashboard";
import { currencyNote } from "../../lib/dashboard-text";
import { formatAmount } from "../../lib/money";
import { Figures } from "../Figures";
import classes from "./dashboard.module.css";
import { Panel, Row } from "./Panel";

// Only for months with spending in another currency.
export function OtherCurrencies({ data }: { data: Dashboard }) {
	if (data.otherCurrencies.length === 0) return null;
	return (
		<Panel title="Other currencies" note="Not in the totals above">
			<ul className={classes.list}>
				{data.otherCurrencies.map((spending) => (
					<Row
						key={spending.currency}
						name={spending.currency}
						note={currencyNote(spending)}
						amount={
							<Figures>
								{formatAmount(spending.cents, spending.currency)}
							</Figures>
						}
					/>
				))}
			</ul>
		</Panel>
	);
}
