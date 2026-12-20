import { expect, test } from "vitest";
import { parseInt8 } from "./client";

test("parses int8", () => {
	expect(parseInt8("0")).toBe(0);
	expect(parseInt8("123456")).toBe(123456);
	expect(parseInt8("-5")).toBe(-5);
	expect(parseInt8("9007199254740991")).toBe(Number.MAX_SAFE_INTEGER);
});

test("rejects unsafe int8", () => {
	expect(() => parseInt8("9007199254740993")).toThrow();
	expect(() => parseInt8("-9007199254740993")).toThrow();
});
