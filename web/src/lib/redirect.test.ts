import { expect, test } from "vitest";
import { safeRedirect } from "./redirect";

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
