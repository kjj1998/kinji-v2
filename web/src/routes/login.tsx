import {
	Button,
	Center,
	Paper,
	PasswordInput,
	Stack,
	Text,
	TextInput,
	Title,
} from "@mantine/core";
import { createFileRoute, redirect, useRouter } from "@tanstack/react-router";
import { type FormEvent, useState } from "react";
import { KinjiMark } from "../components/KinjiMark";
import { authClient } from "../lib/auth-client";
import { loginErrorMessage } from "../lib/login";
import { safeRedirect } from "../lib/redirect";
import { getSessionUserId } from "../server/session";
import { tokens } from "../theme";

export const Route = createFileRoute("/login")({
	validateSearch: (search: Record<string, unknown>): { redirect?: string } => ({
		redirect: typeof search.redirect === "string" ? search.redirect : undefined,
	}),
	// Already signed in: skip the form.
	beforeLoad: async ({ search }) => {
		if (await getSessionUserId()) {
			throw redirect({ href: safeRedirect(search.redirect) });
		}
	},
	head: () => ({ meta: [{ title: "Log in · kinji" }] }),
	component: LoginPage,
});

function LoginPage() {
	const search = Route.useSearch();
	const router = useRouter();
	const [error, setError] = useState<string | null>(null);
	const [pending, setPending] = useState(false);

	async function onSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const form = new FormData(event.currentTarget);
		setPending(true);
		setError(null);
		let failure: unknown = null;
		try {
			const result = await authClient.signIn.username({
				username: String(form.get("username") ?? ""),
				password: String(form.get("password") ?? ""),
			});
			failure = result.error;
		} catch (e) {
			failure = e ?? "network";
		}
		if (failure) {
			setError(loginErrorMessage(failure));
			setPending(false);
			return;
		}
		await router.invalidate();
		await router.navigate({ href: safeRedirect(search.redirect) });
	}

	return (
		<Center mih="100vh" p="md">
			<Paper w="100%" maw={380} p="xl" radius="md" bg={tokens.panel}>
				<form onSubmit={onSubmit} noValidate={false}>
					<Stack gap="md">
						<KinjiMark />
						<Title order={1} size="h3" mt="sm">
							Log in
						</Title>
						<TextInput
							label="Username"
							name="username"
							autoComplete="username"
							autoCapitalize="none"
							spellCheck={false}
							required
						/>
						<PasswordInput
							label="Password"
							name="password"
							autoComplete="current-password"
							required
						/>
						{error && (
							<Text c={tokens.beni} size="sm" role="alert">
								{error}
							</Text>
						)}
						<Button type="submit" fullWidth loading={pending} mt="xs">
							Log in
						</Button>
					</Stack>
				</form>
			</Paper>
		</Center>
	);
}
