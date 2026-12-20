import { describe, expect, test } from "vitest";
import { normalizeUsername, validatePassword } from "./set-password-lib";

describe("validatePassword", () => {
	test("password too short", () =>
		expect(validatePassword("a".repeat(11))).not.toBeNull());
	test("password ok", () =>
		expect(validatePassword("a".repeat(12))).toBeNull());
	test("password at max ok", () =>
		expect(validatePassword("a".repeat(128))).toBeNull());
	test("password too long", () =>
		expect(validatePassword("a".repeat(129))).not.toBeNull());
	test("error never contains the password", () => {
		const pw = "short-secret";
		expect(validatePassword(pw.slice(0, 11))).not.toContain("short-secre");
	});
});

describe("normalizeUsername", () => {
	test("username lowercased, display keeps case", () =>
		expect(normalizeUsername("  JunJie ")).toEqual({
			username: "junjie",
			displayUsername: "JunJie",
		}));
	test("allows digits, underscore and dot", () =>
		expect(normalizeUsername("j_j.1998").username).toBe("j_j.1998"));
	test.each([
		"ab",
		"has space",
		"x".repeat(31),
		"semi;colon",
		"",
	])("rejects %j", (u) => expect(() => normalizeUsername(u)).toThrow());
});
