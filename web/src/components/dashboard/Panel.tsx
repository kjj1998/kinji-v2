import { type ReactNode, useId } from "react";
import classes from "./dashboard.module.css";

export function Panel({
	title,
	note,
	children,
}: {
	title: string;
	note?: string;
	children: ReactNode;
}) {
	const id = useId();
	return (
		<section className={classes.panel} aria-labelledby={id}>
			<div className={classes.panelHead}>
				<h2 id={id}>{title}</h2>
				{note && <span className={classes.note}>{note}</span>}
			</div>
			{children}
		</section>
	);
}

// One line of a list panel: a name, a smaller line under it, and an amount.
export function Row({
	rank,
	name,
	tag,
	note,
	amount,
	tone,
}: {
	rank?: number;
	name: string;
	tag?: string;
	note?: string;
	amount: ReactNode;
	tone?: "good" | "bad";
}) {
	return (
		<li className={classes.row}>
			{rank && (
				<span className={classes.rank} aria-hidden>
					{rank}
				</span>
			)}
			<div className={classes.rowText}>
				{name}
				{tag && (
					<>
						{" "}
						<span className={classes.tag}>{tag}</span>
					</>
				)}
				{note && <div className={classes.note}>{note}</div>}
			</div>
			<span className={classes.amount} data-tone={tone}>
				{amount}
			</span>
		</li>
	);
}
