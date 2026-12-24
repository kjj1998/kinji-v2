import { CloseButton, Stack, Text, Title } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { createFileRoute, useRouter } from "@tanstack/react-router";
import { type FocusEvent, useEffect, useRef, useState } from "react";
import { LoadError } from "../../components/LoadError";
import { type Picked, ReviewCard } from "../../components/ReviewCard";
import { StaleNotice } from "../../components/StaleNotice";
import {
	type DrawerMode,
	TransactionDrawer,
} from "../../components/TransactionDrawer";
import { keepLast } from "../../lib/keep-last";
import {
	type Leaving,
	leavingNotice,
	neighbour,
	waitingLabel,
} from "../../lib/review-card";
import { merchantName } from "../../lib/transaction-display";
import type { ReviewRow } from "../../server/db/review";
import { getReviewPage } from "../../server/review";
import type { ReviewPage as ReviewPageData } from "../../server/review-logic";
import { tokens } from "../../theme";

const kept = keepLast<ReviewPageData>();

export const Route = createFileRoute("/_authed/review")({
	loader: ({ cause }) => kept.load("review", cause, () => getReviewPage()),
	head: () => ({ meta: [{ title: "Review · kinji" }] }),
	component: ReviewPage,
	errorComponent: LoadError,
});

// Longer than a double click.
const SETTLE_MS = 500;

function ReviewPage() {
	const data = Route.useLoaderData();
	useEffect(() => kept.shown("review", data));
	const { rows, categories, stale } = data;
	const router = useRouter();
	// Handled on this page. Hidden at once, and kept hidden: with two in quick succession, the first
	// reload can still list the second.
	const [handled, setHandled] = useState<ReadonlySet<string>>(new Set());
	// Kept until dismissed: another payment's success must not hide them.
	const [notices, setNotices] = useState<string[]>([]);
	const lastLeft = useRef(Number.NEGATIVE_INFINITY);
	const [mode, setMode] = useState<DrawerMode>({ kind: "add" });
	const [opened, drawer] = useDisclosure(false);

	const waiting = rows.filter((row) => !handled.has(row.id));
	const focus = useFocusAfterLeaving(
		waiting.map((row) => row.id),
		opened,
	);

	function leave(row: ReviewRow, leaving: Leaving) {
		lastLeft.current = performance.now();
		setHandled((previous) => new Set(previous).add(row.id));
		const text = leavingNotice(merchantName(row), leaving);
		if (text) setNotices((previous) => [...previous, text]);
		return router.invalidate();
	}

	function edit(row: ReviewRow, picked?: Picked) {
		setMode({ kind: "edit", row, picked });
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
			{stale && <StaleNotice />}

			<Stack gap="md" onFocusCapture={focus.track}>
				{waiting.map((row) => (
					<ReviewCard
						key={row.id}
						row={row}
						categories={categories}
						onLeave={(leaving) => leave(row, leaving)}
						// sync: resolve once the new rows are in, not when loading starts.
						onReload={() => router.invalidate({ sync: true })}
						onEdit={(picked) => edit(row, picked)}
						justMoved={() => performance.now() - lastLeft.current < SETTLE_MS}
					/>
				))}
			</Stack>

			{/* On screen however far down the card was. The status element is always there, so screen
			    readers notice when text appears in it. */}
			<div
				className="kinji-notice"
				data-shown={notices.length > 0 || undefined}
			>
				<Stack gap={4} role="status">
					{notices.map((text) => (
						<Text key={text}>{text}</Text>
					))}
				</Stack>
				{notices.length > 0 && (
					<CloseButton
						variant="transparent"
						c="white"
						aria-label="Dismiss"
						onClick={() => setNotices([])}
					/>
				)}
			</div>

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
