import { Tooltip, VisuallyHidden } from "@mantine/core";
import type { Dashboard, Mark, WeekDay } from "../../lib/dashboard";
import { dayText } from "../../lib/dashboard-text";
import { formatAmount } from "../../lib/money";
import { dayLabel } from "../../lib/sgt";
import { Figures } from "../Figures";
import classes from "./dashboard.module.css";
import { Panel } from "./Panel";

const DAY_MINUTES = 24 * 60;
// Payments named when pointing at a day.
const LISTED = 12;
const HOURS = ["00", "06", "12", "18", "24"];

export function WeekStrips({ data }: { data: Dashboard }) {
	const marks = data.week.flatMap((day) => day.marks);
	const largest = Math.max(1, ...marks.map((mark) => mark.cents));
	const has = (kind: Mark["kind"]) => marks.some((mark) => mark.kind === kind);
	return (
		<Panel
			title={data.isCurrent ? "This week" : `Last 7 days of ${data.name}`}
			note="Each mark is an SGD payment. Amounts are money out."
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

// The whole day is one target that lists its payments: marks minutes apart are too close to point
// at one by one. Height goes by the square root of the amount, so small payments still show beside
// a large one.
function Strip({ day, largest }: { day: WeekDay; largest: number }) {
	// Largest first, so a small payment at the same time is drawn in front.
	const marks = [...day.marks]
		.sort((a, b) => b.cents - a.cents)
		.map((mark, i) => (
			<span
				// biome-ignore lint/suspicious/noArrayIndexKey: two marks can be identical
				key={i}
				className={classes.mark}
				data-kind={mark.kind}
				style={{
					left: `${(mark.minute / DAY_MINUTES) * 100}%`,
					height: `${Math.sqrt(mark.cents / largest) * 100}%`,
				}}
			/>
		));
	return (
		<li className={classes.strip}>
			<span className={classes.note} aria-hidden>
				{dayLabel(day.day, true)}
			</span>
			{marks.length > 0 ? (
				<Tooltip
					label={<DayPayments marks={day.marks} />}
					events={{ hover: true, focus: true, touch: true }}
					multiline
					maw="min(320px, calc(100vw - 32px))"
				>
					<button
						type="button"
						className={classes.ruler}
						aria-label={dayText(day)}
					>
						{marks}
					</button>
				</Tooltip>
			) : (
				<div className={classes.ruler}>
					<VisuallyHidden>{dayText(day)}</VisuallyHidden>
				</div>
			)}
			<span className={classes.amount} aria-hidden>
				<Figures>{formatAmount(day.cents, "SGD")}</Figures>
			</span>
		</li>
	);
}

function DayPayments({ marks }: { marks: Mark[] }) {
	const more = marks.length - LISTED;
	return (
		<>
			{marks.slice(0, LISTED).map((mark, i) => (
				// biome-ignore lint/suspicious/noArrayIndexKey: two marks can be identical
				<div key={i} className={classes.dayPayment}>
					{mark.label}
				</div>
			))}
			{more > 0 && <div>and {more} more</div>}
		</>
	);
}
