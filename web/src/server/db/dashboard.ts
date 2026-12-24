import type postgres from "postgres";
import type { DashboardRow } from "../../lib/dashboard";

// Everything from start up to but not including end, newest first. The type comes from the
// category, so it is null for a transaction without one.
export async function listDashboardRows(
	sql: postgres.Sql,
	userId: string,
	start: Date,
	end: Date,
): Promise<DashboardRow[]> {
	const rows = await sql<DashboardRow[]>`
		SELECT t.id,
		       t.occurred_at  AS "occurredAt",
		       t.merchant,
		       t.merchant_raw AS "merchantRaw",
		       t.amount_cents AS "amountCents",
		       t.currency,
		       t.direction,
		       t.category,
		       c.type,
		       t.status
		FROM transactions t
		LEFT JOIN categories c ON c.name = t.category
		WHERE t.user_id = ${userId}
		  AND t.occurred_at >= ${start}
		  AND t.occurred_at < ${end}
		ORDER BY t.occurred_at DESC, t.id DESC`;
	return [...rows];
}
