import { expect, test, vi } from "vitest";
import { askChat, parseChat } from "./chat";

const env = {
	CHAT_URL: "https://chat.example.test/",
	CHAT_SECRET: "x".repeat(32),
};
const input = { text: "how much?", history: [{ question: "before" }] };
const answering = (response: Response) =>
	vi.fn<typeof fetch>().mockResolvedValue(response);

test("sends the user, the question and the secret, and passes the answer on", async () => {
	const fetcher = answering(Response.json({ text: "Hello.", cards: [] }));
	expect(await askChat("u1", input, env, fetcher)).toEqual({
		text: "Hello.",
		cards: [],
	});

	const [url, init] = fetcher.mock.calls[0] ?? [];
	expect(url).toBe("https://chat.example.test/");
	expect(init).toMatchObject({ method: "POST", redirect: "error" });
	expect(new Headers(init?.headers).get("x-kinji-secret")).toBe(
		env.CHAT_SECRET,
	);
	expect(JSON.parse(String(init?.body))).toEqual({ user_id: "u1", ...input });
	expect(init?.signal).toBeInstanceOf(AbortSignal);
});

test.each([400, 401, 502, 503])("a %i from the Lambda", async (status) => {
	const failed = askChat(
		"u1",
		input,
		env,
		answering(new Response("private words", { status })),
	);
	await expect(failed).rejects.toMatchObject({ code: `CHAT_${status}` });
	await expect(failed).rejects.not.toThrow(/private/);
});

test.each([
	{},
	{ ...env, CHAT_URL: "" },
	{ ...env, CHAT_SECRET: undefined },
	{ ...env, CHAT_SECRET: "short" },
	{ ...env, CHAT_URL: "http://chat.example.test/" },
	{ ...env, CHAT_URL: "chat" },
])("not set up: %j", async (bad) => {
	const fetcher = answering(new Response());
	await expect(askChat("u1", input, bad, fetcher)).rejects.toMatchObject({
		code: "CHAT_NOT_SET_UP",
	});
	expect(fetcher).not.toHaveBeenCalled();
});

test("parseChat trims, and takes a missing history as empty", () => {
	expect(parseChat({ text: "  hi ", userId: "u2" })).toEqual({
		text: "hi",
		history: [],
	});
	expect(parseChat({ text: "é".repeat(500), history: [1] }).history).toEqual([
		1,
	]);
	// An emoji is one character, as in the app and the Lambda.
	expect(() => parseChat({ text: "😀".repeat(500) })).not.toThrow();
});

test.each([
	null,
	[],
	{},
	{ text: "  " },
	{ text: 12 },
	{ text: "a".repeat(501) },
	{ text: "hi", history: "x" },
	{ text: "hi", history: [1, 2, 3, 4, 5, 6] },
])("parseChat refuses %j", (raw) => {
	expect(() => parseChat(raw)).toThrow("Invalid request");
});
