import {
	Button,
	Checkbox,
	type CSSVariablesResolver,
	createTheme,
	Drawer,
	type MantineColorsTuple,
	Modal,
} from "@mantine/core";

// Kintarō's bib (spec: Look and feel). Indigo ground, gold for the brand and primary actions,
// beni red for spending and errors, tokiwa green for income and savings.
export const tokens = {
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
} as const;

// Mantine wants 10 shades per colour, light to dark. The spec hexes sit at fixed shades; the
// rest are interpolated by hand.
const kin: MantineColorsTuple = [
	"#FDF8E7",
	tokens.goldSoft,
	"#F6E3A3",
	"#F1D576",
	"#EBC54B",
	tokens.gold,
	"#C99A12",
	"#A47D08",
	tokens.goldText,
	"#5C4400",
];

const tetsukon: MantineColorsTuple = [
	tokens.mist,
	tokens.rule,
	tokens.barMuted,
	"#A9B1CB",
	tokens.ink3,
	"#6F7690",
	tokens.ink2,
	"#3C4463",
	"#2A3252",
	tokens.indigo,
];

const beni: MantineColorsTuple = [
	"#FDF0F3",
	tokens.beniSoft,
	"#F5BCC9",
	"#EE8FA5",
	"#E65D7E",
	"#DE2E5A",
	tokens.beni,
	"#B30030",
	"#8E0026",
	"#6A001C",
];

const tokiwa: MantineColorsTuple = [
	"#F0F8F4",
	tokens.tokiwaSoft,
	"#BFE0CF",
	"#96CBB0",
	"#6CB391",
	"#489A74",
	tokens.tokiwa,
	"#24664A",
	"#1B4F39",
	"#123828",
];

const sans = "'Schibsted Grotesk', system-ui, sans-serif";

const panel = { backgroundColor: tokens.panel };

export const theme = createTheme({
	colors: { kin, tetsukon, beni, tokiwa },
	primaryColor: "kin",
	primaryShade: 5,
	fontFamily: sans,
	headings: { fontFamily: sans, fontWeight: "700" },
	defaultRadius: "md",
	radius: { md: "12px" },
	black: tokens.indigo,
	// The navbar collapses below 960 px (spec); md is the breakpoint the shell uses.
	breakpoints: { md: "60em" },
	components: {
		// Panels, not page: Mantine would give them the mist body colour.
		Drawer: Drawer.extend({ styles: { content: panel, header: panel } }),
		// An indigo tick: white on gold fails contrast.
		Checkbox: Checkbox.extend({ defaultProps: { iconColor: tokens.indigo } }),
		Modal: Modal.extend({ styles: { content: panel, header: panel } }),
		// Gold buttons carry indigo text: gold on white, or white on gold, fails contrast.
		Button: Button.extend({
			vars: (_theme, props) =>
				props.variant === undefined || props.variant === "filled"
					? { root: { "--button-color": tokens.indigo } }
					: { root: {} },
		}),
	},
});

// Page background and error colour. Passed to MantineProvider; plain CSS on :root loses to
// Mantine's own [data-mantine-color-scheme] selector.
export const cssVariablesResolver: CSSVariablesResolver = () => ({
	variables: {},
	light: {
		"--mantine-color-body": tokens.mist,
		"--mantine-color-error": tokens.beni,
		// Mantine's grey is too faint to read on white.
		"--mantine-color-placeholder": tokens.ink2,
	},
	dark: {},
});
