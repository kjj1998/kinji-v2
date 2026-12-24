import { redirect } from "@tanstack/react-router";
import { expect, test } from "vitest";
import { keepLast } from "./keep-last";

const fails = async () => {
	throw new Error("offline");
};

test("fresh data is not stale", async () =>
	expect(await keepLast().load("a", "enter", async () => ({ n: 1 }))).toEqual({
		n: 1,
		stale: false,
	}));

test("a failed refresh of what is on screen gives it back, marked stale", async () => {
	const last = keepLast<{ n: number }>();
	last.shown("a", { n: 1, stale: false });
	expect(await last.load("a", "stay", fails)).toEqual({ n: 1, stale: true });
});

test("anything else fails as before", async () => {
	const last = keepLast<{ n: number }>();
	await expect(last.load("a", "stay", fails)).rejects.toThrow("offline");
	last.shown("a", { n: 1, stale: false });
	await expect(last.load("b", "stay", fails)).rejects.toThrow("offline");
	await expect(last.load("a", "enter", fails)).rejects.toThrow("offline");
});

test("a trip to login is not a failure", async () => {
	const last = keepLast<{ n: number }>();
	last.shown("a", { n: 1, stale: false });
	const login = redirect({ to: "/login" });
	await expect(
		last.load("a", "stay", async () => {
			throw login;
		}),
	).rejects.toBe(login);
});
