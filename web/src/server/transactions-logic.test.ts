import { expect, test } from "vitest";
import {
	pageMonths,
	parseCreate,
	parseKey,
	parsePageSearch,
	parseSave,
} from "./transactions-logic";

const id = "0190a000-0000-7000-8000-000000000001";
const version = "2026-12-23 10:00:00.123456+00";

test.each([
	[
		["2026-11", "2026-10"],
		["2026-12", "2026-11", "2026-10"],
	],
	[
		["2026-12", "2026-11"],
		["2026-12", "2026-11"],
	],
	[
		["2027-01", "2026-11"],
		["2027-01", "2026-12", "2026-11"],
	],
	[[], ["2026-12"]],
])("pageMonths(%j) includes the current month once, in order", (months, want) =>
	expect(pageMonths(months, "2026-12")).toEqual(want));

test("parsePageSearch keeps valid filters", () =>
	expect(
		parsePageSearch({ month: "2026-11", category: "Food", merchant: " kun " }),
	).toEqual({ month: "2026-11", category: "Food", merchant: "kun" }));

test.each([
	undefined,
	null,
	"x",
	{},
	{ month: "2026-13", category: "", merchant: 5 },
])("parsePageSearch(%j) is no filter", (raw) =>
	expect(parsePageSearch(raw)).toEqual({
		month: null,
		category: undefined,
		merchant: undefined,
	}));

test("parsePageSearch cuts a very long merchant filter", () =>
	expect(parsePageSearch({ merchant: "a".repeat(5000) }).merchant).toHaveLength(
		200,
	));

test("parseKey takes the id and version", () =>
	expect(parseKey({ id, version, user_id: "someone" })).toEqual({
		id,
		version,
	}));

test.each([
	null,
	{},
	{ id: "1", version },
	{ id: "", version },
	{ id: null, version },
	{ id: {}, version },
	{ id: `${id}'`, version },
	{ id },
	{ id, version: "yesterday" },
	{ id, version: `${version}; x` },
])("parseKey(%j) is refused", (raw) =>
	expect(() => parseKey(raw)).toThrow(/^Invalid request$/));

test("parseSave only remembers when told to with a real true", () => {
	const form = { merchant: "x" };
	expect(parseSave({ id, version, form, remember: true }).remember).toBe(true);
	expect(parseSave({ id, version, form, remember: "no" }).remember).toBe(false);
	expect(parseSave({ id, version, form }).remember).toBe(false);
});

test("parseCreate needs an id", () => {
	expect(parseCreate({ id, form: {} })).toEqual({ id, form: {} });
	expect(() => parseCreate({ form: {} })).toThrow(/^Invalid request$/);
});
