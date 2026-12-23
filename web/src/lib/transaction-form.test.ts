import { expect, test } from "vitest";
import { type TransactionForm, validateForm } from "./transaction-form";

const valid: TransactionForm = {
	merchant: " Ya Kun ",
	category: "Food",
	amount: "12.30",
	direction: "outflow",
	occurredAt: "2026-12-22T10:42",
	notes: " breakfast ",
};

test("a valid form becomes trimmed values", () =>
	expect(validateForm(valid)).toEqual({
		ok: true,
		values: {
			merchant: "Ya Kun",
			category: "Food",
			amountCents: 1230,
			direction: "outflow",
			occurredAt: "2026-12-22T02:42:00.000Z",
			notes: "breakfast",
		},
	}));

test("blank merchant and notes become null", () =>
	expect(validateForm({ ...valid, merchant: "  ", notes: "" })).toMatchObject({
		ok: true,
		values: { merchant: null, notes: null },
	}));

test("limits are inclusive", () =>
	expect(
		validateForm({
			...valid,
			merchant: "a".repeat(200),
			notes: "a".repeat(1000),
			amount: "9,999,999.99",
		}).ok,
	).toBe(true));

test.each([
	["category", "", "Pick a category"],
	["category", "  ", "Pick a category"],
	["amount", "abc", "Enter an amount above 0, like 12.30"],
	["amount", "0", "Enter an amount above 0, like 12.30"],
	["amount", "10000000", "Amounts can be up to 9,999,999.99"],
	["occurredAt", "", "Enter a date and time"],
	["direction", "sideways", "Pick money out or money in"],
	["merchant", "a".repeat(201), "Keep the merchant to 200 characters"],
	["notes", "a".repeat(1001), "Keep notes to 1,000 characters"],
])("%s: only that field gets an error", (field, value, message) =>
	expect(validateForm({ ...valid, [field]: value })).toEqual({
		ok: false,
		errors: { [field]: message },
	}));

test("every bad field is reported at once", () => {
	const result = validateForm({ ...valid, category: "", amount: "" });
	expect(result).toMatchObject({
		ok: false,
		errors: { category: expect.any(String), amount: expect.any(String) },
	});
});

// The server gets whatever the caller posts, not necessarily a form.
test.each([
	null,
	undefined,
	"x",
	1,
	[],
	{},
	{ ...valid, amount: 12 },
])("%j is refused without throwing", (raw) =>
	expect(validateForm(raw).ok).toBe(false));

// Postgres text can't hold NUL, so it would be a database error rather than a field error.
test("a NUL character is dropped", () =>
	expect(validateForm({ ...valid, merchant: "Ya\u0000 Kun" })).toMatchObject({
		values: { merchant: "Ya Kun" },
	}));
