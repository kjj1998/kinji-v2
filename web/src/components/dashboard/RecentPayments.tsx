import type { Dashboard } from "../../lib/dashboard";
import { Figures } from "../Figures";
import classes from "./dashboard.module.css";
import { Panel, Row } from "./Panel";

export function RecentPayments({ data }: { data: Dashboard }) {
	return (
		<Panel title="Recent payments">
			{data.recent.length === 0 ? (
				<p className={classes.empty}>No payments in {data.name}.</p>
			) : (
				<ul className={classes.list}>
					{data.recent.map((payment) => (
						<Row
							key={payment.id}
							name={payment.name ?? "Unknown merchant"}
							tag={payment.category ? undefined : "Needs category"}
							note={[payment.when, payment.category].filter(Boolean).join(", ")}
							amount={<Figures>{payment.amount}</Figures>}
							tone={payment.inflow ? "good" : undefined}
						/>
					))}
				</ul>
			)}
		</Panel>
	);
}
