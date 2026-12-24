import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { afterAll, beforeEach, expect, test } from "vitest";
import { createSql } from "./client";
import {
	createLinkCode,
	telegramLinkedSince,
	unlinkTelegram,
} from "./telegram-link";

function requiredUrl(name: string): string {
	const url = process.env[name];
	if (!url) throw new Error(`${name} is not set: run npm run test:db`);
	return url;
}

const admin = createSql(requiredUrl("TEST_ADMIN_URL"));
const app = createSql(requiredUrl("TEST_APP_URL"));

let me: string;
let other: string;

async function createUser(email: string): Promise<string> {
	const [user] = await admin<{ id: string }[]>`
		INSERT INTO users (name, email) VALUES ('Test', ${email}) RETURNING id`;
	if (!user) throw new Error("no user");
	return user.id;
}

const link = (userId: string, telegramId: number) => admin`
	INSERT INTO telegram_links (telegram_user_id, user_id, created_at)
	VALUES (${telegramId}, ${userId}, '2026-12-06T00:00:00Z')`;

// The bot's own query, with the hash the bot makes (token.Hash).
function useCode(code: string) {
	const go = readFileSync(
		new URL(
			"../../../../lambdas/internal/db/telegram_links.sql.go",
			import.meta.url,
		),
		"utf8",
	);
	const query = /const useLinkCode = `([^`]+)`/.exec(go)?.[1];
	if (!query) throw new Error("useLinkCode not found");
	return admin.unsafe(query, [createHash("sha256").update(code).digest()]);
}

async function newCode(userId: string) {
	const made = await createLinkCode(app, userId);
	if (made === "linked") throw new Error("already linked");
	return made;
}

beforeEach(async () => {
	await admin`TRUNCATE users CASCADE`;
	me = await createUser("me@example.com");
	other = await createUser("other@example.com");
});
afterAll(async () => {
	await Promise.all([admin.end(), app.end()]);
});

test("the bot accepts a new code once, for this user", async () => {
	const { code } = await newCode(me);
	// The pattern the bot checks (internal/bot/link.go), which also fits Telegram's start links.
	expect(code).toMatch(/^[A-Za-z0-9_-]{43}$/);
	expect(await useCode(code)).toMatchObject([{ user_id: me }]);
	expect(await useCode(code)).toHaveLength(0);
});

test("a code is stored only as a hash, and lasts 10 minutes", async () => {
	const { code, expiresAt } = await newCode(me);
	const rows = await admin`
		SELECT *, expires_at = created_at + interval '10 minutes' AS ten FROM telegram_link_codes`;
	expect(rows).toMatchObject([{ user_id: me, ten: true }]);
	expect(rows[0]?.expires_at.toISOString()).toBe(expiresAt);
	expect(JSON.stringify(rows)).not.toContain(code);
});

test("a new code replaces the last one, and nobody else's", async () => {
	const first = await newCode(me);
	const theirs = await newCode(other);
	const second = await newCode(me);
	expect(await useCode(first.code)).toHaveLength(0);
	expect(await useCode(second.code)).toHaveLength(1);
	expect(await useCode(theirs.code)).toMatchObject([{ user_id: other }]);
});

test("no code while linked", async () => {
	await link(me, 1);
	expect(await createLinkCode(app, me)).toBe("linked");
	expect(await admin`SELECT 1 FROM telegram_link_codes`).toHaveLength(0);
	expect(await telegramLinkedSince(app, me)).toBe("2026-12-06T00:00:00.000Z");
	expect(await telegramLinkedSince(app, other)).toBeNull();
});

test("unlink: only this user's, and twice is fine", async () => {
	await link(me, 1);
	await link(other, 2);
	await unlinkTelegram(app, me);
	await unlinkTelegram(app, me);
	expect(await telegramLinkedSince(app, me)).toBeNull();
	expect(await telegramLinkedSince(app, other)).not.toBeNull();
	expect(await newCode(me)).toHaveProperty("code");
});

test("unlink also cancels an open code", async () => {
	const { code } = await newCode(me);
	const theirs = await newCode(other);
	// Linked by mint-token while the code was open.
	await link(me, 1);
	await unlinkTelegram(app, me);
	expect(await useCode(code)).toHaveLength(0);
	expect(await useCode(theirs.code)).toHaveLength(1);
});

test("an expired code links nobody", async () => {
	const { code } = await newCode(me);
	await admin`UPDATE telegram_link_codes SET expires_at = now()`;
	expect(await useCode(code)).toHaveLength(0);
});

test("many people using one code at once: one gets it", async () => {
	const { code } = await newCode(me);
	const results = await Promise.all(
		Array.from({ length: 10 }, () => useCode(code)),
	);
	expect(results.filter((rows) => rows.length > 0)).toHaveLength(1);
});
