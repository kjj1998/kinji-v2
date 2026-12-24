// Server functions for the settings page. Each one takes the user id from the session.

import { createServerFn } from "@tanstack/react-start";
import type { CategoryValues } from "../lib/category-form";
import { runAsUser } from "./data-fn";
import { sql } from "./db/client";
import {
	type AliasInput,
	type AliasKey,
	addCategory,
	createToken,
	deleteAlias,
	deleteCategory,
	revokeToken,
	updateAlias,
	updateCategory,
} from "./db/settings";
import { createLinkCode, unlinkTelegram } from "./db/telegram-link";
import { telegramBotUsername } from "./env";
import { currentPage, requireSessionUserId } from "./session";
import {
	type CategoryChange,
	loadSettings,
	parseAlias,
	parseAliasKey,
	parseCategory,
	parseCategoryChange,
	parseCategoryName,
	parseTokenName,
} from "./settings-logic";
import { parseId } from "./transactions-logic";

export const getSettings = createServerFn({ method: "GET" }).handler(() =>
	runAsUser(
		requireSessionUserId,
		(userId) => loadSettings(sql(), userId, telegramBotUsername(process.env)),
		currentPage,
	),
);

export const createIngestToken = createServerFn({ method: "POST" })
	.validator((raw: { name: string }) => parseTokenName(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			async (userId) => ({
				token: await createToken(sql(), userId, data.name),
			}),
			currentPage,
		),
	);

export const revokeIngestToken = createServerFn({ method: "POST" })
	.validator((raw: { id: string }) => ({ id: parseId(raw?.id) }))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			async (userId) => ({ result: await revokeToken(sql(), userId, data.id) }),
			currentPage,
		),
	);

export const saveAlias = createServerFn({ method: "POST" })
	.validator((raw: AliasInput) => parseAlias(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			async (userId) => ({ result: await updateAlias(sql(), userId, data) }),
			currentPage,
		),
	);

export const removeAlias = createServerFn({ method: "POST" })
	.validator((raw: AliasKey) => parseAliasKey(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			async (userId) => ({ result: await deleteAlias(sql(), userId, data) }),
			currentPage,
		),
	);

// Categories are shared, but changing them still needs a session.
export const createCategory = createServerFn({ method: "POST" })
	.validator((raw: CategoryValues) => parseCategory(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			async () => ({ result: await addCategory(sql(), data) }),
			currentPage,
		),
	);

export const saveCategory = createServerFn({ method: "POST" })
	.validator((raw: CategoryChange) => parseCategoryChange(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			async () => ({
				result: await updateCategory(sql(), data.original, data.value),
			}),
			currentPage,
		),
	);

export const removeCategory = createServerFn({ method: "POST" })
	.validator((raw: { name: string }) => parseCategoryName(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			async () => ({ result: await deleteCategory(sql(), data.name) }),
			currentPage,
		),
	);

// "linked": it was linked since the page loaded.
export const createTelegramLink = createServerFn({ method: "POST" }).handler(
	() =>
		runAsUser(
			requireSessionUserId,
			async (userId) => ({ made: await createLinkCode(sql(), userId) }),
			currentPage,
		),
);

export const removeTelegramLink = createServerFn({ method: "POST" }).handler(
	() =>
		runAsUser(
			requireSessionUserId,
			(userId) => unlinkTelegram(sql(), userId),
			currentPage,
		),
);
