// The transactions page's filters, kept in the URL so reload, Back and bookmarks work.

import { type Month, parseMonth } from "./sgt";

export interface TransactionsSearch {
	month?: Month;
	category?: string;
	merchant?: string;
}

export function parseTransactionsSearch(
	raw: Record<string, unknown>,
): TransactionsSearch {
	const search: TransactionsSearch = {};
	const month = parseMonth(raw.month);
	const category = text(raw.category);
	const merchant = text(raw.merchant);
	if (month) search.month = month;
	if (category) search.category = category;
	if (merchant) search.merchant = merchant;
	return search;
}

// The month isn't counted: there is always one.
export function hasFilters(search: TransactionsSearch): boolean {
	return Boolean(search.category || search.merchant);
}

// The router reads ?merchant=50 as the number 50.
function text(value: unknown): string {
	return typeof value === "string" || typeof value === "number"
		? String(value).trim()
		: "";
}
