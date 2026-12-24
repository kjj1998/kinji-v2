import { expect, test } from "vitest";
import {
	cannotDelete,
	recountText,
	usage,
	validateCategory,
} from "./category-form";

const form = { name: "Pets", type: "expense", description: "Vets and food." };
const check = (change: object, others: string[] = []) =>
	validateCategory({ ...form, ...change }, others);
const errorsOf = (change: object, others: string[] = []) => {
	const result = check(change, others);
	return result.ok ? {} : result.errors;
};

test("spaces and line breaks are tidied", () =>
	expect(check({ name: "  Pet \t care ", description: " a\n\nb " })).toEqual({
		ok: true,
		value: { name: "Pet care", type: "expense", description: "a b" },
	}));

test("a name is up to 23 bytes, not characters", () => {
	expect(errorsOf({ name: "a".repeat(23) })).toEqual({});
	expect(errorsOf({ name: "a".repeat(24) })).toHaveProperty("name");
	expect(errorsOf({ name: `${"a".repeat(21)}é` })).toEqual({});
	expect(errorsOf({ name: `${"a".repeat(22)}é` })).toHaveProperty("name");
});

test.each(["", "  ", "a:b", 5, undefined])("name %j is refused", (name) =>
	expect(errorsOf({ name })).toHaveProperty("name"));

test("names that differ in capitals or spaces are the same", () => {
	expect(errorsOf({ name: "food " }, ["Food"])).toEqual({
		name: "You already have Food",
	});
	expect(errorsOf({ name: "Foods" }, ["Food"])).toEqual({});
});

test("type and description", () => {
	expect(errorsOf({ type: "spending" })).toHaveProperty("type");
	expect(errorsOf({ description: "a".repeat(300) })).toEqual({});
	expect(errorsOf({ description: "a".repeat(301) })).toHaveProperty(
		"description",
	);
	expect(errorsOf({ description: " " })).toHaveProperty("description");
	expect(validateCategory(null, []).ok).toBe(false);
});

const used = { name: "Pets", payments: 0, merchants: 0, guesses: 0 };

test("usage", () => {
	expect(usage(used)).toBe("Not used yet");
	expect(usage({ ...used, payments: 1 })).toBe("1 payment");
	expect(usage({ ...used, payments: 1200, merchants: 2 })).toBe(
		"1,200 payments, 2 remembered merchants",
	);
	// Shown as unused in the list, but it still can't be deleted.
	expect(usage({ ...used, guesses: 3 })).toBe("0 payments");
});

test("why a category can't be deleted", () => {
	expect(cannotDelete(used)).toBeNull();
	expect(cannotDelete({ ...used, payments: 2, merchants: 1 })).toBe(
		"Pets can't be deleted: it's used by 2 payments and 1 remembered merchant. Move them to another category first, or rename it.",
	);
	expect(cannotDelete({ ...used, guesses: 1 })).toBe(
		"Pets can't be deleted: it was the AI's first pick for 1 payment, and Kinji keeps that record. You can rename it instead.",
	);
	expect(cannotDelete({ ...used, payments: 1, guesses: 1 })).toContain(
		"You can rename it instead.",
	);
});

test.each([
	["expense", 2, "2 payments, past months included, will count as spending."],
	["income", 1, "1 payment, past months included, will count as income."],
	[
		"credit",
		2,
		"2 payments, past months included, will count toward net savings only.",
	],
	[
		"transfer",
		2,
		"2 payments, past months included, will no longer count in any total.",
	],
] as const)("changing the type to %s", (type, payments, text) =>
	expect(recountText(type, payments)).toBe(text));
