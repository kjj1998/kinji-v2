// Times are stored in UTC and shown in Singapore time. SGT is a fixed +08:00 with no daylight
// saving, so shifting by 8 hours and reading the UTC fields gives the SGT clock, whatever time zone
// the browser or server is in.

const SGT_OFFSET_MS = 8 * 60 * 60 * 1000;
const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = [
	"January",
	"February",
	"March",
	"April",
	"May",
	"June",
	"July",
	"August",
	"September",
	"October",
	"November",
	"December",
];

// An SGT calendar month, "2026-12".
export type Month = string;

// A Date whose UTC fields read as the SGT clock. Only for formatting, never for storing.
function sgtClock(at: Date): Date {
	return new Date(at.getTime() + SGT_OFFSET_MS);
}

function splitMonth(month: Month): { year: number; index: number } {
	return { year: Number(month.slice(0, 4)), index: Number(month.slice(5)) - 1 };
}

export function parseMonth(input: unknown): Month | null {
	if (typeof input !== "string") return null;
	return /^[1-9]\d{3}-(0[1-9]|1[0-2])$/.test(input) ? input : null;
}

export function currentMonth(now: Date): Month {
	return sgtClock(now).toISOString().slice(0, 7);
}

// The month as a half-open UTC range: start <= occurred_at < end.
export function monthRange(month: Month): { start: Date; end: Date } {
	const { year, index } = splitMonth(month);
	return {
		start: new Date(Date.UTC(year, index) - SGT_OFFSET_MS),
		end: new Date(Date.UTC(year, index + 1) - SGT_OFFSET_MS),
	};
}

export function monthLabel(month: Month): string {
	const { year, index } = splitMonth(month);
	return `${MONTHS[index]} ${year}`;
}

// UTC instant -> the value of an <input type="datetime-local">, on the SGT clock.
export function toSgtInput(iso: string): string {
	return sgtClock(new Date(iso)).toISOString().slice(0, 16);
}

// The reverse. null for anything that isn't a real date and time: Date rolls 30 Feb over to
// 2 March, so the result has to read back as what was typed.
export function fromSgtInput(input: string): string | null {
	if (!/^[1-9]\d{3}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(input)) return null;
	const at = new Date(`${input}:00+08:00`);
	if (Number.isNaN(at.getTime())) return null;
	const iso = at.toISOString();
	return toSgtInput(iso) === input ? iso : null;
}

// "Tue 22 Dec, 10:42", as on the bot's cards.
export function formatSgt(iso: string): string {
	const at = sgtClock(new Date(iso));
	const month = MONTHS[at.getUTCMonth()]?.slice(0, 3);
	const time = at.toISOString().slice(11, 16);
	return `${DAYS[at.getUTCDay()]} ${at.getUTCDate()} ${month}, ${time}`;
}
