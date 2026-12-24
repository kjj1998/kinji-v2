// What the settings server functions do, apart from the session. Separate from settings.ts for the
// same reason as transactions-logic.ts.

import type postgres from "postgres";
import { MAX_TOKEN_NAME } from "../lib/settings";
import { listTokens, type TokenRow } from "./db/settings";
import { fields } from "./transactions-logic";

export interface SettingsPage {
	tokens: TokenRow[];
}

export function parseTokenName(raw: unknown): { name: string } {
	const { name } = fields(raw);
	const trimmed = typeof name === "string" ? name.trim() : "";
	if (
		trimmed === "" ||
		trimmed.length > MAX_TOKEN_NAME ||
		trimmed.includes("\0")
	)
		throw new Error("Invalid request");
	return { name: trimmed };
}

export async function loadSettings(
	sql: postgres.Sql,
	userId: string,
): Promise<SettingsPage> {
	const [tokens] = await Promise.all([listTokens(sql, userId)]);
	return { tokens };
}
