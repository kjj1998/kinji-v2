import { Button, Stack, Text } from "@mantine/core";
import { useRouter } from "@tanstack/react-router";
import { useState } from "react";

// Shown in place of a page whose data didn't load. It doesn't show the error itself, which may be
// the browser's ("Failed to fetch") or a library's.
export function LoadError() {
	const router = useRouter();
	const [pending, setPending] = useState(false);

	async function retry() {
		setPending(true);
		await router.invalidate();
		setPending(false);
	}

	return (
		<Stack align="flex-start" gap="sm" p="lg" role="alert">
			<Text>
				Couldn't load this page. Check your connection, or try again in a
				minute.
			</Text>
			<Button onClick={retry} loading={pending}>
				Try again
			</Button>
		</Stack>
	);
}
