import { expect, test } from "vitest";
import { loginErrorMessage } from "./login";

test.each([
	{ code: "INVALID_USERNAME_OR_PASSWORD" },
	{ code: "USER_NOT_FOUND" },
	{ status: 401, message: "Invalid username or password" },
	new Error("boom"),
	undefined,
	null,
])("generic message for %j", (e) =>
	expect(loginErrorMessage(e)).toBe("Wrong username or password"));

test("rate limited", () =>
	expect(loginErrorMessage({ status: 429 })).toBe(
		"Too many attempts. Try again in a minute.",
	));
