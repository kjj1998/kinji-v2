// What the settings server functions do, apart from the session. Separate from settings.ts for the
// same reason as transactions-logic.ts.

import type postgres from "postgres";
import { MAX_MERCHANT, MAX_TOKEN_NAME } from "../lib/settings";
import {
	type AliasInput,
	type AliasKey,
	type AliasRow,
	listAliases,
	listTokens,
	type TokenRow,
} from "./db/settings";
import { type CategoryRow, listCategories } from "./db/transactions";
import { fields, parseVersion } from "./transactions-logic";

export interface SettingsPage {
	tokens: TokenRow[];
	aliases: AliasRow[];
	categories: CategoryRow[];
}

// The page checks these too, with a message; here a bad one is refused.
function text(raw: unknown, max = Number.POSITIVE_INFINITY): string {
	if (
		typeof raw !== "string" ||
		raw === "" ||
		raw.length > max ||
		raw.includes("\0")
	)
		throw new Error("Invalid request");
	return raw;
}

const trimmed = (raw: unknown, max: number) =>
	text(typeof raw === "string" ? raw.trim() : raw, max);

export function parseTokenName(raw: unknown): { name: string } {
	return { name: trimmed(fields(raw).name, MAX_TOKEN_NAME) };
}

export function parseAliasKey(raw: unknown): AliasKey {
	const { rawName, version } = fields(raw);
	return { rawName: text(rawName), version: parseVersion(version) };
}

export function parseAlias(raw: unknown): AliasInput {
	const { merchant, category } = fields(raw);
	return {
		...parseAliasKey(raw),
		merchant: trimmed(merchant, MAX_MERCHANT),
		category: text(category),
	};
}

export async function loadSettings(
	sql: postgres.Sql,
	userId: string,
): Promise<SettingsPage> {
	const [tokens, aliases, categories] = await Promise.all([
		listTokens(sql, userId),
		listAliases(sql, userId),
		listCategories(sql),
	]);
	return { tokens, aliases, categories };
}
