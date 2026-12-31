// Queries for the transactions page. Each takes the signed-in user's id and filters on it. Tested
// on a real Postgres, as the app role, in transactions.db.test.ts.

import type postgres from "postgres";
import { canRemember, normalizeRawName } from "../../lib/merchant";
import { type Month, monthRange } from "../../lib/sgt";
import type { TransactionValues } from "../../lib/transaction-form";
import type { CategoryType, Direction, TransactionStatus } from "./enums";

// transactions (00005_transactions.sql, 00008_review_bot.sql)
export interface TransactionRow {
	id: string;
	occurredAt: string;
	merchantRaw: string | null;
	merchant: string | null;
	amountCents: number;
	currency: string;
	direction: Direction;
	category: string | null;
	card: string | null;
	status: TransactionStatus;
	llmCategory: string | null;
	notes: string | null;
	// updated_at as text. A JS Date drops the microseconds, so comparing with one never matches.
	version: string;
}

export interface TransactionFilter {
	month: Month;
	category?: string;
	merchant?: string;
}

export interface CategoryRow {
	name: string;
	type: CategoryType;
}

// "changed": the row was updated after the caller loaded it. "gone": deleted, or not this user's.
export type Conflict = "changed" | "gone";

// What the driver returns for columns().
export type StoredRow = Omit<TransactionRow, "occurredAt"> & {
	occurredAt: Date;
};

export function columns(sql: postgres.Sql) {
	return sql`
		id,
		occurred_at AS "occurredAt",
		merchant_raw AS "merchantRaw",
		merchant,
		amount_cents AS "amountCents",
		currency,
		direction,
		category,
		card,
		status,
		llm_category AS "llmCategory",
		notes,
		updated_at::text AS version`;
}

export function toRow<T extends StoredRow>(
	row: T,
): Omit<T, "occurredAt"> & { occurredAt: string } {
	return { ...row, occurredAt: row.occurredAt.toISOString() };
}

// A filter typed by the user is text to find, not a LIKE pattern.
function likePattern(text: string): string {
	return `%${text.replace(/[\\%_]/g, "\\$&")}%`;
}

export async function listTransactions(
	sql: postgres.Sql,
	userId: string,
	filter: TransactionFilter,
): Promise<TransactionRow[]> {
	const { start, end } = monthRange(filter.month);
	const rows = await sql<StoredRow[]>`
		SELECT ${columns(sql)}
		FROM transactions
		WHERE user_id = ${userId}
			AND occurred_at >= ${start}
			AND occurred_at < ${end}
			${filter.category ? sql`AND category = ${filter.category}` : sql``}
			${
				filter.merchant
					? sql`AND (merchant ILIKE ${likePattern(filter.merchant)} OR merchant_raw ILIKE ${likePattern(filter.merchant)})`
					: sql``
			}
		ORDER BY occurred_at DESC, id DESC`;
	return rows.map(toRow);
}

// Every month, by either name. more: there are others beyond the limit.
export async function searchTransactions(
	sql: postgres.Sql,
	userId: string,
	text: string,
	limit: number,
): Promise<{ rows: TransactionRow[]; more: boolean }> {
	const pattern = likePattern(text);
	const rows = await sql<StoredRow[]>`
		SELECT ${columns(sql)}
		FROM transactions
		WHERE user_id = ${userId}
			AND (merchant ILIKE ${pattern} OR merchant_raw ILIKE ${pattern})
		ORDER BY occurred_at DESC, id DESC
		LIMIT ${limit + 1}`;
	return { rows: rows.slice(0, limit).map(toRow), more: rows.length > limit };
}

export async function getTransaction(
	sql: postgres.Sql,
	userId: string,
	id: string,
): Promise<TransactionRow | null> {
	const [row] = await sql<StoredRow[]>`
		SELECT ${columns(sql)}
		FROM transactions
		WHERE id = ${id} AND user_id = ${userId}`;
	return row ? toRow(row) : null;
}

// SGT months that have transactions, newest first.
export async function listMonths(
	sql: postgres.Sql,
	userId: string,
): Promise<Month[]> {
	const rows = await sql<{ month: Month }[]>`
		SELECT DISTINCT to_char(occurred_at AT TIME ZONE 'Asia/Singapore', 'YYYY-MM') AS month
		FROM transactions
		WHERE user_id = ${userId}
		ORDER BY month DESC`;
	return rows.map((row) => row.month);
}

export async function listCategories(
	sql: postgres.Sql,
): Promise<CategoryRow[]> {
	const rows = await sql<CategoryRow[]>`
		SELECT name, type FROM categories ORDER BY name`;
	return [...rows];
}

