// Server functions for the settings page. Each one takes the user id from the session.

import { createServerFn } from "@tanstack/react-start";
import { runAsUser } from "./data-fn";
import { sql } from "./db/client";
import { createToken, revokeToken } from "./db/settings";
import { currentPage, requireSessionUserId } from "./session";
import { loadSettings, parseTokenName } from "./settings-logic";
import { parseId } from "./transactions-logic";

export const getSettings = createServerFn({ method: "GET" }).handler(() =>
	runAsUser(
		requireSessionUserId,
		(userId) => loadSettings(sql(), userId),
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
