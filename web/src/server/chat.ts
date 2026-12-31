// Passes a question from the iPhone app to the chat Lambda (lambdas/internal/chat), which trusts whoever
// has the shared secret. The user's ID comes from their login, and their login token stops here.
// Questions and answers are never logged: errors hold only a code.

import { fields } from "./transactions-logic";

export interface ChatInput {
	text: string;
	// What the Lambda sent with earlier answers. The Lambda checks it.
	history: unknown[];
}

const MAX_TEXT_LENGTH = 500;
const MAX_TURNS = 5;
const MIN_SECRET_LENGTH = 32;
// The Lambda takes up to 45 s to answer.
const TIMEOUT_MS = 55_000;

export function parseChat(raw: unknown): ChatInput {
	const { text, history = [] } = fields(raw);
	const clean = typeof text === "string" ? text.trim() : "";
	if (
		!clean ||
		[...clean].length > MAX_TEXT_LENGTH ||
		!Array.isArray(history) ||
		history.length > MAX_TURNS
	)
		throw new Error("Invalid request");
	return { text: clean, history };
}

export async function askChat(
	userId: string,
	{ text, history }: ChatInput,
	env: Record<string, string | undefined> = process.env,
	fetcher: typeof fetch = fetch,
): Promise<unknown> {
	const url = env.CHAT_URL?.trim() ?? "";
	const secret = env.CHAT_SECRET?.trim() ?? "";
	if (!isSafeUrl(url) || secret.length < MIN_SECRET_LENGTH)
		throw failure("CHAT_NOT_SET_UP");

	const response = await fetcher(url, {
		method: "POST",
		headers: { "content-type": "application/json", "x-kinji-secret": secret },
		body: JSON.stringify({ user_id: userId, text, history }),
		redirect: "error", // never send the secret anywhere else
		signal: AbortSignal.timeout(TIMEOUT_MS),
	});
	if (!response.ok) throw failure(`CHAT_${response.status}`);
	return response.json();
}

// http only for a Lambda stand-in on the same machine.
function isSafeUrl(url: string): boolean {
	if (!URL.canParse(url)) return false;
	const { protocol, hostname } = new URL(url);
	return (
		protocol === "https:" || (protocol === "http:" && hostname === "localhost")
	);
}

// describeError logs the code of an error, and nothing else.
const failure = (code: string) =>
	Object.assign(new Error("chat failed"), { code });
