// Queries for the settings page.

import type postgres from "postgres";
import { generateToken, hashToken } from "../token";
import type { AliasOrigin } from "./enums";
import { isMissingCategory } from "./errors";
import type { Conflict } from "./transactions";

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

export interface AliasRow {
	// The bank's name, normalized: the key enrich looks up.
	rawName: string;
	merchant: string;
	category: string;
	origin: AliasOrigin;
	// updated_at as text, which keeps the microseconds a JS Date would drop.
	version: string;
}

export interface AliasKey {
	rawName: string;
	version: string;
}

export interface AliasInput extends AliasKey {
	merchant: string;
	category: string;
}

export async function listAliases(
	sql: postgres.Sql,
	userId: string,
): Promise<AliasRow[]> {
	const rows = await sql<AliasRow[]>`
		SELECT raw_name AS "rawName", merchant, category, origin, updated_at::text AS version
		FROM merchant_aliases
		WHERE user_id = ${userId}
		ORDER BY lower(merchant), raw_name`;
	return [...rows];
}

// "missing_category": deleted or renamed since the page listed it.
export async function updateAlias(
	sql: postgres.Sql,
	userId: string,
	{ rawName, version, merchant, category }: AliasInput,
): Promise<"saved" | "missing_category" | Conflict> {
	try {
		const result = await sql`
			UPDATE merchant_aliases
			SET merchant = ${merchant}, category = ${category}, origin = 'user', updated_at = now()
			WHERE user_id = ${userId} AND raw_name = ${rawName}
				AND updated_at = ${version}::text::timestamptz`;
		return result.count > 0 ? "saved" : aliasConflict(sql, userId, rawName);
	} catch (e) {
		if (isMissingCategory(e)) return "missing_category";
		throw e;
	}
}

export async function deleteAlias(
	sql: postgres.Sql,
	userId: string,
	{ rawName, version }: AliasKey,
): Promise<"deleted" | Conflict> {
	const result = await sql`
		DELETE FROM merchant_aliases
		WHERE user_id = ${userId} AND raw_name = ${rawName}
			AND updated_at = ${version}::text::timestamptz`;
	return result.count > 0 ? "deleted" : aliasConflict(sql, userId, rawName);
}

// Why a write matched no row.
async function aliasConflict(
	sql: postgres.Sql,
	userId: string,
	rawName: string,
): Promise<Conflict> {
	const rows = await sql`
		SELECT raw_name FROM merchant_aliases
		WHERE user_id = ${userId} AND raw_name = ${rawName}`;
	return rows.length > 0 ? "changed" : "gone";
}
