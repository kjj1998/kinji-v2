// Money is integer cents everywhere. Typed dollars are read as text, never as a float:
// 0.29 * 100 is 28.999999999999996.

const DOLLARS = /^\$?(\d+|\d{1,3}(?:,\d{3})+)(?:\.(\d{1,2}))?$/;

// "$1,234.5" -> 123450. null when it isn't an amount.
export function parseDollars(input: string): number | null {
	const match = DOLLARS.exec(input.trim());
	if (!match) return null;
	const [, whole = "", fraction = ""] = match;
	const cents = Number(whole.replaceAll(",", "") + fraction.padEnd(2, "0"));
	return Number.isSafeInteger(cents) ? cents : null;
}

// 123456 -> "1234.56", for the amount input.
export function formatDollars(cents: number): string {
	const digits = String(Math.abs(cents)).padStart(3, "0");
	const sign = cents < 0 ? "-" : "";
	return `${sign}${digits.slice(0, -2)}.${digits.slice(-2)}`;
}

// 123456 SGD -> "$1,234.56", 1230 USD -> "USD 12.30". Same shape as the bot's formatAmount, plus
// thousands separators.
export function formatAmount(cents: number, currency: string): string {
	const sign = cents < 0 ? "-" : "";
	const dollars = formatDollars(Math.abs(cents)).replace(
		/\B(?=(\d{3})+\.)/g,
		",",
	);
	return sign + (currency === "SGD" ? "$" : `${currency} `) + dollars;
}

// 127240 -> "$1,272", for headlines and chart labels. SGD only.
export function formatWholeDollars(cents: number): string {
	const dollars = Math.round(Math.abs(cents) / 100) * 100;
	return formatAmount(cents < 0 ? 0 - dollars : dollars, "SGD").slice(0, -3);
}
