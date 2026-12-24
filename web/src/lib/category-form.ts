// The category form's rules and wording. Used by the page for quick feedback and by the server
// function, which can't trust what it is sent.

import { CATEGORY_TYPES, type CategoryType } from "../server/db/enums";

// Enrich's instructions to the AI mention these by name (lambdas/internal/llm/prompt.go), so only
// their descriptions can change.
export const FIXED: readonly string[] = ["Food", "Credit", "Transfer"];

// Telegram's limit on a button's data leaves this much for the name (bot/callbacks.go).
const MAX_NAME_BYTES = 23;
// Descriptions go into every request to the AI.
export const MAX_DESCRIPTION = 300;

export interface CategoryValues {
	name: string;
	type: CategoryType;
	description: string;
}

export type CategoryErrors = Partial<Record<keyof CategoryValues, string>>;

export type CategoryResult =
	| { ok: true; value: CategoryValues }
	| { ok: false; errors: CategoryErrors };

// others: the names already in use, without the one being edited.
export function validateCategory(
	raw: unknown,
	others: string[],
): CategoryResult {
	const fields: Partial<Record<string, unknown>> =
		typeof raw === "object" && raw !== null ? { ...raw } : {};
	// One line, because each category is one line of the AI's instructions, and nothing invisible.
	const text = (value: unknown) =>
		typeof value === "string"
			? value
					.replace(/[\s\p{Cc}]+/gu, " ")
					.replace(/\p{Cf}/gu, "")
					.trim()
					.normalize("NFC")
			: "";
	const errors: CategoryErrors = {};

	const name = text(fields.name);
	const taken = others.find(
		(other) => other.toLowerCase() === name.toLowerCase(),
	);
	if (!/[\p{L}\p{N}]/u.test(name)) errors.name = "Enter a name";
	else if (name.includes(":")) errors.name = "Leave out the colon";
	else if (new TextEncoder().encode(name).length > MAX_NAME_BYTES)
		errors.name =
			"Use a shorter name: up to 23 letters, fewer with accents or other scripts";
	else if (taken) errors.name = `You already have ${taken}`;

	const type = CATEGORY_TYPES.find((known) => known === fields.type);
	if (!type) errors.type = "Pick a type";

	const description = text(fields.description);
	if (!description) errors.description = "Describe what belongs here";
	else if (description.length > MAX_DESCRIPTION)
		errors.description = "Keep the description to 300 characters";

	if (!type || Object.keys(errors).length > 0) return { ok: false, errors };
	return { ok: true, value: { name, type, description } };
}

export interface CategoryUse {
	name: string;
	payments: number;
	merchants: number;
	// Payments the AI first put here, wherever they are now.
	guesses: number;
}

const count = (n: number, noun: string) =>
	`${n.toLocaleString("en-SG")} ${noun}${n === 1 ? "" : "s"}`;

// For the list.
export function usage({ payments, merchants, guesses }: CategoryUse): string {
	if (payments + merchants + guesses === 0) return "Not used yet";
	const parts = [count(payments, "payment")];
	if (merchants > 0) parts.push(count(merchants, "remembered merchant"));
	return parts.join(", ");
}

// null when it can be. The database refuses for the same reasons.
export function cannotDelete(use: CategoryUse): string | null {
	const { name, payments, merchants, guesses } = use;
	const users = [
		payments > 0 && count(payments, "payment"),
		merchants > 0 && count(merchants, "remembered merchant"),
	].filter((part) => part !== false);
	const start = `${name} can't be deleted: `;
	// Checked first: moving payments away doesn't help, because the first pick is never changed.
	if (guesses > 0)
		return `${start}it was the AI's first pick for ${count(guesses, "payment")}, and Kinji keeps that record. You can rename it instead.`;
	if (users.length > 0)
		return `${start}it's used by ${users.join(" and ")}. Move them to another category first, or rename it.`;
	return null;
}

const COUNTS: Record<CategoryType, string> = {
	expense: "count as spending",
	income: "count toward income",
	credit: "count toward net savings only",
	transfer: "no longer count in any total",
};

// Asked before a type change: totals are worked out from the category's type each time.
export function recountText(type: CategoryType, payments: number): string {
	return `${count(payments, "payment")}, past months included, will ${COUNTS[type]}.`;
}

// After a rename: other descriptions that still use the old name, which the AI would read as a
// category that doesn't exist. null when there are none.
export function mentioning(
	rows: { name: string; description: string }[],
	oldName: string,
	newName: string,
): string | null {
	const word = new RegExp(
		`(?<![\\p{L}\\p{N}])${oldName.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}(?![\\p{L}\\p{N}])`,
		"u",
	);
	const names = rows
		.filter(
			({ name, description }) => name !== newName && word.test(description),
		)
		.map(({ name }) => name);
	if (names.length === 0) return null;
	return names.length === 1
		? `${names[0]}'s description still mentions ${oldName}. Edit it so the AI isn't confused.`
		: `The descriptions of ${names.slice(0, -1).join(", ")} and ${names.at(-1)} still mention ${oldName}. Edit them so the AI isn't confused.`;
}
