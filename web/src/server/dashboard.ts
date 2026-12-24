// The dashboard's server function. It takes the user id from the session.

import { createServerFn } from "@tanstack/react-start";
import { loadDashboard, parseDashboardSearch } from "./dashboard-logic";
import { runAsUser } from "./data-fn";
import { sql } from "./db/client";
import { currentPage, requireSessionUserId } from "./session";

export const getDashboard = createServerFn({ method: "GET" })
	.validator((raw: { month?: string }) => parseDashboardSearch(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			(userId) => loadDashboard(sql(), userId, data.month ?? null, new Date()),
			currentPage,
		),
	);
