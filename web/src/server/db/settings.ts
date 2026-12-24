// Queries for the settings page.

import type postgres from "postgres";
import { generateToken, hashToken } from "../token";

export interface TokenRow {
	id: string;
	name: string;
	createdAt: string;
	lastUsedAt: string | null;
	revokedAt: string | null;
}

// Active tokens first, then newest.
export async function listTokens(
	sql: postgres.Sql,
	userId: string,
): Promise<TokenRow[]> {
	const rows = await sql<
		{
			id: string;
			name: string;
			createdAt: Date;
			lastUsedAt: Date | null;
			revokedAt: Date | null;
		}[]
	>`
		SELECT id, name, created_at AS "createdAt", last_used_at AS "lastUsedAt",
		       revoked_at AS "revokedAt"
		FROM api_tokens
		WHERE user_id = ${userId}
		ORDER BY revoked_at IS NOT NULL, created_at DESC, id`;
	return rows.map((row) => ({
		...row,
		createdAt: row.createdAt.toISOString(),
		lastUsedAt: row.lastUsedAt?.toISOString() ?? null,
		revokedAt: row.revokedAt?.toISOString() ?? null,
	}));
}

// Returns the token, which exists nowhere else: only its hash is stored. Never log it.
export async function createToken(
	sql: postgres.Sql,
	userId: string,
	name: string,
): Promise<string> {
	const token = generateToken();
	await sql`
		INSERT INTO api_tokens (user_id, token_hash, scope, name)
		VALUES (${userId}, ${hashToken(token)}, 'ingest', ${name})`;
	return token;
}

// "gone": already revoked, or not this user's.
export async function revokeToken(
	sql: postgres.Sql,
	userId: string,
	id: string,
): Promise<"revoked" | "gone"> {
	const result = await sql`
		UPDATE api_tokens SET revoked_at = now()
		WHERE id = ${id} AND user_id = ${userId} AND revoked_at IS NULL`;
	return result.count > 0 ? "revoked" : "gone";
}
