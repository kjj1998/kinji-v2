import { expect, test } from "vitest";
import { theme, tokens } from "./theme";

test("tokens match the spec", () =>
	expect(tokens).toEqual({
		indigo: "#1B2340",
		ink2: "#565E78",
		ink3: "#8E94A8",
		gold: "#E6B422",
		goldText: "#7A5B00",
		goldSoft: "#FBF1CF",
		beni: "#D7003A",
		beniSoft: "#FBE3E8",
		tokiwa: "#2E7D5B",
		tokiwaSoft: "#E0F0E8",
		mist: "#F3F4F7",
		panel: "#FFFFFF",
		rule: "#E7E9F0",
		barMuted: "#CBD1E4",
		navText: "#C9CFE3",
	}));

test("custom colours have 10 shades and pin the spec hexes", () => {
	for (const c of ["kin", "tetsukon", "beni", "tokiwa"])
		expect(theme.colors?.[c]).toHaveLength(10);
	expect(theme.colors?.kin?.[5]).toBe("#E6B422");
	expect(theme.colors?.tetsukon?.[9]).toBe("#1B2340");
	expect(theme.colors?.beni?.[6]).toBe("#D7003A");
	expect(theme.colors?.tokiwa?.[6]).toBe("#2E7D5B");
	expect(theme.primaryColor).toBe("kin");
	expect(theme.defaultRadius).toBe("md");
});
