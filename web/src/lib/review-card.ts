// The review card's rules: what it says, what its main button does, and where focus goes next.

import type { ReviewRow } from "../server/db/review";
import { canRemember } from "./merchant";

export function suggestion(
	row: Pick<ReviewRow, "category" | "confidence">,
): string | null {
	if (row.category === null) return null;
	const sure =
		row.confidence === null ? "" : ` (${Math.round(row.confidence * 100)}%)`;
	return `Suggested: ${row.category}${sure}`;
}

export type MainAction =
	| { kind: "approve"; label: string }
	| { kind: "save"; label: string; category: string }
	// No category to approve. The button is disabled.
	| { kind: "none"; label: string };

// picked: the category chosen on the card, null until one is.
export function mainAction(
	row: Pick<ReviewRow, "category">,
	picked: string | null,
): MainAction {
	if (picked !== null && picked !== row.category)
		return { kind: "save", label: `Save as ${picked}`, category: picked };
	return { kind: row.category === null ? "none" : "approve", label: "Approve" };
}

// The server checks the merchant again on save.
export function offersRememberCategory(
	row: Pick<ReviewRow, "category" | "merchantRaw">,
	picked: string | null,
): boolean {
	return (
		mainAction(row, picked).kind === "save" && canRemember(row.merchantRaw)
	);
}

export function waitingLabel(count: number): string {
	return `${count} ${count === 1 ? "payment" : "payments"} to review`;
}

// The payment to go to when `left` leaves the list: the next one still there, else the one before.
export function neighbour(
	left: string,
	before: string[],
	now: string[],
): string | null {
	const at = before.indexOf(left);
	const candidates = [
		...before.slice(at + 1),
		...before.slice(0, at).reverse(),
	];
	return candidates.find((id) => now.includes(id)) ?? null;
}
