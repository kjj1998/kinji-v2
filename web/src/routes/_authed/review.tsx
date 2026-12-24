import { Stack, Text, Title } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { createFileRoute, useRouter } from "@tanstack/react-router";
import { type FocusEvent, useEffect, useRef, useState } from "react";
import { LoadError } from "../../components/LoadError";
import { type Leaving, ReviewCard } from "../../components/ReviewCard";
import {
	type DrawerMode,
	TransactionDrawer,
} from "../../components/TransactionDrawer";
import { neighbour, waitingLabel } from "../../lib/review-card";
import { merchantName } from "../../lib/transaction-display";
import type { ReviewRow } from "../../server/db/review";
import { getReviewPage } from "../../server/review";
import { tokens } from "../../theme";

export const Route = createFileRoute("/_authed/review")({
	loader: () => getReviewPage(),
	head: () => ({ meta: [{ title: "Review · kinji" }] }),
	component: ReviewPage,
	errorComponent: LoadError,
});

function ReviewPage() {
	const { rows, categories } = Route.useLoaderData();
	const router = useRouter();
	// Handled on this page. Hidden at once, and kept hidden: with two in quick succession, the first
	// reload can still list the second.
	const [handled, setHandled] = useState<ReadonlySet<string>>(new Set());
	const [notice, setNotice] = useState<string | null>(null);
	const [mode, setMode] = useState<DrawerMode>({ kind: "add" });
	const [opened, drawer] = useDisclosure(false);

	const waiting = rows.filter((row) => !handled.has(row.id));
	const focus = useFocusAfterLeaving(
		waiting.map((row) => row.id),
		opened,
	);

	function leave(row: ReviewRow, how: Leaving) {
		const name = merchantName(row) ?? "Unknown merchant";
		setHandled((previous) => new Set(previous).add(row.id));
		setNotice(
			how === "reviewed"
				? `Already reviewed: ${name}.`
				: how === "gone"
					? `This transaction was deleted: ${name}.`
					: null,
		);
		return router.invalidate();
	}

	function edit(row: ReviewRow) {
		setMode({ kind: "edit", row });
		drawer.open();
	}

	return (
		<Stack gap="lg" maw={680}>
			<div>
				<Title order={1} size="h2" tabIndex={-1} ref={focus.heading}>
					Review
				</Title>
				<Text c={tokens.ink2} role="status">
					{waiting.length > 0
						? waitingLabel(waiting.length)
						: "Nothing to review. New payments that need a look will show up here."}
				</Text>
			</div>
			{/* Always there, so screen readers notice when text appears in it. */}
			<Text role="status" style={{ display: notice ? undefined : "contents" }}>
				{notice}
			</Text>

			<Stack gap="md" onFocusCapture={focus.track}>
				{waiting.map((row) => (
					<ReviewCard
						key={row.id}
						row={row}
						categories={categories}
						onLeave={(how) => leave(row, how)}
						onReload={() => router.invalidate()}
						onEdit={() => edit(row)}
					/>
				))}
			</Stack>

			<TransactionDrawer
				opened={opened}
				mode={mode}
				categories={categories}
				onClose={drawer.close}
				onDone={() => router.invalidate()}
			/>
		</Stack>
	);
}

// When the card being used leaves the list, its focus would be lost. Moves it to the next card, or
// to the heading after the last one, and leaves it alone when it is already somewhere else.
function useFocusAfterLeaving(ids: string[], drawerOpened: boolean) {
	const heading = useRef<HTMLHeadingElement>(null);
	const last = useRef<string>(undefined);
	const known = useRef(ids);

	useEffect(() => {
		if (drawerOpened) return;
		const before = known.current;
		known.current = ids;
		const left = last.current;
		if (!left || ids.includes(left) || !before.includes(left)) return;
		const active = document.activeElement;
		// The drawer still holds focus while it slides shut.
		if (active !== document.body && !active?.closest('[role="dialog"]')) return;
		const next = neighbour(left, before, ids);
		if (next) document.getElementById(`review-${next}`)?.focus();
		else heading.current?.focus();
	});

	return {
		heading,
		track: (event: FocusEvent<HTMLElement>) => {
			const card = event.target.closest(".kinji-review-card");
			if (card) last.current = card.id.replace("review-", "");
		},
	};
}
