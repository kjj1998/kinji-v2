// The add/edit form's rules, used by the drawer for quick feedback and by the server function,
// which can't trust what it is sent.

import { DIRECTIONS, type Direction } from "../server/db/enums";
import { parseDollars } from "./money";
import { fromSgtInput } from "./sgt";

// What the inputs hold: all text. occurredAt is an SGT datetime-local value.
export interface TransactionForm {
	merchant: string;
	category: string;
	amount: string;
	direction: string;
	occurredAt: string;
	notes: string;
}

// What gets stored. occurredAt is a UTC ISO string.
export interface TransactionValues {
	merchant: string | null;
	category: string;
	amountCents: number;
	direction: Direction;
	occurredAt: string;
	notes: string | null;
}

export type FormErrors = Partial<Record<keyof TransactionForm, string>>;

export type FormResult =
	| { ok: true; values: TransactionValues }
	| { ok: false; errors: FormErrors };

const MAX_AMOUNT_CENTS = 999_999_999;
const MAX_MERCHANT_LENGTH = 200;
const MAX_NOTES_LENGTH = 1000;

export function validateForm(raw: unknown): FormResult {
	const fields: Partial<Record<string, unknown>> =
		typeof raw === "object" && raw !== null ? { ...raw } : {};
	// Anything that isn't text counts as empty. Postgres text can't store NUL.
	const text = (name: keyof TransactionForm): string => {
		const value = fields[name];
		return typeof value === "string" ? value.replaceAll("\0", "").trim() : "";
	};

	const errors: FormErrors = {};

	const merchant = text("merchant");
	if (merchant.length > MAX_MERCHANT_LENGTH)
		errors.merchant = "Keep the merchant to 200 characters";

	const category = text("category");
	if (!category) errors.category = "Pick a category";

	const amountCents = parseDollars(text("amount"));
	if (!amountCents) errors.amount = "Enter an amount above 0, like 12.30";
	else if (amountCents > MAX_AMOUNT_CENTS)
		errors.amount = "Amounts can be up to 9,999,999.99";

	const direction = DIRECTIONS.find((d) => d === text("direction"));
	if (!direction) errors.direction = "Pick money out or money in";

	const occurredAt = fromSgtInput(text("occurredAt"));
	if (!occurredAt) errors.occurredAt = "Enter a date and time";

	const notes = text("notes");
	if (notes.length > MAX_NOTES_LENGTH)
		errors.notes = "Keep notes to 1,000 characters";

	// The first three repeat checks above so TypeScript knows they are set.
	if (
		!amountCents ||
		!direction ||
		!occurredAt ||
		Object.keys(errors).length > 0
	)
		return { ok: false, errors };

	return {
		ok: true,
		values: {
			merchant: merchant || null,
			category,
			amountCents,
			direction,
			occurredAt,
			notes: notes || null,
		},
	};
}
