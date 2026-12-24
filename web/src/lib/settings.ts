// The settings page's tabs and limits.

export const TABS = [{ value: "tokens", label: "Tokens" }] as const;
export type Tab = (typeof TABS)[number]["value"];

export function parseTab(raw: unknown): Tab {
	return TABS.find((tab) => tab.value === raw)?.value ?? "tokens";
}

export const MAX_TOKEN_NAME = 50;
