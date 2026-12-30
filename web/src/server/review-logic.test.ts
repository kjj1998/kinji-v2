import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { parseRecategorize, reviewCount } from "./review-logic";
import { UnauthorizedError } from "./session";

const input = {
	id: "0190a000-0000-7000-8000-000000000001",
	version: "2026-12-23 10:00:00.123456+00",
	category: "Food",
	remember: true,
};

const log = vi.spyOn(console, "error");
beforeEach(() => {
	log.mockImplementation(() => {});
});
afterEach(() => {
	log.mockReset();
});

test("recategorize: takes what the page sends and nothing more", () =>
	expect(parseRecategorize({ ...input, userId: "someone else" })).toEqual(
		input,
	));

test.each([
	["no category", { category: undefined }],
	["an empty category", { category: "" }],
	["a category that isn't text", { category: ["Food"] }],
	["an over-long category", { category: "x".repeat(201) }],
	["a NUL, which Postgres refuses", { category: "Fo\0od" }],
	["a bad id", { id: "1" }],
	["a bad version", { version: "now" }],
])("recategorize: refuses %s", (_name, change) =>
	expect(() => parseRecategorize({ ...input, ...change })).toThrow(
		"Invalid request",
	));

test("recategorize: a merchant name is trimmed", () =>
	expect(parseRecategorize({ ...input, merchant: "  COS " })).toEqual({
		...input,
		merchant: "COS",
	}));

test.each([
	undefined,
	"",
	"  ",
])("recategorize: merchant %j means no new name", (merchant) =>
	expect(parseRecategorize({ ...input, merchant })).toEqual(input));

test.each([
	["over-long", "x".repeat(201)],
	["with a NUL", "CO\0S"],
	["that isn't text", ["COS"]],
	["that is null", null],
])("recategorize: refuses a merchant %s", (_name, merchant) =>
	expect(() => parseRecategorize({ ...input, merchant })).toThrow(
		"Invalid request",
	));

test.each([
	"true",
	1,
	undefined,
])("recategorize: %j doesn't mean remember", (remember) =>
	expect(parseRecategorize({ ...input, remember }).remember).toBe(false));

test("count: the signed-in user's", async () =>
	expect(
		await reviewCount(
			async () => "u1",
			async (id) => (id === "u1" ? 3 : 0),
		),
	).toBe(3));

test("count: a failure gives null and logs only the code", async () => {
	const failure = Object.assign(new Error("connect ep-secret.neon.tech"), {
		code: "ECONNREFUSED",
	});
	expect(
		await reviewCount(
			async () => "u1",
			async () => {
				throw failure;
			},
		),
	).toBeNull();
	expect(log.mock.calls).toEqual([["data: request failed (ECONNREFUSED)"]]);
});

test("count: signed out gives null, since the layout goes to login", async () => {
	const count = vi.fn();
	expect(
		await reviewCount(async () => {
			throw new UnauthorizedError();
		}, count),
	).toBeNull();
	expect(count).not.toHaveBeenCalled();
});
