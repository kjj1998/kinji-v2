import {
	Alert,
	Button,
	Checkbox,
	Drawer,
	Group,
	Input,
	Modal,
	SegmentedControl,
	Select,
	Stack,
	Text,
	Textarea,
	TextInput,
} from "@mantine/core";
import { useServerFn } from "@tanstack/react-start";
import {
	type FormEvent,
	type ReactNode,
	type RefObject,
	useEffect,
	useRef,
	useState,
} from "react";
import { statusLabel } from "../lib/transaction-display";
import {
	categoryOptions,
	formFromRow,
	isChanged,
	newForm,
	offersRemember,
} from "../lib/transaction-drawer";
import {
	type FormErrors,
	type TransactionForm,
	validateForm,
} from "../lib/transaction-form";
import type { CategoryRow, TransactionRow } from "../server/db/transactions";
import {
	createTransaction,
	getTransactionById,
	removeTransaction,
	saveTransaction,
} from "../server/transactions";
import { tokens } from "../theme";

export type DrawerMode =
	| { kind: "edit"; row: TransactionRow }
	| { kind: "add" };

export interface TransactionDrawerProps {
	opened: boolean;
	// Kept while the drawer slides shut, so its content doesn't vanish first.
	mode: DrawerMode;
	categories: CategoryRow[];
	onClose: () => void;
	// Something was saved, deleted, or found to have changed: reload the list.
	onDone: () => void;
}

// Adds or edits one transaction. Shared by /transactions and /review.
export function TransactionDrawer({
	opened,
	mode,
	categories,
	onClose,
	onDone,
}: TransactionDrawerProps) {
	// Written by the form as it happens. A ref, not state: Escape right after a keystroke has to see
	// the change even when the browser is too slow to have redrawn.
	const status = useRef<FormStatus>("clean");
	const [confirming, setConfirming] = useState(false);

	// Escape, the X and a click outside all come here.
	function askToClose() {
		if (status.current === "clean") onClose();
		else if (status.current === "changed") setConfirming(true);
	}

	return (
		<>
			<Drawer
				opened={opened}
				onClose={askToClose}
				position="right"
				size="min(100vw, 440px)"
				title={mode.kind === "add" ? "Add transaction" : "Edit transaction"}
				closeButtonProps={{ "aria-label": "Close" }}
				styles={{ title: { fontWeight: 700, fontSize: 20 } }}
			>
				<DrawerForm
					mode={mode}
					categories={categories}
					status={status}
					onClose={onClose}
					onDone={onDone}
				/>
			</Drawer>
			<Confirm
				opened={confirming}
				title="Discard your changes?"
				action="Discard"
				cancel="Keep editing"
				onCancel={() => setConfirming(false)}
				onConfirm={() => {
					setConfirming(false);
					onClose();
				}}
			/>
		</>
	);
}

type FormStatus = "clean" | "changed" | "busy";

interface DrawerFormProps
	extends Pick<
		TransactionDrawerProps,
		"mode" | "categories" | "onClose" | "onDone"
	> {
	status: RefObject<FormStatus>;
}

