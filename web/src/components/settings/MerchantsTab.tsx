import {
	Alert,
	Button,
	Group,
	Modal,
	Paper,
	Select,
	Stack,
	Text,
	TextInput,
} from "@mantine/core";
import { useRouter } from "@tanstack/react-router";
import { useServerFn } from "@tanstack/react-start";
import { type FormEvent, useRef, useState } from "react";
import { MAX_MERCHANT, matchesFilter } from "../../lib/settings";
import { categoryOptions } from "../../lib/transaction-drawer";
import type { AliasRow } from "../../server/db/settings";
import type { CategoryRow } from "../../server/db/transactions";
import { removeAlias, saveAlias } from "../../server/settings";
import { tokens as colors } from "../../theme";
import { Confirm } from "../Confirm";
import { Notice } from "./Notice";
import { useFocusBack } from "./useFocusBack";

export function MerchantsTab({
	aliases,
	categories,
}: {
	aliases: AliasRow[];
	categories: CategoryRow[];
}) {
	const router = useRouter();
	const remove = useServerFn(removeAlias);
	const [filter, setFilter] = useState("");
	// The rows stay set while their dialogs fade out, so the text doesn't change.
	const [editing, setEditing] = useState<AliasRow>();
	const [editorOpen, setEditorOpen] = useState(false);
	// A new form each time, so nothing typed and cancelled comes back.
	const [count, setCount] = useState(0);
	const [deleting, setDeleting] = useState<AliasRow>();
	const [asking, setAsking] = useState(false);
	const [pending, setPending] = useState<string | null>(null);
	const [error, setError] = useState<string | null>(null);
	const focus = useFocusBack();
	const shown = aliases.filter((row) => matchesFilter(row, filter));

	async function confirmDelete(row: AliasRow) {
		setAsking(false);
		setPending(row.rawName);
		setError(null);
		try {
			const done = await remove({
				data: { rawName: row.rawName, version: row.version },
			});
			if (done?.result === "changed")
				setError(
					`${row.merchant} changed since you opened this page, so it wasn't deleted. Check it and try again.`,
				);
		} catch {
			setError(
				`Couldn't delete ${row.merchant}. Check the list and try again.`,
			);
		}
		await router.invalidate({ sync: true });
		setPending(null);
		focus.back();
	}

	return (
		<Stack gap="md" {...focus.root}>
			<Text c={colors.ink2} maw="60ch">
				How new payments are named and categorized. Changes here don't touch
				past payments.
			</Text>

			<Notice text={error} onDismiss={() => setError(null)} />

			{aliases.length === 0 ? (
				<Paper p="xl" bg={colors.panel}>
					<Text>
						No merchants yet. They show up here once Kinji has categorized a
						payment.
					</Text>
				</Paper>
			) : (
				<>
					<TextInput
						aria-label="Filter merchants"
						placeholder="Filter by name or category"
						value={filter}
						onChange={(event) => setFilter(event.currentTarget.value)}
						maw={360}
					/>
					{shown.length === 0 ? (
						<Text role="status">No merchants match "{filter.trim()}".</Text>
					) : (
						<Paper component="ul" className="kinji-list">
							{shown.map((row) => (
								<li key={row.rawName}>
									<div>
										<Text fw={600}>{row.merchant}</Text>
										<Text size="sm" c={colors.ink2}>
											{row.category},{" "}
											{row.origin === "user" ? "set by you" : "learned"}
										</Text>
										<Text size="sm" c={colors.ink2}>
											From the bank: {row.rawName}
										</Text>
									</div>
									<Group gap="xs" wrap="nowrap">
										<Button
											variant="default"
											size="xs"
											disabled={pending === row.rawName}
											aria-label={`Edit ${row.rawName}`}
											onClick={() => {
												setEditing(row);
												setError(null);
												setCount(count + 1);
												setEditorOpen(true);
											}}
										>
											Edit
										</Button>
										<Button
											variant="default"
											size="xs"
											loading={pending === row.rawName}
											aria-label={`Delete ${row.rawName}`}
											onClick={() => {
												setDeleting(row);
												setAsking(true);
											}}
										>
											Delete
										</Button>
									</Group>
								</li>
							))}
						</Paper>
					)}
				</>
			)}

			{editing && (
				<EditMerchant
					key={count}
					row={editing}
					categories={categories}
					opened={editorOpen}
					onClose={() => setEditorOpen(false)}
					onClosed={focus.back}
				/>
			)}
			<Confirm
				opened={asking}
				title={`Delete ${deleting?.merchant ?? ""}?`}
				action="Delete"
				cancel="Keep it"
				onCancel={() => setAsking(false)}
				onClosed={focus.back}
				onConfirm={() => deleting && confirmDelete(deleting)}
			>
				Kinji will work out the name and category again for the next payment.
				Past payments stay as they are.
			</Confirm>
		</Stack>
	);
}

const PROBLEMS = {
	changed: "This changed since you opened it. Close this and open it again.",
	gone: "This merchant was deleted. Close this to go back to the list.",
	missing_category: "That category no longer exists. Pick another.",
};

function EditMerchant({
	row,
	categories,
	opened,
	onClose,
	onClosed,
}: {
	row: AliasRow;
	categories: CategoryRow[];
	opened: boolean;
	onClose: () => void;
	onClosed: () => void;
}) {
	const router = useRouter();
	const save = useServerFn(saveAlias);
	const [merchant, setMerchant] = useState(row.merchant);
	const [category, setCategory] = useState<string | null>(row.category);
	const [pending, setPending] = useState(false);
	const [error, setError] = useState<string | null>(null);
	const sending = useRef(false);

	async function submit(event: FormEvent) {
		event.preventDefault();
		if (sending.current) return;
		if (!merchant.trim()) return setError("Enter a name");
		if (!category) return setError("Pick a category");
		sending.current = true;
		setPending(true);
		setError(null);
		try {
			const { rawName, version } = row;
			const done = await save({
				data: { rawName, version, merchant, category },
			});
			if (done?.result === "saved") onClose();
			else if (done) setError(PROBLEMS[done.result]);
		} catch {
			setError("This may not have saved. Close it and check the list.");
		}
		await router.invalidate({ sync: true });
		sending.current = false;
		setPending(false);
	}

	return (
		<Modal
			opened={opened}
			onClose={onClose}
			onExitTransitionEnd={onClosed}
			title="Edit merchant"
			centered
			withCloseButton={!pending}
			closeOnEscape={!pending}
			closeOnClickOutside={!pending}
			styles={{ title: { fontWeight: 700 } }}
		>
			<form onSubmit={submit}>
				<Stack>
					<Text size="sm" c={colors.ink2} style={{ overflowWrap: "anywhere" }}>
						From the bank: {row.rawName}
					</Text>
					<TextInput
						label="Name"
						value={merchant}
						onChange={(event) => setMerchant(event.currentTarget.value)}
						maxLength={MAX_MERCHANT}
						disabled={pending}
						data-autofocus
					/>
					<Select
						label="Category"
						data={categoryOptions(categories)}
						value={category}
						onChange={setCategory}
						allowDeselect={false}
						searchable
						disabled={pending}
					/>
					{error && <Alert color="beni">{error}</Alert>}
					<Group justify="flex-end">
						<Button type="submit" loading={pending}>
							Save
						</Button>
					</Group>
				</Stack>
			</form>
		</Modal>
	);
}
