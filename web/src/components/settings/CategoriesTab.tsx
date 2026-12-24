import {
	Alert,
	Button,
	Group,
	Modal,
	Paper,
	Select,
	Stack,
	Text,
	Textarea,
	TextInput,
} from "@mantine/core";
import { useRouter } from "@tanstack/react-router";
import { useServerFn } from "@tanstack/react-start";
import { type FormEvent, useRef, useState } from "react";
import {
	type CategoryErrors,
	type CategoryValues,
	cannotDelete,
	FIXED,
	MAX_DESCRIPTION,
	mentioning,
	recountText,
	usage,
	validateCategory,
} from "../../lib/category-form";
import { GROUPS } from "../../lib/transaction-drawer";
import type { CategorySettingsRow } from "../../server/db/settings";
import {
	createCategory,
	removeCategory,
	saveCategory,
} from "../../server/settings";
import { tokens as colors } from "../../theme";
import { Confirm } from "../Confirm";
import { Notice } from "./Notice";
import { useFocusBack } from "./useFocusBack";

const TYPES = GROUPS.map(({ type, group }) => ({ value: type, label: group }));
const typeLabel = (type: string) =>
	TYPES.find(({ value }) => value === type)?.label;

export function CategoriesTab({
	categories,
}: {
	categories: CategorySettingsRow[];
}) {
	const router = useRouter();
	const remove = useServerFn(removeCategory);
	// undefined: adding. Stays set while the dialog fades out.
	const [editing, setEditing] = useState<CategorySettingsRow>();
	const [editorOpen, setEditorOpen] = useState(false);
	// A new form each time, so nothing typed and cancelled comes back.
	const [count, setCount] = useState(0);
	const [deleting, setDeleting] = useState<string>();
	const [asking, setAsking] = useState(false);
	const [pending, setPending] = useState<string | null>(null);
	const [error, setError] = useState<string | null>(null);
	const focus = useFocusBack();

	function open(row?: CategorySettingsRow) {
		setError(null);
		setEditing(row);
		setCount(count + 1);
		setEditorOpen(true);
	}

	function askDelete(row: CategorySettingsRow) {
		const reason = cannotDelete(row);
		setError(reason);
		if (reason) {
			// The counts may be old: the next try uses fresh ones.
			router.invalidate();
			return;
		}
		setDeleting(row.name);
		setAsking(true);
	}

	async function confirmDelete(name: string) {
		setAsking(false);
		setPending(name);
		try {
			const done = await remove({ data: { name } });
			if (done?.result === "in_use")
				setError(`${name} was just used, so it can't be deleted.`);
		} catch {
			setError(`Couldn't delete ${name}. Check the list and try again.`);
		}
		await router.invalidate({ sync: true });
		setPending(null);
		focus.back();
	}

	return (
		<Stack gap="md" {...focus.root}>
			<Group justify="space-between" align="flex-start">
				<Text c={colors.ink2} maw="60ch" flex="1 1 260px">
					The descriptions tell the AI which category to pick, so spell out what
					belongs where.
				</Text>
				<Button onClick={() => open()}>Add category</Button>
			</Group>

			<Notice text={error} onDismiss={() => setError(null)} />

			<Paper component="ul" className="kinji-list">
				{categories.map((row) => (
					<li key={row.name}>
						<div>
							<Text fw={600}>{row.name}</Text>
							<Text size="sm">{row.description}</Text>
							<Text size="sm" c={colors.ink2}>
								{typeLabel(row.type)}, {usage(row).toLowerCase()}
							</Text>
						</div>
						<Group gap="xs" wrap="nowrap">
							<Button
								variant="default"
								size="xs"
								disabled={pending === row.name}
								aria-label={`Edit ${row.name}`}
								onClick={() => open(row)}
							>
								Edit
							</Button>
							{!FIXED.includes(row.name) && (
								<Button
									variant="default"
									size="xs"
									loading={pending === row.name}
									aria-label={`Delete ${row.name}`}
									onClick={() => askDelete(row)}
								>
									Delete
								</Button>
							)}
						</Group>
					</li>
				))}
			</Paper>

			<CategoryEditor
				key={count}
				row={editing}
				names={categories.map(({ name }) => name)}
				opened={editorOpen}
				onClose={() => setEditorOpen(false)}
				onClosed={focus.back}
				onRenamed={(from, to) =>
					setError(
						mentioning(
							categories.filter(({ name }) => name !== from),
							from,
							to,
						),
					)
				}
			/>
			<Confirm
				opened={asking}
				title={`Delete ${deleting ?? ""}?`}
				action="Delete"
				cancel="Keep it"
				onCancel={() => setAsking(false)}
				onClosed={focus.back}
				onConfirm={() => deleting && confirmDelete(deleting)}
			>
				Nothing uses it yet. The AI will stop picking it.
			</Confirm>
		</Stack>
	);
}

