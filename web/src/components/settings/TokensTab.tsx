import {
	Alert,
	Button,
	Group,
	Modal,
	Paper,
	Stack,
	Text,
	TextInput,
} from "@mantine/core";
import { useBlocker, useRouter } from "@tanstack/react-router";
import { useServerFn } from "@tanstack/react-start";
import { type FormEvent, useEffect, useRef, useState } from "react";
import { MAX_TOKEN_NAME } from "../../lib/settings";
import { sgtDate } from "../../lib/sgt";
import type { TokenRow } from "../../server/db/settings";
import { createIngestToken, revokeIngestToken } from "../../server/settings";
import { tokens as colors } from "../../theme";
import { Confirm } from "../Confirm";
import { Notice } from "./Notice";
import { useFocusBack } from "./useFocusBack";

export function TokensTab({ tokens }: { tokens: TokenRow[] }) {
	const router = useRouter();
	const revoke = useServerFn(revokeIngestToken);
	const [creating, setCreating] = useState(false);
	// A new dialog each time, so the last token is gone from it.
	const [count, setCount] = useState(0);
	// The token stays set while the question fades out, so its text doesn't change.
	const [asking, setAsking] = useState(false);
	const [revoking, setRevoking] = useState<{
		token: TokenRow;
		last: boolean;
	}>();
	const [pending, setPending] = useState<string | null>(null);
	const [error, setError] = useState<string | null>(null);
	const focus = useFocusBack();
	const active = tokens.filter((token) => !token.revokedAt).length;

	async function confirmRevoke(token: TokenRow) {
		setAsking(false);
		setPending(token.id);
		setError(null);
		try {
			await revoke({ data: { id: token.id } });
		} catch {
			setError(`Couldn't revoke ${token.name}. Check the list and try again.`);
		}
		await router.invalidate({ sync: true });
		setPending(null);
		focus.back();
	}

	return (
		<Stack gap="md" {...focus.root}>
			<Group justify="space-between" align="flex-start">
				<Text c={colors.ink2} maw="60ch" flex="1 1 260px">
					Your iPhone sends a token with every payment, so Kinji knows it's
					yours. Use one per device.
				</Text>
				<Button
					onClick={() => {
						setError(null);
						setCount(count + 1);
						setCreating(true);
					}}
				>
					New token
				</Button>
			</Group>

			<Notice text={error} onDismiss={() => setError(null)} />

			{tokens.length === 0 ? (
				<Paper p="xl" bg={colors.panel}>
					<Text>
						No tokens yet. Your iPhone can't record payments without one.
					</Text>
				</Paper>
			) : (
				<Paper component="ul" className="kinji-list">
					{tokens.map((token) => (
						<li key={token.id}>
							<div>
								<Text fw={600}>{token.name}</Text>
								<Text size="sm" c={colors.ink2}>
									{describe(token)}
								</Text>
							</div>
							{!token.revokedAt && (
								<Button
									variant="default"
									size="xs"
									loading={pending === token.id}
									aria-label={`Revoke ${token.name}`}
									onClick={() => {
										setRevoking({ token, last: active === 1 });
										setAsking(true);
									}}
								>
									Revoke
								</Button>
							)}
						</li>
					))}
				</Paper>
			)}

			<NewToken
				key={count}
				opened={creating}
				onClose={() => setCreating(false)}
				onClosed={focus.back}
			/>
			<Confirm
				opened={asking}
				title={`Revoke ${revoking?.token.name ?? ""}?`}
				action="Revoke"
				cancel="Keep it"
				onCancel={() => setAsking(false)}
				onClosed={focus.back}
				onConfirm={() => revoking && confirmRevoke(revoking.token)}
			>
				{revoking?.last
					? "This is your only active token. Your iPhone will stop recording payments until you give it a new one. This can't be undone."
					: "Any device using it stops recording payments at once. This can't be undone."}
			</Confirm>
		</Stack>
	);
}

