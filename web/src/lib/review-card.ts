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
	// Not ready to approve. The button is disabled, with the reason beside it.
	| { kind: "none"; label: string; reason: string };

// picked: the category chosen on the card, null until one is.
export function mainAction(
	row: Pick<ReviewRow, "category" | "amountCents">,
	picked: string | null,
): MainAction {
	if (picked !== null && picked !== row.category)
		return { kind: "save", label: `Save as ${picked}`, category: picked };
	const label = "Approve";
	if (row.category === null)
		return { kind: "none", label, reason: "Pick a category first." };
	// Enrich stores 0 when it couldn't read the amount.
	if (row.amountCents === 0)
		return { kind: "none", label, reason: "No amount. Use Edit to add it." };
	return { kind: "approve", label };
}

// The server checks the merchant again on save.
export function offersRememberCategory(
	row: Pick<ReviewRow, "category" | "amountCents" | "merchantRaw">,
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

// "done": handled on the page. "reviewed": handled before this, in Telegram or by a try whose
// answer got lost, and saved under `category` if that could be looked up. "gone": deleted elsewhere.
export type Leaving =
	| { how: "done" }
	| { how: "gone" }
	| { how: "reviewed"; category: string | null };

// What to say when a payment leaves the list. Nothing when it did what was asked.
export function leavingNotice(
	merchant: string | null,
	leaving: Leaving,
): string | null {
	const name = merchant ?? "Unknown merchant";
	if (leaving.how === "done") return null;
	if (leaving.how === "gone") return `This transaction was deleted: ${name}.`;
	return leaving.category
		? `Already reviewed: ${name} is saved as ${leaving.category}.`
		: `Already reviewed: ${name}.`;
}
