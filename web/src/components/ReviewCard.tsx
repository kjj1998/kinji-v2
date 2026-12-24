import {
	Button,
	Checkbox,
	Fieldset,
	Group,
	Paper,
	Select,
	Stack,
	Text,
} from "@mantine/core";
import { useServerFn } from "@tanstack/react-start";
import { type MouseEvent, useRef, useState } from "react";
import {
	type Leaving,
	mainAction,
	offersRememberCategory,
	suggestion,
} from "../lib/review-card";
import { formatSgt } from "../lib/sgt";
import { merchantName, signedAmount } from "../lib/transaction-display";
import { categoryOptions } from "../lib/transaction-drawer";
import type { ReviewRow } from "../server/db/review";
import type { CategoryRow } from "../server/db/transactions";
import { approveReview, recategorizeReview } from "../server/review";
import { getTransactionById, removeTransaction } from "../server/transactions";
import { tokens } from "../theme";
import { Confirm } from "./Confirm";
import { Figures } from "./Figures";

export interface Picked {
	category: string;
	remember: boolean;
}

interface ReviewCardProps {
	row: ReviewRow;
	categories: CategoryRow[];
	// The payment no longer needs review.
	onLeave: (leaving: Leaving) => void;
	// Reloads the list. Resolves when the new rows are in.
	onReload: () => Promise<void>;
	// picked: the category chosen here and not saved yet.
	onEdit: (picked?: Picked) => void;
	// True just after another card left: this one may have moved under a double click.
	justMoved: () => boolean;
}

type Pending = "save" | "delete" | null;

const SAVE_FAILED =
	"Couldn't save this. Check your connection, or try again in a minute.";
const DELETE_FAILED =
	"Couldn't delete this. Check your connection, or try again in a minute.";

