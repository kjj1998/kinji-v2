import { expect, test } from "vitest";
import type { TransactionRow } from "../server/db/transactions";
import {
	categoryOptions,
	formFromRow,
	isChanged,
	newForm,
	offersRemember,
} from "./transaction-drawer";
import { validateForm } from "./transaction-form";

const row: TransactionRow = {
	id: "0190a000-0000-7000-8000-000000000001",
	occurredAt: "2026-12-22T02:42:37.000Z",
	merchantRaw: "SHOPEE SG MP",
	merchant: "Shopee",
	amountCents: 123456,
	currency: "SGD",
	direction: "outflow",
	category: "Shopping",
	card: null,
	status: "provisional",
	llmCategory: null,
	notes: null,
	version: "2026-12-23 10:00:00.123456+00",
};
const form = formFromRow(row);

test("a row fills the form, in SGT and dollars", () => {
	expect(form).toEqual({
		merchant: "Shopee",
		category: "Shopping",
		amount: "1234.56",
		direction: "outflow",
		occurredAt: "2026-12-22T10:42",
		notes: "",
	});
	expect(validateForm(form)).toMatchObject({
		ok: true,
		values: { amountCents: 123456, notes: null },
	});
});

test("missing values are blank", () =>
	expect(formFromRow({ ...row, merchant: null, category: null })).toMatchObject(
		{ merchant: "", category: "" },
	));

test("a new form is money out, now, in SGT", () =>
	expect(newForm(new Date("2026-12-23T16:30:59Z"))).toEqual({
		merchant: "",
		category: "",
		amount: "",
		direction: "outflow",
		occurredAt: "2026-12-24T00:30",
		notes: "",
	}));

test("isChanged compares every field", () => {
	expect(isChanged(form, { ...form })).toBe(false);
	for (const key of Object.keys(form))
		expect(isChanged(form, { ...form, [key]: "other" })).toBe(true);
});

test("remember is offered when the merchant or category changed", () => {
	expect(offersRemember(row, { ...form, merchant: "Shopee SG" })).toBe(true);
	expect(offersRemember(row, { ...form, category: "Food" })).toBe(true);
	expect(offersRemember(row, form)).toBe(false);
	expect(offersRemember(row, { ...form, amount: "1", notes: "x" })).toBe(false);
	// Only spaces changed.
	expect(offersRemember(row, { ...form, merchant: "Shopee " })).toBe(false);
});

test("remember is not offered when it couldn't work", () => {
	const edited = { ...form, merchant: "Aunty Tan", category: "Food" };
	expect(offersRemember({ ...row, merchantRaw: null }, edited)).toBe(false);
	expect(offersRemember({ ...row, merchantRaw: "GRAB*A1" }, edited)).toBe(
		false,
	);
	expect(offersRemember(row, { ...edited, category: "" })).toBe(false);
});

test("categories are grouped by type, spending first, empty groups left out", () =>
	expect(
		categoryOptions([
			{ name: "Food", type: "expense" },
			{ name: "Income", type: "income" },
			{ name: "Transfer", type: "transfer" },
			{ name: "Travel", type: "expense" },
		]),
	).toEqual([
		{ group: "Spending", items: ["Food", "Travel"] },
		{ group: "Income", items: ["Income"] },
		{ group: "Transfers", items: ["Transfer"] },
	]));
