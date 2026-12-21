import { Text, Title } from "@mantine/core";
import { tokens } from "../theme";

// Stand-in for pages that later slices build.
export function ComingSoon({ title }: { title: string }) {
	return (
		<>
			<Title order={1} size="h2">
				{title}
			</Title>
			<Text c={tokens.ink2} mt="xs">
				Coming soon
			</Text>
		</>
	);
}
