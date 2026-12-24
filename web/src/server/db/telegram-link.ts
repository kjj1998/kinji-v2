// The user's Telegram link, and the single-use codes that create one: the page stores a code's
// hash here, and the bot swaps the code for a telegram_links row (lambdas/internal/bot/link.go).

import { createHash, randomBytes } from "node:crypto";
import type postgres from "postgres";

// null when not linked.
export async function telegramLinkedSince(
	sql: postgres.Sql,
	userId: string,
): Promise<string | null> {
	const [link] = await sql<{ createdAt: Date }[]>`
		SELECT created_at AS "createdAt" FROM telegram_links WHERE user_id = ${userId}`;
	return link?.createdAt.toISOString() ?? null;
}

export interface LinkCode {
	code: string;
	expiresAt: string;
}

// Replaces the user's last code. The code exists nowhere else: only its hash is stored. Never log
// it. The database's clock sets the expiry, because the bot checks it against the same one.
export async function createLinkCode(
	sql: postgres.Sql,
	userId: string,
): Promise<LinkCode | "linked"> {
	if (await telegramLinkedSince(sql, userId)) return "linked";
	// 43 characters, all allowed in a t.me start link.
	const code = randomBytes(32).toString("base64url");
	const hash = createHash("sha256").update(code).digest();
	const expiresAt = await sql.begin(async (tx) => {
		await tx`DELETE FROM telegram_link_codes WHERE user_id = ${userId}`;
		const [row] = await tx<{ expiresAt: Date }[]>`
			INSERT INTO telegram_link_codes (code_hash, user_id, expires_at)
			VALUES (${hash}, ${userId}, now() + interval '10 minutes')
			RETURNING expires_at AS "expiresAt"`;
		if (!row) throw new Error("no link code returned");
		return row.expiresAt;
	});
	return { code, expiresAt: expiresAt.toISOString() };
}

// Also cancels an open code, which could otherwise link someone again for up to 10 minutes.
export async function unlinkTelegram(
	sql: postgres.Sql,
	userId: string,
): Promise<void> {
	await sql.begin(async (tx) => {
		await tx`DELETE FROM telegram_link_codes WHERE user_id = ${userId}`;
		await tx`DELETE FROM telegram_links WHERE user_id = ${userId}`;
	});
}
