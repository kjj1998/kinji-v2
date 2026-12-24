// Server functions for the review inbox. Each one takes the user id from the session.

import { createServerFn } from "@tanstack/react-start";
import { runAsUser } from "./data-fn";
import { sql } from "./db/client";
import { approveTransaction, countReview } from "./db/review";
import {
	loadReview,
	parseRecategorize,
	type RecategorizeInput,
	recategorize,
	reviewCount,
} from "./review-logic";
import { currentPage, requireSessionUserId } from "./session";
import { parseKey, type TransactionKey } from "./transactions-logic";

export const getReviewPage = createServerFn({ method: "GET" }).handler(() =>
	runAsUser(
		requireSessionUserId,
		(userId) => loadReview(sql(), userId),
		currentPage,
	),
);

export const getReviewCount = createServerFn({ method: "GET" }).handler(() =>
	reviewCount(requireSessionUserId, (userId) => countReview(sql(), userId)),
);

export const approveReview = createServerFn({ method: "POST" })
	.validator((raw: TransactionKey) => parseKey(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			async (userId) => ({
				result: await approveTransaction(sql(), userId, data.id, data.version),
			}),
			currentPage,
		),
	);

export const recategorizeReview = createServerFn({ method: "POST" })
	.validator((raw: RecategorizeInput) => parseRecategorize(raw))
	.handler(({ data }) =>
		runAsUser(
			requireSessionUserId,
			(userId) => recategorize(sql(), userId, data),
			currentPage,
		),
	);
