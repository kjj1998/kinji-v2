import { expect, test } from "vitest";
import { hasFilters, parseTransactionsSearch } from "./transactions-search";

test("keeps text filters", () => {
	const search = { month: "2026-11", category: "Food", merchant: "ya kun" };
	expect(parseTransactionsSearch({ ...search, other: "x" })).toEqual(search);
});

// The router reads ?merchant=50 as the number 50.
test("a number is still text", () =>
	expect(parseTransactionsSearch({ merchant: 50 })).toEqual({
		merchant: "50",
	}));

// Leaving empty keys out keeps the URL clean.
test("blank, bad and missing values are left out", () => {
	const search = parseTransactionsSearch({
		month: "2026-13",
		category: "",
		merchant: { a: 1 },
	});
	expect(Object.keys(search)).toEqual([]);
});

test("hasFilters ignores the month", () => {
	expect(hasFilters({ month: "2026-11" })).toBe(false);
	expect(hasFilters({ category: "Food" })).toBe(true);
	expect(hasFilters({ merchant: "x" })).toBe(true);
});
