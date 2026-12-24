import { AppShell, Box, Burger, Group, Stack, Text } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import {
	createFileRoute,
	Link,
	Outlet,
	redirect,
	useRouter,
} from "@tanstack/react-router";
import { useEffect } from "react";
import { KinjiMark } from "../components/KinjiMark";
import { LoadError } from "../components/LoadError";
import { authClient } from "../lib/auth-client";
import { keepLast } from "../lib/keep-last";
import { getReviewCount } from "../server/review";
import { getSessionUser, type SessionUser } from "../server/session";
import { tokens } from "../theme";

const kept = keepLast<{ user: SessionUser }>();

// Every page except /login sits under this layout. The guard is for navigation only: server
// functions check the session themselves (requireSessionUserId).
export const Route = createFileRoute("/_authed")({
	beforeLoad: ({ location, cause }) =>
		// With the connection down, the pages already loaded stay usable.
		kept.load("user", cause, async () => {
			const user = await getSessionUser();
			if (!user) {
				throw redirect({ to: "/login", search: { redirect: location.href } });
			}
			return { user };
		}),
	// Runs again on every navigation and after every change, so the count stays right.
	// Never fails the layout: a request that gets lost means no number, like any other failure.
	loader: () => getReviewCount().catch(() => null),
	component: AuthedLayout,
	// The session lookup itself can fail, e.g. when the database is down.
	errorComponent: LoadError,
});

const links = [
	{ to: "/", label: "Dashboard" },
	{ to: "/transactions", label: "Transactions" },
	{ to: "/review", label: "Review" },
	{ to: "/settings", label: "Settings" },
] as const;

function AuthedLayout() {
	const { user } = Route.useRouteContext();
	useEffect(() => kept.shown("user", { user, stale: false }));
	// null when it couldn't be loaded.
	const waiting = Route.useLoaderData() ?? 0;
	const router = useRouter();
	const [opened, { toggle, close }] = useDisclosure(false);

	async function logOut() {
		await authClient.signOut();
		await router.invalidate();
		await router.navigate({ to: "/login" });
	}

	return (
		<AppShell
			header={{ height: { base: 56, md: 0 } }}
			navbar={{ width: 208, breakpoint: "md", collapsed: { mobile: !opened } }}
			padding="lg"
		>
			<AppShell.Header hiddenFrom="md" bg={tokens.indigo} withBorder={false}>
				<Group h="100%" px="md" gap="sm">
					<Burger
						opened={opened}
						onClick={toggle}
						size="sm"
						color={tokens.navText}
						aria-label="Toggle navigation"
					/>
					<KinjiMark onDark />
				</Group>
			</AppShell.Header>

			<AppShell.Navbar bg={tokens.indigo} p="md" withBorder={false}>
				<Box visibleFrom="md" mb="xl" mt={4}>
					<KinjiMark onDark />
				</Box>
				<Stack component="nav" gap={4} style={{ flex: 1 }}>
					{links.map((l) => (
						<Link
							key={l.to}
							to={l.to}
							className="kinji-nav"
							activeOptions={{ exact: l.to === "/" }}
							onClick={close}
							aria-label={
								l.to === "/review" && waiting > 0
									? `Review, ${waiting} waiting`
									: undefined
							}
						>
							{l.label}
							{l.to === "/review" && waiting > 0 && (
								<span className="kinji-count">{waiting}</span>
							)}
						</Link>
					))}
				</Stack>
				<Stack gap={4}>
					<Text size="sm" c={tokens.ink3} px={12}>
						{user.displayName}
					</Text>
					<button type="button" className="kinji-nav" onClick={logOut}>
						Log out
					</button>
				</Stack>
			</AppShell.Navbar>

			<AppShell.Main>
				<Outlet />
			</AppShell.Main>
		</AppShell>
	);
}