function describe(token: TokenRow): string {
	const used = token.lastUsedAt
		? `last used ${sgtDate(token.lastUsedAt)}`
		: "never used";
	const revoked = token.revokedAt
		? `Revoked ${sgtDate(token.revokedAt)}, `
		: "";
	const text = `${revoked}created ${sgtDate(token.createdAt)}, ${used}`;
	return text[0]?.toUpperCase() + text.slice(1);
}

function NewToken({
	opened,
	onClose,
	onClosed,
}: {
	opened: boolean;
	onClose: () => void;
	onClosed: () => void;
}) {
	const router = useRouter();
	const create = useServerFn(createIngestToken);
	const [name, setName] = useState("");
	const [token, setToken] = useState<string | null>(null);
	const [pending, setPending] = useState(false);
	const [error, setError] = useState<string | null>(null);
	// Set before the next draw, so a double click can't make two.
	const sending = useRef(false);

	async function submit(event: FormEvent) {
		event.preventDefault();
		if (sending.current) return;
		if (!name.trim()) return setError("Give it a name, like iPhone");
		sending.current = true;
		setPending(true);
		setError(null);
		try {
			// undefined when signed out: the page is on its way to login.
			const made = await create({ data: { name } });
			if (made) setToken(made.token);
		} catch {
			setError(
				"Something went wrong. If the token shows up in the list, revoke it and create another.",
			);
		}
		sending.current = false;
		setPending(false);
		await router.invalidate();
	}

	// Leaving the page would lose the token for good. Login is let through: it can't be stopped.
	useBlocker({
		shouldBlockFn: ({ next }) =>
			opened && token !== null && next.pathname !== "/login",
		enableBeforeUnload: () => opened && token !== null,
	});
	const field = useRef<HTMLInputElement>(null);
	useEffect(() => {
		if (token) field.current?.focus();
	}, [token]);

	const [copied, setCopied] = useState<"yes" | "failed" | null>(null);
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			setCopied("yes");
		} catch {
			setCopied("failed");
			field.current?.select();
		}
	}

	// While the token is on screen or on its way, only the button closes this.
	const locked = pending || token !== null;
	return (
		<Modal
			opened={opened}
			onClose={onClose}
			onExitTransitionEnd={onClosed}
			title={token ? "Copy your new token" : "New token"}
			centered
			withCloseButton={!locked}
			closeOnEscape={!locked}
			closeOnClickOutside={!locked}
			styles={{ title: { fontWeight: 700 } }}
		>
			{token ? (
				<Stack>
					<Text>
						Copy it now. You won't be able to see it again. In your Shortcut,
						put it after "Bearer " in the Authorization header.
					</Text>
					<TextInput
						ref={field}
						aria-label="Token"
						value={token}
						readOnly
						onFocus={(event) => event.currentTarget.select()}
					/>
					<Text
						role="alert"
						c={colors.beni}
						display={copied === "failed" ? undefined : "none"}
					>
						{copied === "failed" &&
							"Couldn't copy it. Select the token above and copy it yourself."}
					</Text>
					<Group justify="flex-end">
						<Button onClick={() => copy(token)}>
							{copied === "yes" ? "Copied" : "Copy"}
						</Button>
						<Button variant="default" onClick={onClose}>
							Done
						</Button>
					</Group>
				</Stack>
			) : (
				<form onSubmit={submit}>
					<Stack>
						<TextInput
							label="Name"
							placeholder="iPhone"
							value={name}
							onChange={(event) => setName(event.currentTarget.value)}
							maxLength={MAX_TOKEN_NAME}
							disabled={pending}
							data-autofocus
						/>
						{error && <Alert color="beni">{error}</Alert>}
						<Group justify="flex-end">
							<Button type="submit" loading={pending}>
								Create token
							</Button>
						</Group>
					</Stack>
				</form>
			)}
		</Modal>
	);
}
