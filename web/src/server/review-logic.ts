// What the review server functions do, apart from the session. Separate from review.ts for the same
// reason as transactions-logic.ts.

import type postgres from "postgres";
import { runAsUser } from "./data-fn";
import { isMissingCategory } from "./db/errors";
import {
	listReview,
	type ReviewConflict,
	type ReviewRow,
	recategorizeTransaction,
} from "./db/review";
import { type CategoryRow, listCategories } from "./db/transactions";
import { fields, parseKey, type TransactionKey } from "./transactions-logic";

export interface ReviewPage {
	rows: ReviewRow[];
	categories: CategoryRow[];
}

export interface RecategorizeInput extends TransactionKey {
	category: string;
	remember: boolean;
	// A new name. Left out when it stays.
	merchant?: string;
}

// "invalid": the picked category no longer exists.
export type RecategorizeResult = {
	result: "saved" | "invalid" | ReviewConflict;
};

const MAX_CATEGORY_LENGTH = 200;
const MAX_MERCHANT_LENGTH = 200;

export function parseRecategorize(raw: unknown): RecategorizeInput {
	const { category, remember, merchant } = fields(raw);
	if (
		typeof category !== "string" ||
		category === "" ||
		category.length > MAX_CATEGORY_LENGTH ||
		category.includes("\0")
	)
		throw new Error("Invalid request");
	const name = parseMerchant(merchant);
	return {
		...parseKey(raw),
		category,
		remember: remember === true,
		...(name && { merchant: name }),
	};
}

function parseMerchant(raw: unknown): string {
	if (raw === undefined) return "";
	if (typeof raw !== "string" || raw.includes("\0"))
		throw new Error("Invalid request");
	const name = raw.trim();
	if (name.length > MAX_MERCHANT_LENGTH) throw new Error("Invalid request");
	return name;
}

export async function loadReview(
	sql: postgres.Sql,
	userId: string,
): Promise<ReviewPage> {
	const [rows, categories] = await Promise.all([
		listReview(sql, userId),
		listCategories(sql),
	]);
	return { rows, categories };
}

export async function recategorize(
	sql: postgres.Sql,
	userId: string,
	{ id, version, category, remember, merchant }: RecategorizeInput,
): Promise<RecategorizeResult> {
	try {
		return {
			result: await recategorizeTransaction(
				sql,
				userId,
				id,
				version,
				category,
				remember,
				merchant,
			),
		};
	} catch (e) {
		if (isMissingCategory(e)) return { result: "invalid" };
		throw e;
	}
}

// For the sidebar, on every page: null when it can't be had, so a page never fails over it.
export function reviewCount(
	getUserId: () => Promise<string>,
	count: (userId: string) => Promise<number>,
): Promise<number | null> {
	return runAsUser(getUserId, count).catch(() => null);
}
