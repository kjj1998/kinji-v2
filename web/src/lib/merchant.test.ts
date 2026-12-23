import { expect, test } from "vitest";
import { canRemember, normalizeRawName } from "./merchant";

// Same cases as lambdas/internal/merchant/normalize_test.go: both must build the same alias key.
test.each([
	["already normal", "SHOPEE SG MP", "SHOPEE SG MP"],
	["lowercase", "shopee sg mp", "SHOPEE SG MP"],
	["repeated inner spaces keep one", "SHOPEE  SG   MP", "SHOPEE SG MP"],
	["leading and trailing whitespace", "  SHOPEE SG MP \n", "SHOPEE SG MP"],
	["tabs and newlines inside", "SHOPEE\tSG\nMP", "SHOPEE SG MP"],
	["word breaks kept: AB C", "ab c", "AB C"],
	["word breaks kept: A BC", "a bc", "A BC"],
	["empty", "", ""],
	["whitespace only", " \t\n ", ""],
	// Where plain JS trim/toUpperCase would differ from Go.
	["non-breaking space", "a\u00a0b", "A B"],
	["next line (U+0085)", "a\u0085b", "A B"],
	["byte order mark is not a space", "a\ufeffb", "A\ufeffB"],
	["sharp s has no one-letter capital", "straße", "STRAßE"],
	["accents", "café", "CAFÉ"],
])("normalizeRawName: %s", (_name, input, want) =>
	expect(normalizeRawName(input)).toBe(want));

test.each([
	null,
	"",
	"  ",
	"GRAB*123",
	"grab*x",
	" Grab*A-1 ",
])("can't remember %j", (raw) => expect(canRemember(raw)).toBe(false));

test.each(["GRAB", "GRABFOOD", "SHOPEE SG MP"])("can remember %j", (raw) =>
	expect(canRemember(raw)).toBe(true));
