import type { Change } from "../../lib/dashboard";
import { changeNote } from "../../lib/dashboard-text";
import { formatAmount } from "../../lib/money";
import type { DashboardPage } from "../../server/dashboard-logic";
import { Figures } from "../Figures";
import classes from "./dashboard.module.css";
import { Panel, Row } from "./Panel";

export function BiggestChanges({ data }: { data: DashboardPage }) {
	const { changes, comparedWith, now, before } = data;
	return (
		<Panel title="Biggest changes" note={comparedWith}>
			{changes.length === 0 ? (
				<p className={classes.empty}>
					{now.payments + before.payments === 0
						? "Nothing to compare with yet."
						: "No category changed."}
				</p>
			) : (
				<ul className={classes.list}>
					{changes.map((change) => (
						<Row
							key={change.name}
							name={change.name}
							note={changeNote(change, comparedWith)}
							{...difference(change)}
						/>
					))}
				</ul>
			)}
		</Panel>
	);
}

// Spending more is what to look at. A category with nothing before has no change to colour.
function difference({ cents, beforeCents }: Change) {
	const by = cents - beforeCents;
	const amount = formatAmount(by, "SGD");
	if (beforeCents === 0) return { amount: <Figures>{amount}</Figures> };
	return by > 0
		? { amount: <Figures>{`+${amount}`}</Figures>, tone: "bad" as const }
		: { amount: <Figures>{amount}</Figures>, tone: "good" as const };
}
