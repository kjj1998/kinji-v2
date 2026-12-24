import { expect, test } from "vitest";
import { returnPath, safeRedirect } from "./redirect";

test.each([
	["/transactions", "/transactions"],
	["/review?x=1", "/review?x=1"],
	["/transactions?q=a#top", "/transactions?q=a#top"],
	[undefined, "/"],
	["", "/"],
	["//evil.com", "/"],
	["https://evil.com", "/"],
	["/\\evil.com", "/"],
	["\\\\evil.com", "/"],
	["javascript:alert(1)", "/"],
	["/login", "/"],
	["/login?redirect=/x", "/"],
	["transactions", "/"],
])("safeRedirect(%j) = %j", (input, want) =>
	expect(safeRedirect(input)).toBe(want));

test.each([
	["https://kinji.dev/review", "/review"],
	[
		"https://kinji.dev/transactions?month=2026-11&merchant=a%26b",
		"/transactions?month=2026-11&merchant=a%26b",
	],
	["https://evil.com/review", "/"],
	["https://kinji.dev.evil.com/review", "/"],
	["https://kinji.dev//evil.com", "/"],
	["https://kinji.dev/login?redirect=/review", "/"],
	["garbage", "/"],
	[null, "/"],
])("after login, a request from %j returns to %j", (referer, path) =>
	expect(returnPath(referer, "kinji.dev")).toBe(path));

test("no host to compare with: returns to the start", () =>
	expect(returnPath("https://kinji.dev/review", null)).toBe("/"));

// new URL() collapses the dots, which leaves "//evil.com".
test.each([
	"/.//evil.com",
	"/x/..//evil.com",
	"/%2e//evil.com",
	"/./\\evil.com",
])("%j can't turn into another site", (target) =>
	expect(safeRedirect(target)).toBe("/"));
