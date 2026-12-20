import { describe, expect, test } from "vitest";
import { requireUserId, UnauthorizedError } from "./session";

describe("requireUserId", () => {
	test("returns user id", async () =>
		expect(await requireUserId(async () => ({ user: { id: "u1" } }))).toBe(
			"u1",
		));

	test("no session throws UnauthorizedError", async () =>
		await expect(requireUserId(async () => null)).rejects.toBeInstanceOf(
			UnauthorizedError,
		));
});
