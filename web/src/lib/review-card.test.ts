import { expect, test } from "vitest";
import type { ReviewRow } from "../server/db/review";
import {
	leavingNotice,
	mainAction,
	neighbour,
	offersRememberCategory,
	suggestion,
	waitingLabel,
} from "./review-card";

const row: ReviewRow = {
	id: "a",
	occurredAt: "2026-12-22T10:05:00.000Z",
	merchantRaw: "YA KUN",
	merchant: "Ya Kun",
	amountCents: 560,
	currency: "SGD",
	direction: "outflow",
	category: "Food",
	card: null,
	status: "needs_review",
	llmCategory: "Food",
	notes: null,
	confidence: 0.62,
	version: "v",
};
const uncategorized = { ...row, category: null, confidence: null };

test.each([
	[row, "Suggested: Food (62%)"],
	[{ ...row, confidence: null }, "Suggested: Food"],
	[{ ...uncategorized, confidence: 0.2 }, null],
])("suggestion %#", (given, text) => expect(suggestion(given)).toBe(text));

test("the main button approves until another category is picked", () => {
	expect(mainAction(row, null)).toEqual({ kind: "approve", label: "Approve" });
	expect(mainAction(row, "Food")).toEqual({
		kind: "approve",
		label: "Approve",
	});
	expect(mainAction(row, "Travel")).toEqual({
		kind: "save",
		label: "Save as Travel",
		category: "Travel",
	});
});

test("without a category there is nothing to approve", () => {
	expect(mainAction(uncategorized, null)).toEqual({
		kind: "none",
		label: "Approve",
		reason: "Pick a category first.",
	});
	expect(mainAction(uncategorized, "Food").kind).toBe("save");
});

// Enrich stores 0 when it can't read the amount.
test("an unread amount can't be approved as $0.00", () =>
	expect(mainAction({ ...row, amountCents: 0 }, null)).toEqual({
		kind: "none",
		label: "Approve",
		reason: "No amount. Use Edit to add it.",
	}));

test("remembering is offered for a new category on a merchant that repeats", () => {
	expect(offersRememberCategory(row, "Travel")).toBe(true);
	expect(offersRememberCategory(row, "Food")).toBe(false);
	expect(offersRememberCategory(row, null)).toBe(false);
	expect(offersRememberCategory({ ...row, merchantRaw: null }, "Travel")).toBe(
		false,
	);
	expect(
		offersRememberCategory({ ...row, merchantRaw: "GRAB*A-1" }, "Travel"),
	).toBe(false);
});

test.each([
	[1, "1 payment to review"],
	[3, "3 payments to review"],
])("%i waiting", (n, text) => expect(waitingLabel(n)).toBe(text));

// Where focus goes when the focused card leaves the list.
test.each([
	["the next one", "b", ["a", "c", "d"], "c"],
	["past others that left too", "b", ["a", "d"], "d"],
	["the last one left behind", "d", ["a", "b"], "b"],
	["nowhere when none are left", "b", [], null],
])("neighbour: %s", (_name, left, now, want) =>
	expect(neighbour(left, ["a", "b", "c", "d"], now)).toBe(want));

test.each([
	["Kopi", { how: "done" }, null],
	["Kopi", { how: "gone" }, "This transaction was deleted: Kopi."],
	[
		"Kopi",
		{ how: "reviewed", category: "Food" },
		"Already reviewed: Kopi is saved as Food.",
	],
	["Kopi", { how: "reviewed", category: null }, "Already reviewed: Kopi."],
	[null, { how: "gone" }, "This transaction was deleted: Unknown merchant."],
] as const)("notice when %s leaves (%j)", (name, leaving, text) =>
	expect(leavingNotice(name, leaving)).toBe(text));