const CHANGED =
	"This was changed or deleted since you opened it. Close this to see it as it is now.";

function CategoryEditor({
	row,
	names,
	opened,
	onClose,
	onClosed,
	onRenamed,
}: {
	row: CategorySettingsRow | undefined;
	names: string[];
	opened: boolean;
	onClose: () => void;
	onClosed: () => void;
	onRenamed: (from: string, to: string) => void;
}) {
	const router = useRouter();
	const create = useServerFn(createCategory);
	const save = useServerFn(saveCategory);
	const [name, setName] = useState(row?.name ?? "");
	const [type, setType] = useState<string | null>(row?.type ?? "expense");
	const [description, setDescription] = useState(row?.description ?? "");
	const [errors, setErrors] = useState<CategoryErrors>({});
	const [problem, setProblem] = useState<string | null>(null);
	const [pending, setPending] = useState(false);
	// The type change being asked about.
	const [recount, setRecount] = useState<CategoryValues>();
	const [asking, setAsking] = useState(false);
	const sending = useRef(false);
	const fixed = row !== undefined && FIXED.includes(row.name);

	function submit(event: FormEvent) {
		event.preventDefault();
		setProblem(null);
		const checked = validateCategory(
			{ name, type, description },
			names.filter((other) => other !== row?.name),
		);
		setErrors(checked.ok ? {} : checked.errors);
		if (!checked.ok) return;
		if (row && row.payments > 0 && checked.value.type !== row.type) {
			setRecount(checked.value);
			setAsking(true);
		} else send(checked.value);
	}

	async function send(value: CategoryValues) {
		if (sending.current) return;
		sending.current = true;
		setPending(true);
		setProblem(null);
		try {
			const done = row
				? await save({
						data: {
							original: {
								name: row.name,
								type: row.type,
								description: row.description,
							},
							value,
						},
					})
				: await create({ data: value });
			if (done?.result === "saved") {
				onClose();
				if (row && value.name !== row.name) onRenamed(row.name, value.name);
			} else if (done?.result === "taken")
				setErrors({ name: "You already have this category" });
			else if (done) setProblem(CHANGED);
		} catch {
			setProblem("This may not have saved. Close it and check the list.");
		}
		await router.invalidate({ sync: true });
		sending.current = false;
		setPending(false);
	}

	const locked = pending || asking;
	return (
		<>
			<Modal
				opened={opened}
				onClose={onClose}
				onExitTransitionEnd={onClosed}
				title={row ? "Edit category" : "Add category"}
				centered
				withCloseButton={!pending}
				closeOnEscape={!locked}
				closeOnClickOutside={!locked}
				styles={{ title: { fontWeight: 700 } }}
			>
				<form onSubmit={submit}>
					<Stack>
						{fixed && (
							<Text size="sm" c={colors.ink2}>
								The AI's instructions mention {row.name} by name, so only its
								description can change.
							</Text>
						)}
						<TextInput
							label="Name"
							value={name}
							onChange={(event) => setName(event.currentTarget.value)}
							error={errors.name}
							disabled={pending || fixed}
							data-autofocus={fixed ? undefined : true}
						/>
						<Select
							label="Type"
							description="Spending, income and credit count in your totals. Transfers don't."
							data={TYPES}
							value={type}
							onChange={setType}
							error={errors.type}
							allowDeselect={false}
							disabled={pending || fixed}
						/>
						<Textarea
							label="Description"
							placeholder="Vets, pet food and grooming. Not toys (Shopping)."
							value={description}
							onChange={(event) => setDescription(event.currentTarget.value)}
							error={errors.description}
							maxLength={MAX_DESCRIPTION}
							autosize
							minRows={3}
							disabled={pending}
							data-autofocus={fixed ? true : undefined}
						/>
						{problem && <Alert color="beni">{problem}</Alert>}
						<Group justify="flex-end">
							<Button type="submit" loading={pending}>
								{row ? "Save" : "Add category"}
							</Button>
						</Group>
					</Stack>
				</form>
			</Modal>
			{row && (
				<Confirm
					opened={asking}
					title={`Change ${row.name} to ${typeLabel(recount?.type ?? row.type)}?`}
					action="Change type"
					cancel="Go back"
					onCancel={() => setAsking(false)}
					onConfirm={() => {
						setAsking(false);
						if (recount) send(recount);
					}}
				>
					{recount && recountText(recount.type, row.payments)}
				</Confirm>
			)}
		</>
	);
}
