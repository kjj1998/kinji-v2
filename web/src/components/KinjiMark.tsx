import { tokens } from "../theme";

// The brand: Kintarō's gold bib with 金 in indigo, then the wordmark. `onDark` for the indigo
// sidebar, otherwise for white cards.
export function KinjiMark({ onDark = false }: { onDark?: boolean }) {
	return (
		<span
			role="img"
			aria-label="kinji"
			style={{ display: "inline-flex", alignItems: "center", gap: 10 }}
		>
			<span
				aria-hidden="true"
				style={{
					width: 30,
					height: 34,
					background: tokens.gold,
					clipPath: "polygon(0 0,100% 0,100% 62%,50% 100%,0 62%)",
					display: "inline-flex",
					justifyContent: "center",
					paddingTop: 3,
					color: tokens.indigo,
					fontFamily: "'Noto Serif JP', serif",
					fontWeight: 800,
					fontSize: 17,
					lineHeight: 1,
				}}
			>
				金
			</span>
			<span
				aria-hidden="true"
				style={{
					color: onDark ? "#FFFFFF" : tokens.indigo,
					fontWeight: 700,
					fontSize: 21,
					letterSpacing: "-0.02em",
				}}
			>
				kinji
			</span>
		</span>
	);
}