// Mounted each time the drawer opens, so its state starts fresh.
function DrawerForm({
	mode,
	categories,
	status,
	onClose,
	onDone,
}: DrawerFormProps) {
	const [row, setRow] = useState(mode.kind === "edit" ? mode.row : null);
	const [initial, setInitial] = useState(() =>
		mode.kind === "edit" ? formFromRow(mode.row) : newForm(new Date()),
	);
	const [form, setForm] = useState(initial);
	const [errors, setErrors] = useState<FormErrors>({});
	const [remember, setRemember] = useState(false);
	const [notice, setNotice] = useState<string | null>(null);
	const [pending, setPending] = useState<"save" | "delete" | null>(null);
	const [deleted, setDeleted] = useState(false);
	const [confirmingDelete, setConfirmingDelete] = useState(false);
	// The new row's id. Made once per opening, so sending the form again can't add a second row.
	const [newId] = useState(() => crypto.randomUUID());
	const busy = useRef(false);
	const formRef = useRef<HTMLFormElement>(null);

	const create = useServerFn(createTransaction);
	const save = useServerFn(saveTransaction);
	const remove = useServerFn(removeTransaction);
	const load = useServerFn(getTransactionById);

	const changed = isChanged(initial, form);
	const rememberOffered = row !== null && offersRemember(row, form);

	// Settles what set() and send() marked early, e.g. back to clean when an edit is undone.
	const settled = pending ? "busy" : changed && !deleted ? "changed" : "clean";
	useEffect(() => {
		status.current = settled;
	});
	useEffect(() => {
		return () => {
			status.current = "clean";
		};
	}, [status]);

	// After a refused save, go to the first field to fix.
	useEffect(() => {
		if (Object.keys(errors).length > 0)
			formRef.current
				?.querySelector<HTMLElement>('[aria-invalid="true"]')
				?.focus();
	}, [errors]);

	function set(field: keyof TransactionForm, value: string) {
		status.current = "changed";
		setForm((previous) => ({ ...previous, [field]: value }));
	}

	// One request at a time, even for two clicks before the button is redrawn. A signed-out request
	// resolves to undefined: useServerFn is already on its way to the login page.
	async function send(
		action: "save" | "delete",
		failure: string,
		work: () => Promise<void>,
	) {
		if (busy.current) return;
		busy.current = true;
		status.current = "busy";
		setPending(action);
		setNotice(null);
		try {
			await work();
		} catch {
			setNotice(`${failure} Check your connection, or try again in a minute.`);
		} finally {
			busy.current = false;
			setPending(null);
		}
	}

	function finish() {
		onClose();
		onDone();
	}

	function showDeleted() {
		setDeleted(true);
		onDone();
	}

	async function showLatest(id: string) {
		const latest = await load({ data: { id } });
		if (latest === undefined) return;
		if (latest === null) return showDeleted();
		const fresh = formFromRow(latest);
		setRow(latest);
		setInitial(fresh);
		setForm(fresh);
		setErrors({});
		setRemember(false);
		setNotice(
			"This transaction changed somewhere else, maybe in Telegram. Here's the latest version.",
		);
		onDone();
	}

	function onSubmit(event: FormEvent) {
		event.preventDefault();
		const checked = validateForm(form);
		setErrors(checked.ok ? {} : checked.errors);
		if (!checked.ok) return;

		return send("save", "Couldn't save this.", async () => {
			const answer = row
				? await save({
						data: {
							id: row.id,
							version: row.version,
							form,
							remember: rememberOffered && remember,
						},
					})
				: await create({ data: { id: newId, form } });
			if (!answer) return;
			if (answer.result === "invalid") setErrors(answer.errors);
			else if (answer.result === "saved") finish();
			else if (answer.result === "gone") showDeleted();
			else if (row) await showLatest(row.id);
		});
	}

	function onDelete() {
		setConfirmingDelete(false);
		if (!row) return;
		const { id, version } = row;
		return send("delete", "Couldn't delete this.", async () => {
			const answer = await remove({ data: { id, version } });
			if (!answer) return;
			if (answer.result === "changed") await showLatest(id);
			// "gone": someone else deleted it first, which is what was asked for.
			else finish();
		});
	}

	if (deleted) {
		return (
			<Stack align="flex-start">
				<Text role="alert">This transaction was deleted.</Text>
				<Button variant="default" onClick={onClose}>
					Close
				</Button>
			</Stack>
		);
	}

	return (
		<form ref={formRef} onSubmit={onSubmit} noValidate>
			<Stack gap="md">
				{notice && (
					<Alert color="beni" variant="light" role="alert">
						<Text size="sm" c={tokens.indigo}>
							{notice}
						</Text>
					</Alert>
				)}
				<TextInput
					label="Merchant"
					placeholder={
						row ? (row.merchantRaw ?? "Unknown merchant") : "Optional"
					}
					value={form.merchant}
					onChange={(e) => set("merchant", e.currentTarget.value)}
					error={errors.merchant}
					data-autofocus
				/>
				<Select
					label="Category"
					placeholder="Pick a category"
					data={categoryOptions(categories)}
					value={form.category || null}
					onChange={(value) => set("category", value ?? "")}
					error={errors.category}
					searchable
					// Focused after a refused save: an open list would cover the other errors.
					openOnFocus={false}
				/>
				<Input.Wrapper label="Direction" error={errors.direction}>
					<SegmentedControl
						fullWidth
						aria-label="Direction"
						data={[
							{ value: "outflow", label: "Money out" },
							{ value: "inflow", label: "Money in" },
						]}
						value={form.direction}
						onChange={(value) => set("direction", value)}
					/>
				</Input.Wrapper>
				<TextInput
					label={
						row && row.currency !== "SGD"
							? `Amount (${row.currency})`
							: "Amount"
					}
					leftSection={!row || row.currency === "SGD" ? "$" : undefined}
					inputMode="decimal"
					autoComplete="off"
					value={form.amount}
					onChange={(e) => set("amount", e.currentTarget.value)}
					error={errors.amount}
				/>
				<TextInput
					label="Date and time"
					description="Singapore time"
					type="datetime-local"
					value={form.occurredAt}
					onChange={(e) => set("occurredAt", e.currentTarget.value)}
					error={errors.occurredAt}
				/>
				<Textarea
					label="Notes"
					autosize
					minRows={2}
					value={form.notes}
					onChange={(e) => set("notes", e.currentTarget.value)}
					error={errors.notes}
				/>
				{rememberOffered && (
					<Checkbox
						label={`Use this merchant and category for future payments from ${row.merchantRaw?.trim()}`}
						checked={remember}
						onChange={(e) => setRemember(e.currentTarget.checked)}
					/>
				)}
				{row && <Details row={row} />}
				<Group justify="space-between" mt="xs">
					<Button
						type="submit"
						loading={pending === "save"}
						disabled={pending === "delete" || (row !== null && !changed)}
					>
						{row ? "Save changes" : "Add transaction"}
					</Button>
					{row && (
						<Button
							variant="subtle"
							color="beni"
							loading={pending === "delete"}
							disabled={pending === "save"}
							onClick={() => setConfirmingDelete(true)}
						>
							Delete
						</Button>
					)}
				</Group>
			</Stack>
			<Confirm
				opened={confirmingDelete}
				title="Delete this transaction?"
				action="Delete"
				cancel="Cancel"
				onCancel={() => setConfirmingDelete(false)}
				onConfirm={onDelete}
			>
				This can't be undone.
			</Confirm>
		</form>
	);
}

