import { expect, test } from "vitest";
import { TRANSACTION_STATUSES } from "../server/db/enums";
import { merchantName, signedAmount, statusLabel } from "./transaction-display";

test.each([
	["Ya Kun", "YA KUN KAYA", "Ya Kun"],
	[null, "YA KUN KAYA", "YA KUN KAYA"],
	["  ", "YA KUN KAYA", "YA KUN KAYA"],
	[null, null, null],
	["", " ", null],
])("merchantName(%j, %j) = %j", (merchant, merchantRaw, want) =>
	expect(merchantName({ merchant, merchantRaw })).toBe(want));

test("only money in gets a sign", () => {
	const row = { amountCents: 123456, currency: "SGD" };
	expect(signedAmount({ ...row, direction: "outflow" })).toBe("$1,234.56");
	expect(signedAmount({ ...row, direction: "inflow" })).toBe("+$1,234.56");
});

test("every status has a readable label", () =>
	expect(TRANSACTION_STATUSES.map(statusLabel)).toEqual([
		"Recorded",
		"Confirmed",
		"Flagged",
		"Needs review",
	]));
