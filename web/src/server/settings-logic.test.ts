import { expect, test } from "vitest";
import {
	parseAlias,
	parseAliasKey,
	parseCategoryChange,
	parseTokenName,
} from "./settings-logic";

test("a token's name is trimmed, 1 to 50 characters", () => {
	expect(parseTokenName({ name: "  iPhone " })).toEqual({ name: "iPhone" });
	expect(parseTokenName({ name: "a".repeat(50) }).name).toHaveLength(50);
	for (const name of ["", "  ", "a".repeat(51), "a\0b", 5, undefined])
		expect(() => parseTokenName({ name })).toThrow("Invalid request");
	expect(() => parseTokenName(null)).toThrow("Invalid request");
});

const key = { rawName: "KOUFU", version: "2026-12-01 00:00:00.123456+00" };

test("an alias's name is trimmed, 1 to 200 characters", () => {
	const input = { ...key, merchant: " Koufu ", category: "Food" };
	expect(parseAlias(input)).toEqual({
		...key,
		merchant: "Koufu",
		category: "Food",
	});
	for (const bad of [
		{ merchant: " " },
		{ merchant: "a".repeat(201) },
		{ merchant: "a\0" },
		{ category: "" },
		{ category: 5 },
		{ rawName: "" },
		{ version: "now()" },
	])
		expect(() => parseAlias({ ...input, ...bad })).toThrow("Invalid request");
	expect(parseAliasKey(input)).toEqual(key);
});

test("a category change keeps the original as it was", () => {
	const value = { name: "Pets", type: "expense", description: "Vets." };
	const original = { ...value, description: " old\ntext " };
	expect(parseCategoryChange({ original, value })).toEqual({ original, value });
	for (const bad of [
		{ original, value: { ...value, name: "" } },
		{ original: { ...original, type: "x" }, value },
		{ original: { ...original, name: 5 }, value },
		{ value },
		null,
	])
		expect(() => parseCategoryChange(bad)).toThrow("Invalid request");
});
