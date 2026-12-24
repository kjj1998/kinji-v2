// TypeScript unions for the schema's CHECK constraints. Postgres doesn't expose CHECK values as
// types, so these are kept in step by hand: when a CHECK changes, change it here too.

// transactions.direction (00005_transactions.sql)
export const DIRECTIONS = ["inflow", "outflow"] as const;
export type Direction = (typeof DIRECTIONS)[number];

// transactions.status (00005_transactions.sql)
export const TRANSACTION_STATUSES = [
	"provisional",
	"confirmed",
	"flagged",
	"needs_review",
] as const;
export type TransactionStatus = (typeof TRANSACTION_STATUSES)[number];

// categories.type (00005_transactions.sql)
export const CATEGORY_TYPES = [
	"expense",
	"income",
	"credit",
	"transfer",
] as const;
export type CategoryType = (typeof CATEGORY_TYPES)[number];

// api_tokens.scope (00001_init.sql)
export const TOKEN_SCOPES = ["ingest"] as const;
export type TokenScope = (typeof TOKEN_SCOPES)[number];

// merchant_aliases.origin (00005_transactions.sql)
export const ALIAS_ORIGINS = ["user", "llm"] as const;
export type AliasOrigin = (typeof ALIAS_ORIGINS)[number];
