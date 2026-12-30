// Queries for the review inbox. Each ends in the same state as the bot's
// (lambdas/internal/db/queries/review.sql), so either place can handle a payment. Tested on a real
// Postgres in review.db.test.ts.

import type postgres from "postgres";
import {
	columns,
	getTransaction,
	rememberMerchant,
	type StoredRow,
	type TransactionRow,
	toRow,
} from "./transactions";

export interface ReviewRow extends TransactionRow {
	// The LLM's, 0 to 1. null when no LLM call was made.
	confidence: number | null;
}

// "reviewed": already handled, e.g. in Telegram. "changed": still waiting, but not as the caller saw
// it. "gone": deleted, or not this user's.
export type ReviewConflict = "reviewed" | "changed" | "gone";

export async function listReview(
	sql: postgres.Sql,
	userId: string,
): Promise<ReviewRow[]> {
	const rows = await sql<(StoredRow & { confidence: number | null })[]>`
		SELECT ${columns(sql)}, confidence
		FROM transactions
		WHERE user_id = ${userId} AND status = 'needs_review'
		ORDER BY occurred_at, id`;
	return rows.map(toRow);
}

export async function countReview(
	sql: postgres.Sql,
	userId: string,
): Promise<number> {
	const [row] = await sql<{ count: number }[]>`
		SELECT count(*) AS count
		FROM transactions
		WHERE user_id = ${userId} AND status = 'needs_review'`;
	return row?.count ?? 0;
}

// Unlike the bot's, refuses a payment without a category: it would leave the inbox and still count
// in no total.
export async function approveTransaction(
	sql: postgres.Sql,
	userId: string,
	id: string,
	version: string,
): Promise<"saved" | "uncategorized" | ReviewConflict> {
	const result = await sql`
		UPDATE transactions
		SET status = 'provisional', reviewed_at = now(), updated_at = now()
		WHERE id = ${id} AND user_id = ${userId}
			AND status = 'needs_review'
			AND category IS NOT NULL
			AND updated_at = ${version}::text::timestamptz`;
	if (result.count > 0) return "saved";

	const row = await getTransaction(sql, userId, id);
	if (row?.status === "needs_review" && row.version === version)
		return "uncategorized";
	return reviewConflict(row);
}

// Changes the category, the name if there is a new one, and with `remember` also the merchant's
// alias: all or none.
export async function recategorizeTransaction(
	sql: postgres.Sql,
	userId: string,
	id: string,
	version: string,
	category: string,
	remember: boolean,
	merchant?: string,
): Promise<"saved" | ReviewConflict> {
	const saved = await sql.begin(async (tx) => {
		const [row] = await tx<
			{ merchantRaw: string | null; merchant: string | null }[]
		>`
			UPDATE transactions
			SET category    = ${category},
			    merchant    = coalesce(${merchant ?? null}, merchant),
			    status      = 'provisional',
			    reviewed_at = now(),
			    updated_at  = now()
			WHERE id = ${id} AND user_id = ${userId}
				AND status = 'needs_review'
				AND updated_at = ${version}::text::timestamptz
			RETURNING merchant_raw AS "merchantRaw", merchant`;
		if (!row) return false;
		if (remember) await rememberMerchant(tx, userId, { ...row, category });
		return true;
	});
	return saved
		? "saved"
		: reviewConflict(await getTransaction(sql, userId, id));
}

// Why an action matched no row, from the row as it is now.
function reviewConflict(row: TransactionRow | null): ReviewConflict {
	if (!row) return "gone";
	return row.status === "needs_review" ? "changed" : "reviewed";
}