// One payment waiting for review.
export function ReviewCard({
	row,
	categories,
	onLeave,
	onReload,
	onEdit,
	justMoved,
}: ReviewCardProps) {
	const [picked, setPicked] = useState<string | null>(null);
	const [remember, setRemember] = useState(false);
	const [notice, setNotice] = useState<string | null>(null);
	const [pending, setPending] = useState<Pending>(null);
	const [confirmingDelete, setConfirmingDelete] = useState(false);
	const busy = useRef(false);

	const approve = useServerFn(approveReview);
	const recategorize = useServerFn(recategorizeReview);
	const remove = useServerFn(removeTransaction);
	const load = useServerFn(getTransactionById);

	const name = merchantName(row) ?? "Unknown merchant";
	const suggested = suggestion(row);
	const main = mainAction(row, picked);
	const rememberOffered = offersRememberCategory(row, picked);
	const details = [formatSgt(row.occurredAt), row.card].filter(Boolean);

	// One request at a time, even for two clicks before the button is redrawn. A signed-out request
	// resolves to undefined: useServerFn is already on its way to the login page.
	async function send(
		action: "save" | "delete",
		failure: string,
		work: () => Promise<void>,
	) {
		if (busy.current) return;
		busy.current = true;
		setPending(action);
		setNotice(null);
		try {
			await work();
		} catch {
			setNotice(failure);
		} finally {
			busy.current = false;
			setPending(null);
		}
	}

	async function showLatest(message: string) {
		await onReload();
		setPicked(null);
		setRemember(false);
		setNotice(message);
	}

	const showChanged = () =>
		showLatest(
			"Not saved: this changed somewhere else. Here's the latest version.",
		);

	async function leaveReviewed() {
		const { id } = row;
		const latest = await load({ data: { id } }).catch(() => null);
		onLeave({ how: "reviewed", category: latest?.category ?? null });
	}

	function onMain(event: MouseEvent) {
		if (main.kind === "none") return;
		// detail is 0 for the keyboard, which can't hit a card by accident.
		if (event.detail > 0 && justMoved()) return;
		const { id, version } = row;
		return send("save", SAVE_FAILED, async () => {
			const answer =
				main.kind === "approve"
					? await approve({ data: { id, version } })
					: await recategorize({
							data: {
								id,
								version,
								category: main.category,
								remember: rememberOffered && remember,
							},
						});
			if (!answer) return;
			switch (answer.result) {
				case "saved":
					return onLeave({ how: "done" });
				case "reviewed":
					return leaveReviewed();
				case "gone":
					return onLeave({ how: "gone" });
				case "invalid":
					return showLatest("That category no longer exists. Pick another.");
				default:
					return showChanged();
			}
		});
	}

	function onDelete() {
		setConfirmingDelete(false);
		const { id, version } = row;
		return send("delete", DELETE_FAILED, async () => {
			const answer = await remove({ data: { id, version } });
			if (!answer) return;
			// "gone": someone else deleted it first, which is what was asked for.
			if (answer.result !== "changed") return onLeave({ how: "done" });
			const latest = await load({ data: { id } });
			if (latest === undefined) return;
			if (latest === null) return onLeave({ how: "done" });
			if (latest.status !== "needs_review")
				return onLeave({ how: "reviewed", category: latest.category });
			await showLatest(
				"Not deleted: this changed somewhere else. Here's the latest version.",
			);
		});
	}

	return (
		<Paper
			component="article"
			className="kinji-review-card"
			id={`review-${row.id}`}
			tabIndex={-1}
			aria-label={`${name}, ${signedAmount(row)}`}
			p="lg"
			bg={tokens.panel}
			withBorder
		>
			<Group justify="space-between" align="baseline" wrap="nowrap" gap="md">
				<Text
					component="h2"
					m={0}
					fw={600}
					size="lg"
					style={{ overflowWrap: "anywhere" }}
				>
					{name}
				</Text>
				<Text
					fw={600}
					size="lg"
					c={row.direction === "inflow" ? tokens.tokiwa : undefined}
					style={{ whiteSpace: "nowrap" }}
				>
					<Figures>{signedAmount(row)}</Figures>
				</Text>
			</Group>
			<Text size="sm" c={tokens.ink2}>
				{details.join(" · ")}
			</Text>
			{row.notes?.trim() && (
				<Text
					size="sm"
					mt={4}
					style={{ whiteSpace: "pre-line", overflowWrap: "anywhere" }}
				>
					{row.notes}
				</Text>
			)}
			<Text
				size="sm"
				mt={4}
				c={suggested ? tokens.ink2 : tokens.beni}
				fw={suggested ? undefined : 600}
			>
				{suggested ?? "Needs category"}
			</Text>

			<Fieldset variant="unstyled" disabled={pending !== null} mt="md" mx={0}>
				<Stack gap="sm">
					<Select
						aria-label="Category"
						placeholder="Pick a category"
						data={categoryOptions(categories)}
						value={picked ?? row.category}
						onChange={setPicked}
						allowDeselect={false}
						searchable
						maw={320}
					/>
					{rememberOffered && (
						<Checkbox
							label={`Use this category for future payments from ${row.merchantRaw?.trim()}`}
							checked={remember}
							styles={{ label: { overflowWrap: "anywhere" } }}
							onChange={(e) => setRemember(e.currentTarget.checked)}
						/>
					)}
				</Stack>
			</Fieldset>

			{notice && (
				<Text size="sm" c={tokens.beni} mt="sm" role="alert">
					{notice}
				</Text>
			)}

			<Group mt="md" gap="sm">
				<Button
					onClick={onMain}
					loading={pending === "save"}
					disabled={main.kind === "none" || pending === "delete"}
				>
					{main.label}
				</Button>
				<Button
					variant="default"
					onClick={() =>
						onEdit(
							main.kind === "save"
								? {
										category: main.category,
										remember: rememberOffered && remember,
									}
								: undefined,
						)
					}
					disabled={pending !== null}
				>
					Edit
				</Button>
				{main.kind === "none" && (
					<Text size="sm" c={tokens.ink2}>
						{main.reason}
					</Text>
				)}
				<Button
					variant="subtle"
					color="beni"
					ml="auto"
					loading={pending === "delete"}
					disabled={pending === "save"}
					onClick={() => setConfirmingDelete(true)}
				>
					Delete
				</Button>
			</Group>

			<Confirm
				opened={confirmingDelete}
				title="Delete this transaction?"
				action="Delete"
				cancel="Cancel"
				onCancel={() => setConfirmingDelete(false)}
				onConfirm={onDelete}
			>
				{name}, {signedAmount(row)}. This can't be undone.
			</Confirm>
		</Paper>
	);
}
