// Server functions for the transactions page. Each one takes the user id from the session.

import { createServerFn } from "@tanstack/react-start";
import { runAsUser } from "./data-fn";
import { sql } from "./db/client";
import { deleteTransaction, getTransaction } from "./db/transactions";
import { requireSessionUserId } from "./session";
import {
	type CreateInput,
	createFromForm,
	loadPage,
	parseCreate,
	parseId,
	parseKey,
	parsePageSearch,
	parseSave,
	type SaveInput,
	saveFromForm,
	type TransactionKey,
} from "./transactions-logic";

interface SearchInput {
	month?: string;
	category?: string;
	merchant?: string;
}

export const getTransactionsPage = createServerFn({ method: "GET" })
	.validator((raw: SearchInput) => parsePageSearch(raw))
	.handler(({ data }) =>
		runAsUser(requireSessionUserId, (userId) =>
			loadPage(sql(), userId, data, new Date()),
		),
	);

export const getTransactionById = createServerFn({ method: "GET" })
	.validator((raw: { id: string }) => ({ id: parseId(raw?.id) }))
	.handler(({ data }) =>
		runAsUser(requireSessionUserId, (userId) =>
			getTransaction(sql(), userId, data.id),
		),
	);

export const saveTransaction = createServerFn({ method: "POST" })
	.validator((raw: SaveInput) => parseSave(raw))
	.handler(({ data }) =>
		runAsUser(requireSessionUserId, (userId) =>
			saveFromForm(sql(), userId, data),
		),
	);

export const removeTransaction = createServerFn({ method: "POST" })
	.validator((raw: TransactionKey) => parseKey(raw))
	.handler(({ data }) =>
		runAsUser(requireSessionUserId, async (userId) => ({
			result: await deleteTransaction(sql(), userId, data.id, data.version),
		})),
	);

export const createTransaction = createServerFn({ method: "POST" })
	.validator((raw: CreateInput) => parseCreate(raw))
	.handler(({ data }) =>
		runAsUser(requireSessionUserId, (userId) =>
			createFromForm(sql(), userId, data),
		),
	);
