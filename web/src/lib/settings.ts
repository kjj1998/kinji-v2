// The settings page's tabs and limits.

export const TABS = [
	{ value: "tokens", label: "Tokens" },
	{ value: "merchants", label: "Merchants" },
	{ value: "categories", label: "Categories" },
	{ value: "telegram", label: "Telegram" },
] as const;
export type Tab = (typeof TABS)[number]["value"];

export function parseTab(raw: unknown): Tab {
	return TABS.find((tab) => tab.value === raw)?.value ?? "tokens";
}

export const MAX_TOKEN_NAME = 50;
export const MAX_MERCHANT = 200;

// Whether a remembered merchant matches the filter box, by either name or its category.
export function matchesFilter(
	row: { merchant: string; rawName: string; category: string },
	filter: string,
): boolean {
	const text = filter.trim().toLowerCase();
	return [row.merchant, row.rawName, row.category].some((value) =>
		value.toLowerCase().includes(text),
	);
}
