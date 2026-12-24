import { Tooltip, VisuallyHidden } from "@mantine/core";
import type { Dashboard, Mark, WeekDay } from "../../lib/dashboard";
import { dayText } from "../../lib/dashboard-text";
import { formatAmount } from "../../lib/money";
import { dayLabel, monthName } from "../../lib/sgt";
import { Figures } from "../Figures";
import classes from "./dashboard.module.css";
import { Panel } from "./Panel";

const DAY_MINUTES = 24 * 60;
const HOURS = ["00", "06", "12", "18", "24"];

export function WeekStrips({ data }: { data: Dashboard }) {
	const marks = data.week.flatMap((day) => day.marks);
	const largest = Math.max(1, ...marks.map((mark) => mark.cents));
	const has = (kind: Mark["kind"]) => marks.some((mark) => mark.kind === kind);
	return (
		<Panel
			title={
				data.isCurrent ? "This week" : `Last 7 days of ${monthName(data.month)}`
			}
			note="Each mark is a payment, at the time it happened"
		>
			<ul className={classes.list}>
				{data.week.map((day) => (
					<Strip key={day.day} day={day} largest={largest} />
				))}
			</ul>
			<div className={classes.strip} aria-hidden>
				<span />
				<div className={classes.hours}>
					{HOURS.map((hour) => (
						<span key={hour}>{hour}</span>
					))}
				</div>
			</div>
			{(has("review") || has("in")) && (
				<div className={classes.key} aria-hidden>
					{has("spent") && <span data-kind="spent">Spent</span>}
					{has("review") && <span data-kind="review">Needs review</span>}
					{has("in") && <span data-kind="in">Money in</span>}
				</div>
			)}
		</Panel>
	);
}

// Height goes by the square root of the amount, so small payments still show beside a large one.
function Strip({ day, largest }: { day: WeekDay; largest: number }) {
	// Largest first, so a small payment at the same time is drawn in front.
	const marks = [...day.marks].sort((a, b) => b.cents - a.cents);
	return (
		<li>
			<VisuallyHidden>{dayText(day)}</VisuallyHidden>
			<div className={classes.strip} aria-hidden>
				<span className={classes.note}>{dayLabel(day.day, true)}</span>
				<div className={classes.ruler}>
					{marks.map((mark, i) => (
						<Tooltip
							// biome-ignore lint/suspicious/noArrayIndexKey: two marks can be identical
							key={i}
							label={mark.label}
							events={{ hover: true, focus: false, touch: true }}
							withArrow
						>
							<span
								className={classes.markArea}
								style={{ left: `${(mark.minute / DAY_MINUTES) * 100}%` }}
							>
								<span
									className={classes.mark}
									data-kind={mark.kind}
									style={{
										height: `${Math.sqrt(mark.cents / largest) * 100}%`,
									}}
								/>
							</span>
						</Tooltip>
					))}
				</div>
				<span className={classes.amount}>
					<Figures>{formatAmount(day.cents, "SGD")}</Figures>
				</span>
			</div>
		</li>
	);
}
