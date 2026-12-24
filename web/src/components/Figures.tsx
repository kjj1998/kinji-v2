// An amount whose digits line up in a column. Schibsted Grotesk's tabular figures also widen "."
// and "," ("$5 . 60"), so only the digits use them, even inside tabular text.
export function Figures({ children }: { children: string }) {
	return children.split(/(\d+)/).map((part, i) => (
		<span
			// biome-ignore lint/suspicious/noArrayIndexKey: the parts have no identity but their place
			key={i}
			style={{
				fontVariantNumeric: /^\d/.test(part) ? "tabular-nums" : "normal",
			}}
		>
			{part}
		</span>
	));
}
