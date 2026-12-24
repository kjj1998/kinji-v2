import { expect, test } from "vitest";
import { parseTokenName } from "./settings-logic";

test("a token's name is trimmed, 1 to 50 characters", () => {
	expect(parseTokenName({ name: "  iPhone " })).toEqual({ name: "iPhone" });
	expect(parseTokenName({ name: "a".repeat(50) }).name).toHaveLength(50);
	for (const name of ["", "  ", "a".repeat(51), "a\0b", 5, undefined])
		expect(() => parseTokenName({ name })).toThrow("Invalid request");
	expect(() => parseTokenName(null)).toThrow("Invalid request");
});
