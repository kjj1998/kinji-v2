// The drawer's rules: how a row becomes a form, what counts as a change, and when to offer to
// remember the merchant.

import type { CategoryType } from "../server/db/enums";
import type { CategoryRow, TransactionRow } from "../server/db/transactions";
import { canRemember } from "./merchant";
import { formatDollars } from "./money";
import { toSgtInput } from "./sgt";
import type { TransactionForm } from "./transaction-form";

export function formFromRow(row: TransactionRow): TransactionForm {
	return {
		merchant: row.merchant ?? "",
		category: row.category ?? "",
		amount: formatDollars(row.amountCents),
		direction: row.direction,
		occurredAt: toSgtInput(row.occurredAt),
		notes: row.notes ?? "",
	};
}

export function newForm(now: Date): TransactionForm {
	return {
		merchant: "",
		category: "",
		amount: "",
		direction: "outflow",
		occurredAt: toSgtInput(now.toISOString()),
		notes: "",
	};
}

export function isChanged(from: TransactionForm, to: TransactionForm): boolean {
	return (Object.keys(from) as (keyof TransactionForm)[]).some(
		(key) => from[key] !== to[key],
	);
}

// Only when it would teach enrich something. The server checks the merchant again on save.
export function offersRemember(
	row: TransactionRow,
	form: TransactionForm,
): boolean {
	const changed =
		form.merchant.trim() !== (row.merchant ?? "").trim() ||
		form.category !== (row.category ?? "");
	return changed && form.category !== "" && canRemember(row.merchantRaw);
}

export const GROUPS: { type: CategoryType; group: string }[] = [
	{ type: "expense", group: "Spending" },
	{ type: "income", group: "Income" },
	{ type: "credit", group: "Credit" },
	{ type: "transfer", group: "Transfers" },
];

// The category picker's options.
export function categoryOptions(
	categories: CategoryRow[],
): { group: string; items: string[] }[] {
	return GROUPS.map(({ type, group }) => ({
		group,
		items: categories.filter((c) => c.type === type).map((c) => c.name),
	})).filter(({ items }) => items.length > 0);
}
