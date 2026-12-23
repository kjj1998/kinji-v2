import { expect, test } from "vitest";
import {
	currentMonth,
	formatSgt,
	fromSgtInput,
	monthLabel,
	monthRange,
	parseMonth,
	toSgtInput,
} from "./sgt";

test.each([
	["2026-12", "2026-11-30T16:00:00.000Z", "2026-12-31T16:00:00.000Z"],
	["2027-01", "2026-12-31T16:00:00.000Z", "2027-01-31T16:00:00.000Z"],
	["2028-02", "2028-01-31T16:00:00.000Z", "2028-02-29T16:00:00.000Z"],
])("monthRange(%s)", (month, start, end) => {
	const range = monthRange(month);
	expect(range.start.toISOString()).toBe(start);
	expect(range.end.toISOString()).toBe(end);
});

test("the month changes at midnight SGT", () => {
	expect(currentMonth(new Date("2026-11-30T16:00:00.000Z"))).toBe("2026-12");
	expect(currentMonth(new Date("2026-11-30T15:59:59.999Z"))).toBe("2026-11");
});

test("parseMonth", () => {
	expect(parseMonth("2026-12")).toBe("2026-12");
	expect(parseMonth("2026-01")).toBe("2026-01");
	for (const bad of [
		"2026-13",
		"2026-00",
		"2026-1",
		"0000-01",
		"x",
		"",
		undefined,
		null,
		202612,
	])
		expect(parseMonth(bad)).toBeNull();
});

test("monthLabel", () => expect(monthLabel("2026-12")).toBe("December 2026"));

test("the date input is SGT", () => {
	expect(fromSgtInput("2026-12-22T00:30")).toBe("2026-12-21T16:30:00.000Z");
	expect(toSgtInput("2026-12-21T16:30:00.000Z")).toBe("2026-12-22T00:30");
	// Seconds are dropped, not rounded.
	expect(toSgtInput("2026-12-21T16:30:59.999Z")).toBe("2026-12-22T00:30");
});

test.each([
	"2026-02-30T10:00",
	"2026-12-22T24:00",
	"2026-12-22T10:60",
	"2026-12-22",
	"2026-12-22T10:42Z",
	"0000-01-01T00:00",
	"",
	"garbage",
])("fromSgtInput(%j) is refused", (input) =>
	expect(fromSgtInput(input)).toBeNull());

test("formatSgt matches the bot's cards", () => {
	expect(formatSgt("2026-12-22T02:42:00Z")).toBe("Tue 22 Dec, 10:42");
	expect(formatSgt("2026-11-20T04:00:00Z")).toBe("Fri 20 Nov, 12:00");
	expect(formatSgt("2026-12-31T16:05:00Z")).toBe("Fri 1 Jan, 00:05");
});
