// What the settings server functions do, apart from the session. Separate from settings.ts for the
// same reason as transactions-logic.ts.

import type postgres from "postgres";
import { type CategoryValues, validateCategory } from "../lib/category-form";
import { MAX_MERCHANT, MAX_TOKEN_NAME } from "../lib/settings";
import { CATEGORY_TYPES } from "./db/enums";
import {
	type AliasInput,
	type AliasKey,
	type AliasRow,
	type CategorySettingsRow,
	listAliases,
	listCategorySettings,
	listTokens,
	type TokenRow,
} from "./db/settings";
import { telegramLinkedSince } from "./db/telegram-link";
import { fields, parseVersion } from "./transactions-logic";

export interface TelegramStatus {
	linkedSince: string | null;
	// null when the server has no TELEGRAM_BOT_USERNAME.
	bot: string | null;
}

export interface SettingsPage {
	tokens: TokenRow[];
	aliases: AliasRow[];
	categories: CategorySettingsRow[];
	telegram: TelegramStatus;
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

// Whether the name is taken is the database's to say.
export function parseCategory(raw: unknown): CategoryValues {
	const checked = validateCategory(raw, []);
	if (!checked.ok) throw new Error("Invalid request");
	return checked.value;
}

export interface CategoryChange {
	original: CategoryValues;
	value: CategoryValues;
}

// original is compared with the row as it is, so it isn't tidied or held to today's rules.
export function parseCategoryChange(raw: unknown): CategoryChange {
	const { original, value } = fields(raw);
	const { name, type, description } = fields(original);
	const known = CATEGORY_TYPES.find((one) => one === type);
	if (!known || typeof description !== "string" || description.includes("\0"))
		throw new Error("Invalid request");
	return {
		original: { name: text(name), type: known, description },
		value: parseCategory(value),
	};
}

export function parseCategoryName(raw: unknown): { name: string } {
	return { name: text(fields(raw).name) };
}

export async function loadSettings(
	sql: postgres.Sql,
	userId: string,
	bot: string | null,
): Promise<SettingsPage> {
	const [tokens, aliases, categories, linkedSince] = await Promise.all([
		listTokens(sql, userId),
		listAliases(sql, userId),
		listCategorySettings(sql),
		telegramLinkedSince(sql, userId),
	]);
	return { tokens, aliases, categories, telegram: { linkedSince, bot } };
}