// Saves an edit, and with `remember` also the merchant's alias, both or neither. Ends in the same
// state as the bot's CorrectCategory and RememberMerchant (lambdas/internal/db/queries/review.sql).
export async function updateTransaction(
	sql: postgres.Sql,
	userId: string,
	id: string,
	version: string,
	values: TransactionValues,
	remember: boolean,
): Promise<"saved" | Conflict> {
	const saved = await sql.begin(async (tx) => {
		// The form has no seconds, so occurred_at only changes when its minute does.
		const [row] = await tx<{ merchantRaw: string | null }[]>`
			UPDATE transactions
			SET merchant     = ${values.merchant},
			    category     = ${values.category},
			    amount_cents = ${values.amountCents},
			    direction    = ${values.direction},
			    occurred_at  = CASE
			        WHEN date_trunc('minute', occurred_at) = ${values.occurredAt}::text::timestamptz
			        THEN occurred_at
			        ELSE ${values.occurredAt}::text::timestamptz END,
			    notes        = ${values.notes},
			    status       = CASE WHEN status = 'needs_review' THEN 'provisional' ELSE status END,
			    reviewed_at  = now(),
			    updated_at   = now()
			WHERE id = ${id} AND user_id = ${userId}
				AND updated_at = ${version}::text::timestamptz
			RETURNING merchant_raw AS "merchantRaw"`;
		if (!row) return false;

		if (remember)
			await rememberMerchant(tx, userId, {
				merchantRaw: row.merchantRaw,
				merchant: values.merchant,
				category: values.category,
			});
		return true;
	});
	return saved ? "saved" : conflict(sql, userId, id);
}

// Teaches enrich this merchant, when that can work. Same as the bot's RememberMerchant. merchantRaw
// comes from the stored row, never from the browser.
export async function rememberMerchant(
	tx: postgres.TransactionSql,
	userId: string,
	{
		merchantRaw,
		merchant,
		category,
	}: { merchantRaw: string | null; merchant: string | null; category: string },
): Promise<void> {
	if (merchantRaw === null || !canRemember(merchantRaw)) return;
	await tx`
		INSERT INTO merchant_aliases (user_id, raw_name, merchant, category, origin)
		VALUES (${userId}, ${normalizeRawName(merchantRaw)}, ${merchant ?? merchantRaw},
			${category}, 'user')
		ON CONFLICT (user_id, raw_name) DO UPDATE
		SET merchant   = EXCLUDED.merchant,
		    category   = EXCLUDED.category,
		    origin     = 'user',
		    updated_at = now()`;
}

// Its transaction_sources rows go too (ON DELETE CASCADE); capture events stay.
export async function deleteTransaction(
	sql: postgres.Sql,
	userId: string,
	id: string,
	version: string,
): Promise<"deleted" | Conflict> {
	const result = await sql`
		DELETE FROM transactions
		WHERE id = ${id} AND user_id = ${userId}
			AND updated_at = ${version}::text::timestamptz`;
	return result.count > 0 ? "deleted" : conflict(sql, userId, id);
}

// The caller picks the id, so sending the form again adds no second row. When the first answer got
// lost, the form may have been corrected since: the newer values win, unless the row has been edited
// elsewhere in the meantime (every edit sets reviewed_at).
export async function addTransaction(
	sql: postgres.Sql,
	userId: string,
	id: string,
	values: TransactionValues,
	currency = "SGD",
): Promise<"saved" | Conflict> {
	const result = await sql`
		INSERT INTO transactions
			(id, user_id, occurred_at, merchant, amount_cents, currency, direction, category, status, notes)
		VALUES
			(${id}, ${userId}, ${values.occurredAt}::text::timestamptz, ${values.merchant},
			 ${values.amountCents}, ${currency}, ${values.direction}, ${values.category}, 'confirmed',
			 ${values.notes})
		ON CONFLICT (id) DO UPDATE
		SET occurred_at  = EXCLUDED.occurred_at,
		    merchant     = EXCLUDED.merchant,
		    amount_cents = EXCLUDED.amount_cents,
		    direction    = EXCLUDED.direction,
		    category     = EXCLUDED.category,
		    notes        = EXCLUDED.notes,
		    updated_at   = now()
		WHERE transactions.user_id = EXCLUDED.user_id
			AND transactions.status = 'confirmed'
			AND transactions.merchant_raw IS NULL
			AND transactions.reviewed_at IS NULL`;
	return result.count > 0 ? "saved" : conflict(sql, userId, id);
}

// Why a write matched no row.
async function conflict(
	sql: postgres.Sql,
	userId: string,
	id: string,
): Promise<Conflict> {
	return (await getTransaction(sql, userId, id)) ? "changed" : "gone";
}
