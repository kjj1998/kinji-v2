import { Button, Group, Text } from "@mantine/core";
import { useRouter } from "@tanstack/react-router";
import { useState } from "react";
import { tokens } from "../theme";

// Shown on a page whose last refresh failed (lib/keep-last.ts).
export function StaleNotice() {
	const router = useRouter();
	const [pending, setPending] = useState(false);

	async function retry() {
		setPending(true);
		await router.invalidate({ sync: true });
		setPending(false);
	}

	return (
		<Group role="alert" gap="sm">
			<Text c={tokens.beni}>
				Couldn't refresh this page, so it may be out of date.
			</Text>
			<Button size="xs" variant="default" onClick={retry} loading={pending}>
				Try again
			</Button>
		</Group>
	);
}
