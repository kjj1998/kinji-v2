import type { Dashboard } from "../../lib/dashboard";
import { noSpending } from "../../lib/dashboard-text";
import { formatAmount } from "../../lib/money";
import { Figures } from "../Figures";
import classes from "./dashboard.module.css";
import { Panel, Row } from "./Panel";

export function TopMerchants({ data }: { data: Dashboard }) {
	return (
		<Panel title="Top merchants">
			{data.merchants.length === 0 ? (
				<p className={classes.empty}>
					{data.categories.length === 0
						? noSpending(data)
						: "None of this spending has a merchant name."}
				</p>
			) : (
				<ol className={classes.list}>
					{data.merchants.map(({ name, cents }, i) => (
						<Row
							key={name}
							rank={i + 1}
							name={name}
							amount={<Figures>{formatAmount(cents, "SGD")}</Figures>}
						/>
					))}
				</ol>
			)}
		</Panel>
	);
}
