import { expect, test } from "vitest";
import {
	formatAmount,
	formatDollars,
	formatWholeDollars,
	parseDollars,
} from "./money";

test.each([
	["12.30", 1230],
	["12", 1200],
	["12.3", 1230],
	["0.07", 7],
	["0.29", 29], // 0.29 * 100 is 28.999… in floats
	["0", 0],
	["$5", 500],
	[" $1,234.56 ", 123456],
	["1234567.89", 123456789],
])("parseDollars(%j) = %d", (input, want) =>
	expect(parseDollars(input)).toBe(want));

test.each([
	"",
	"abc",
	"1.234",
	"-5",
	"1e3",
	"1,2,3",
	".",
	"5.",
	".5",
	"NaN",
	"$",
	"12 30",
	"99999999999999999999",
])("parseDollars(%j) is refused", (input) =>
	expect(parseDollars(input)).toBeNull());

test.each([
	[123456, "1234.56"],
	[5, "0.05"],
	[0, "0.00"],
])("formatDollars(%d) = %j", (cents, want) => {
	expect(formatDollars(cents)).toBe(want);
	expect(parseDollars(want)).toBe(cents);
});

test.each([
	[123456, "SGD", "$1,234.56"],
	[123456789, "SGD", "$1,234,567.89"],
	[5, "SGD", "$0.05"],
	[1230, "USD", "USD 12.30"],
	[-1230, "SGD", "-$12.30"],
])("formatAmount(%d, %s) = %j", (cents, currency, want) =>
	expect(formatAmount(cents, currency)).toBe(want));

test.each([
	[127240, "$1,272"],
	[127250, "$1,273"],
	[49, "$0"],
	[-49, "$0"],
	[-2050, "-$21"],
])("formatWholeDollars(%i) = %s", (cents, want) =>
	expect(formatWholeDollars(cents)).toBe(want));
