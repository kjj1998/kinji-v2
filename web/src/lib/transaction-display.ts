// How a transaction reads on screen.

import type { TransactionStatus } from "../server/db/enums";
import type { TransactionRow } from "../server/db/transactions";
import { formatAmount } from "./money";

const STATUS_LABELS: Record<TransactionStatus, string> = {
	provisional: "Recorded",
	confirmed: "Confirmed",
	flagged: "Flagged",
	needs_review: "Needs review",
};

export function statusLabel(status: TransactionStatus): string {
	return STATUS_LABELS[status];
}

// The cleaned-up name, else the bank's. null when neither is known.
export function merchantName(
	row: Pick<TransactionRow, "merchant" | "merchantRaw">,
): string | null {
	return row.merchant?.trim() || row.merchantRaw?.trim() || null;
}

// Most rows are spending, so only money in gets a sign.
export function signedAmount(
	row: Pick<TransactionRow, "amountCents" | "currency" | "direction">,
): string {
	const amount = formatAmount(row.amountCents, row.currency);
	return row.direction === "inflow" ? `+${amount}` : amount;
}
