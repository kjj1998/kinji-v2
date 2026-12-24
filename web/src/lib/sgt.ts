// Times are stored in UTC and shown in Singapore time. SGT is a fixed +08:00 with no daylight
// saving, so shifting by 8 hours and reading the UTC fields gives the SGT clock, whatever time zone
// the browser or server is in.

const SGT_OFFSET_MS = 8 * 60 * 60 * 1000;
export const DAY_MS = 24 * 60 * 60 * 1000;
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

export function addMonths(month: Month, n: number): Month {
	const { year, index } = splitMonth(month);
	return new Date(Date.UTC(year, index + n)).toISOString().slice(0, 7);
}

// The SGT date, "2026-12-20".
export function sgtDay(at: Date): string {
	return sgtClock(at).toISOString().slice(0, 10);
}

// What a month is compared with: all of the month before, or for the current month the same days of
// it, so a part month is never held against a whole one. throughDay is the last of those days, null
// when they are the whole month (on 31 March, all of February).
export function comparisonRange(
	month: Month,
	now: Date,
): { start: Date; end: Date; throughDay: number | null } {
	const { start, end } = monthRange(addMonths(month, -1));
	if (month !== currentMonth(now)) return { start, end, throughDay: null };
	const day = sgtClock(now).getUTCDate();
	const sameDays = new Date(start.getTime() + day * DAY_MS);
	return sameDays < end
		? { start, end: sameDays, throughDay: day }
		: { start, end, throughDay: null };
}

// "December".
export function monthName(month: Month): string {
	return MONTHS[splitMonth(month).index] ?? "";
}

// "December", or "December 2025" when that isn't this year.
export function monthInSentence(month: Month, now: Date): string {
	return month.slice(0, 4) === currentMonth(now).slice(0, 4)
		? monthName(month)
		: monthLabel(month);
}

// "20 Dec" from "2026-12-20", with "Sun " in front when asked.
export function dayLabel(day: string, withWeekday = false): string {
	const at = new Date(`${day}T00:00:00Z`);
	const text = `${at.getUTCDate()} ${MONTHS[at.getUTCMonth()]?.slice(0, 3)}`;
	return withWeekday ? `${DAYS[at.getUTCDay()]} ${text}` : text;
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
	const day = sgtDay(new Date(iso));
	return `${dayLabel(day, true)}, ${sgtTime(new Date(iso))}`;
}

// "22 Dec 2026", for dates that can be years old.
export function sgtDate(iso: string): string {
	const day = sgtDay(new Date(iso));
	return `${dayLabel(day)} ${day.slice(0, 4)}`;
}

// "10:42".
export function sgtTime(at: Date): string {
	return sgtClock(at).toISOString().slice(11, 16);
}
