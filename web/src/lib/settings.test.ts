import { expect, test } from "vitest";
import { matchesFilter, parseTab } from "./settings";

test.each([
	["", true],
	["  ", true],
	["koufu", true],
	["PTE", true],
	["food", true],
	[" Koufu ", true],
	["grab", false],
])("filter %j", (filter, matches) =>
	expect(
		matchesFilter(
			{ merchant: "Koufu", rawName: "KOUFU PTE LTD", category: "Food" },
			filter,
		),
	).toBe(matches));

test("an unknown tab is the first", () => {
	expect(parseTab("merchants")).toBe("merchants");
	expect(parseTab("banana")).toBe("tokens");
	expect(parseTab(undefined)).toBe("tokens");
});
