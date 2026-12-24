import { describe, expect, test } from "vitest";
import { loadServerEnv, telegramBotUsername } from "./env";

const ok = {
	DATABASE_URL: "postgres://u:p@h/db",
	BETTER_AUTH_SECRET: "x".repeat(32),
	BETTER_AUTH_URL: "https://example.test",
};

describe("loadServerEnv", () => {
	test("loads valid env", () => {
		expect(loadServerEnv(ok)).toEqual({
			databaseUrl: ok.DATABASE_URL,
			authSecret: ok.BETTER_AUTH_SECRET,
			authUrl: ok.BETTER_AUTH_URL,
		});
	});

	test.each([
		"DATABASE_URL",
		"BETTER_AUTH_SECRET",
		"BETTER_AUTH_URL",
	])("missing %s names it", (k) => {
		expect(() => loadServerEnv({ ...ok, [k]: undefined })).toThrow(k);
	});

	test.each([
		"DATABASE_URL",
		"BETTER_AUTH_SECRET",
	])("placeholder %s rejected", (k) => {
		expect(() => loadServerEnv({ ...ok, [k]: "placeholder" })).toThrow(k);
	});

	test("short secret rejected", () => {
		expect(() => loadServerEnv({ ...ok, BETTER_AUTH_SECRET: "short" })).toThrow(
			"BETTER_AUTH_SECRET",
		);
	});

	test("auth URL must be a URL", () => {
		expect(() =>
			loadServerEnv({ ...ok, BETTER_AUTH_URL: "not a url" }),
		).toThrow("BETTER_AUTH_URL");
	});

	test("errors never contain values", () => {
		const secret = "s3cr3t-but-short";
		expect(() => loadServerEnv({ ...ok, BETTER_AUTH_SECRET: secret })).toThrow(
			expect.objectContaining({
				message: expect.not.stringContaining(secret),
			}),
		);
		const longSecret = "y".repeat(40);
		expect(() =>
			loadServerEnv({
				...ok,
				DATABASE_URL: "placeholder",
				BETTER_AUTH_SECRET: longSecret,
			}),
		).toThrow(
			expect.objectContaining({
				message: expect.not.stringContaining(longSecret),
			}),
		);
		const badUrl = "ftp//user:pw@host";
		expect(() => loadServerEnv({ ...ok, BETTER_AUTH_URL: badUrl })).toThrow(
			expect.objectContaining({
				message: expect.not.stringContaining("pw@host"),
			}),
		);
	});
});

test.each([
	["kinji_bot", "kinji_bot"],
	[" @kinji_bot ", "kinji_bot"],
	["bot", null],
	["kinji bot", null],
	["https://t.me/kinji_bot", null],
	["a".repeat(33), null],
	["", null],
	[undefined, null],
])("bot username %j", (value, expected) =>
	expect(telegramBotUsername({ TELEGRAM_BOT_USERNAME: value })).toBe(expected));
