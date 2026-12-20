import postgres from "postgres";
import { serverEnv } from "../env";

// int8 (amount_cents, count(*)) arrives as text. Cents stay far below 2^53, so a number is
// exact; anything larger is a bug, not a value to round.
export function parseInt8(value: string): number {
	const n = Number(value);
	if (!Number.isSafeInteger(n))
		throw new Error("int8 value outside the safe integer range");
	return n;
}

export function createSql(url: string): postgres.Sql {
	return postgres(url, {
		// Neon's pooled endpoint is PgBouncer in transaction mode.
		prepare: false,
		max: 5,
		types: {
			int8: {
				to: 20,
				from: [20],
				parse: parseInt8,
				serialize: (x: number) => String(x),
			},
		},
	});
}

let instance: postgres.Sql | undefined;

// sql is created on first use, so tests and builds never need DATABASE_URL.
export function sql(): postgres.Sql {
	instance ??= createSql(serverEnv().databaseUrl);
	return instance;
}
