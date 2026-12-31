// What the transactions server functions do, apart from the session. Kept out of transactions.ts
// because routes import that file, and helpers exported beside a server function can end up in the
// browser bundle.

import type postgres from "postgres";
import { currentMonth, type Month, parseMonth } from "../lib/sgt";
import {
	type FormErrors,
	type TransactionForm,
	validateForm,
} from "../lib/transaction-form";
import { isMissingCategory } from "./db/errors";
import {
	addTransaction,
	type CategoryRow,
	type Conflict,
	listCategories,
	listMonths,
	listTransactions,
	type TransactionRow,
	updateTransaction,
} from "./db/transactions";

export interface PageSearch {
	month: Month | null;
	category: string | undefined;
	merchant: string | undefined;
}

export interface TransactionsPage {
	month: Month;
	months: Month[];
	categories: CategoryRow[];
	rows: TransactionRow[];
}

export interface TransactionKey {
	id: string;
	version: string;
}

export interface SaveInput extends TransactionKey {
	form: TransactionForm;
	remember: boolean;
}

export interface CreateInput {
	id: string;
	form: TransactionForm;
	// Only the chat sends one: the form is for SGD.
	currency?: string;
}

type Invalid = { result: "invalid"; errors: FormErrors };
export type SaveResult = { result: "saved" | Conflict } | Invalid;

const UUID = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i;
// timestamptz as Postgres prints it, e.g. 2026-12-23 10:00:00.123456+00
const VERSION =
	/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}(\.\d{1,6})?[+-]\d{2}(:\d{2})?$/;
const MAX_FILTER_LENGTH = 200;

// --- Input checks. The types above describe what our page sends; these check what arrived. ---

export function fields(raw: unknown): Record<string, unknown> {
	return typeof raw === "object" && raw !== null ? { ...raw } : {};
}

function matching(value: unknown, pattern: RegExp): string {
	if (typeof value !== "string" || !pattern.test(value))
		throw new Error("Invalid request");
	return value;
}

export function parseId(raw: unknown): string {
	return matching(raw, UUID);
}

export function parseVersion(raw: unknown): string {
	return matching(raw, VERSION);
}

export function parseKey(raw: unknown): TransactionKey {
	const { id, version } = fields(raw);
	return { id: parseId(id), version: parseVersion(version) };
}

// form stays unchecked here: validateForm takes anything and reports errors by field.
export function parseSave(raw: unknown): SaveInput {
	const { form, remember } = fields(raw);
	return {
		...parseKey(raw),
		form: form as TransactionForm,
		remember: remember === true,
	};
}

export function parseCreate(raw: unknown): CreateInput {
	const { id, form, currency } = fields(raw);
	if (
		currency !== undefined &&
		!(typeof currency === "string" && /^[A-Z]{3}$/.test(currency))
	)
		throw new Error("Invalid request");
	return { id: parseId(id), form: form as TransactionForm, currency };
}

// Search text from the iPhone app. One character would match nearly everything.
export function parseSearchText(raw: unknown): string {
	const { text } = fields(raw);
	const clean =
		typeof text === "string"
			? text.replaceAll("\0", "").trim().slice(0, MAX_FILTER_LENGTH)
			: "";
	if (clean.length < 2) throw new Error("Invalid request");
	return clean;
}

// Filters come from the URL, so a bad one is ignored rather than refused.
export function parsePageSearch(raw: unknown): PageSearch {
	const { month, category, merchant } = fields(raw);
	const text = (value: unknown) =>
		typeof value === "string"
			? value.replaceAll("\0", "").trim().slice(0, MAX_FILTER_LENGTH) ||
				undefined
			: undefined;
	return {
		month: parseMonth(month),
		category: text(category),
		merchant: text(merchant),
	};
}

// --- Work ---

// The month picker's options, newest first, always with the current month.
export function pageMonths(months: Month[], current: Month): Month[] {
	return [...new Set([...months, current])].sort().reverse();
}

export async function loadPage(
	sql: postgres.Sql,
	userId: string,
	search: PageSearch,
	now: Date,
): Promise<TransactionsPage> {
	const current = currentMonth(now);
	const month = search.month ?? current;
	const [months, categories, rows] = await Promise.all([
		listMonths(sql, userId),
		listCategories(sql),
		listTransactions(sql, userId, { ...search, month }),
	]);
	// The chosen month stays an option when it is empty, e.g. after deleting its last row.
	return {
		month,
		months: pageMonths([...months, month], current),
		categories,
		rows,
	};
}

export async function saveFromForm(
	sql: postgres.Sql,
	userId: string,
	{ id, version, form, remember }: SaveInput,
): Promise<SaveResult> {
	const checked = validateForm(form);
	if (!checked.ok) return { result: "invalid", errors: checked.errors };
	return orMissingCategory(async () => ({
		result: await updateTransaction(
			sql,
			userId,
			id,
			version,
			checked.values,
			remember,
		),
	}));
}

export async function createFromForm(
	sql: postgres.Sql,
	userId: string,
	{ id, form, currency }: CreateInput,
): Promise<SaveResult> {
	const checked = validateForm(form);
	if (!checked.ok) return { result: "invalid", errors: checked.errors };
	return orMissingCategory(async () => ({
		result: await addTransaction(sql, userId, id, checked.values, currency),
	}));
}

async function orMissingCategory<T>(
	write: () => Promise<T>,
): Promise<T | Invalid> {
	try {
		return await write();
	} catch (e) {
		if (isMissingCategory(e))
			return { result: "invalid", errors: { category: "Pick a category" } };
		throw e;
	}
}
