import { isRedirect, redirect } from "@tanstack/react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { DATABASE_ERROR, runAsUser } from "./data-fn";
import { UnauthorizedError } from "./session";

const signedIn = async () => "u1";
const log = vi.spyOn(console, "error");

beforeEach(() => {
	log.mockImplementation(() => {});
});
afterEach(() => {
	log.mockReset();
});

const caught = (promise: Promise<unknown>) =>
	promise.then(
		() => {
			throw new Error("expected a rejection");
		},
		(e: unknown) => e,
	);

test("work gets the session's user id", async () =>
	expect(await runAsUser(signedIn, async (id) => `hello ${id}`)).toBe(
		"hello u1",
	));

test("signed out: goes to login and back, and never runs the work", async () => {
	const work = vi.fn();
	const error = await caught(
		runAsUser(
			async () => {
				throw new UnauthorizedError();
			},
			work,
			() => "/review",
		),
	);
	expect(isRedirect(error)).toBe(true);
	expect(error).toMatchObject({
		options: { to: "/login", search: { redirect: "/review" } },
	});
	expect(work).not.toHaveBeenCalled();
	expect(log).not.toHaveBeenCalled();
});

test("a redirect from the work passes through", async () => {
	const to = redirect({ to: "/" });
	const error = await caught(
		runAsUser(signedIn, async () => {
			throw to;
		}),
	);
	expect(error).toBe(to);
});

const failures: [string, Error, string][] = [
	[
		"connection",
		Object.assign(new Error("connect ECONNREFUSED ep-secret.neon.tech:5432"), {
			code: "ECONNREFUSED",
		}),
		"ECONNREFUSED",
	],
	[
		"query",
		Object.assign(new Error('invalid input: "SECRET MERCHANT"'), {
			code: "22P02",
			detail: "SECRET MERCHANT",
		}),
		"22P02",
	],
	["bug", new TypeError("cannot read secret of undefined"), "TypeError"],
];

test.each(
	failures,
)("%s failure: the browser and the log see no details", async (_name, failure, logged) => {
	const error = await caught(
		runAsUser(signedIn, async () => {
			throw failure;
		}),
	);
	// The framework sends message to the browser.
	expect(error).toBeInstanceOf(Error);
	expect((error as Error).message).toBe(DATABASE_ERROR);
	expect((error as Error).cause).toBeUndefined();
	const lines = log.mock.calls.flat().join("\n");
	expect(lines).toContain(logged);
	expect(lines).not.toMatch(/secret/i);
});

test("a failed session lookup is hidden the same way", async () => {
	const error = await caught(
		runAsUser(
			async () => {
				throw new Error("getaddrinfo ENOTFOUND ep-secret.neon.tech");
			},
			async () => "x",
		),
	);
	expect((error as Error).message).toBe(DATABASE_ERROR);
	expect(log.mock.calls.flat().join("\n")).not.toMatch(/secret/i);
});