// What the capture recorded. Not editable.
function Details({ row }: { row: TransactionRow }) {
	const details: [string, string | null][] = [
		["Name from the bank", row.merchantRaw],
		["Card", row.card],
		["Currency", row.currency],
		["Status", statusLabel(row.status)],
		["First guess", row.llmCategory],
	];
	return (
		<Stack
			component="dl"
			gap={6}
			m={0}
			pt="md"
			style={{ borderTop: `1px solid ${tokens.rule}` }}
		>
			{details.map(
				([name, value]) =>
					value && (
						<Group key={name} justify="space-between" gap="md" wrap="nowrap">
							<Text component="dt" size="sm" c={tokens.ink2}>
								{name}
							</Text>
							<Text component="dd" size="sm" m={0} ta="right">
								{value}
							</Text>
						</Group>
					),
			)}
		</Stack>
	);
}

interface ConfirmProps {
	opened: boolean;
	title: string;
	action: string;
	cancel: string;
	onCancel: () => void;
	onConfirm: () => void;
	children?: ReactNode;
}

function Confirm({
	opened,
	title,
	action,
	cancel,
	onCancel,
	onConfirm,
	children,
}: ConfirmProps) {
	return (
		<Modal
			opened={opened}
			onClose={onCancel}
			title={title}
			centered
			size="sm"
			zIndex={300}
			withCloseButton={false}
			styles={{ title: { fontWeight: 700 } }}
		>
			{children && <Text mb="lg">{children}</Text>}
			<Group justify="flex-end">
				<Button variant="default" onClick={onCancel} data-autofocus>
					{cancel}
				</Button>
				{/* White on beni: the theme's indigo button text is for gold. */}
				<Button color="beni.6" c="white" onClick={onConfirm}>
					{action}
				</Button>
			</Group>
		</Modal>
	);
}
