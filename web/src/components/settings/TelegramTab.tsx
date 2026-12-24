import { Button, Group, Paper, Stack, Text } from "@mantine/core";
import { useRouter } from "@tanstack/react-router";
import { useServerFn } from "@tanstack/react-start";
import { useEffect, useRef, useState } from "react";
import { sgtDate, sgtTime } from "../../lib/sgt";
import type { LinkCode } from "../../server/db/telegram-link";
import { createTelegramLink, removeTelegramLink } from "../../server/settings";
import type { TelegramStatus } from "../../server/settings-logic";
import { tokens as colors } from "../../theme";
import { Confirm } from "../Confirm";
import { Notice } from "./Notice";
import { useFocusBack } from "./useFocusBack";

// The bot can take a few seconds to start, so coming back quickly can be too soon.
const RECHECK_MS = 4000;

export function TelegramTab({ telegram }: { telegram: TelegramStatus }) {
	const { linkedSince, bot } = telegram;
	const router = useRouter();
	const create = useServerFn(createTelegramLink);
	const unlink = useServerFn(removeTelegramLink);
	const [code, setCode] = useState<LinkCode | null>(null);
	const [asking, setAsking] = useState(false);
	const [pending, setPending] = useState(false);
	const [error, setError] = useState<string | null>(null);
	const focus = useFocusBack();
	const busy = useRef(false);

	useRecheckOnReturn(code !== null && !linkedSince);
	const expired = useExpired(code?.expiresAt);

	async function run(work: () => Promise<void>, failed: string) {
		if (busy.current) return;
		busy.current = true;
		setPending(true);
		setError(null);
		try {
			await work();
		} catch {
			setError(failed);
		}
		await router.invalidate({ sync: true });
		busy.current = false;
		setPending(false);
		focus.back();
	}

	const link = () =>
		run(async () => {
			const done = await create();
			// "linked": the reload shows it.
			if (done) setCode(done.made === "linked" ? null : done.made);
		}, "Couldn't create a link. Try again.");

	const confirmUnlink = () => {
		setAsking(false);
		return run(async () => {
			await unlink();
			setCode(null);
		}, "Couldn't unlink Telegram. Try again.");
	};

	return (
		<Stack gap="md" {...focus.root}>
			<Text c={colors.ink2} maw="60ch">
				The bot messages you when a payment needs a look, and answers questions
				about your spending.
			</Text>

			<Paper p="lg" bg={colors.panel}>
				{linkedSince ? (
					<Group justify="space-between">
						<Text role="status">Linked since {sgtDate(linkedSince)}</Text>
						<Button
							variant="default"
							loading={pending}
							onClick={() => setAsking(true)}
						>
							Unlink
						</Button>
					</Group>
				) : !bot ? (
					<Text>
						Linking isn't set up on this server: TELEGRAM_BOT_USERNAME is
						missing or not a bot's username.
					</Text>
				) : code && !expired ? (
					<Stack>
						<Text role="status">
							Open Telegram and tap Start. The link works once, until{" "}
							{sgtTime(new Date(code.expiresAt))}.
						</Text>
						<Group>
							<Button
								component="a"
								href={`https://t.me/${bot}?start=${code.code}`}
								target="_blank"
								rel="noreferrer"
							>
								Open Telegram
							</Button>
							<Button variant="default" loading={pending} onClick={link}>
								Create a new link
							</Button>
						</Group>
					</Stack>
				) : (
					<Group justify="space-between">
						<Text role="status">
							{code ? "That link expired" : "Not linked"}
						</Text>
						<Button loading={pending} onClick={link}>
							{code ? "Create a new link" : "Link Telegram"}
						</Button>
					</Group>
				)}
			</Paper>

			<Notice text={error} onDismiss={() => setError(null)} />
			<Confirm
				opened={asking}
				title="Unlink Telegram?"
				action="Unlink"
				cancel="Keep it"
				onCancel={() => setAsking(false)}
				onClosed={focus.back}
				onConfirm={confirmUnlink}
			>
				The bot will stop answering you and sending review alerts. Payments are
				still recorded.
			</Confirm>
		</Stack>
	);
}

// Reloads when the person comes back from Telegram, and once more a little later.
function useRecheckOnReturn(waiting: boolean) {
	const router = useRouter();
	useEffect(() => {
		if (!waiting) return;
		let timer: number | undefined;
		const check = () => {
			if (document.visibilityState !== "visible") return;
			router.invalidate();
			window.clearTimeout(timer);
			timer = window.setTimeout(() => router.invalidate(), RECHECK_MS);
		};
		document.addEventListener("visibilitychange", check);
		window.addEventListener("focus", check);
		return () => {
			window.clearTimeout(timer);
			document.removeEventListener("visibilitychange", check);
			window.removeEventListener("focus", check);
		};
	}, [waiting, router]);
}

// Turns true when the time passes. A phone that was asleep catches up when it wakes.
function useExpired(at: string | undefined): boolean {
	const [expired, setExpired] = useState(false);
	useEffect(() => {
		setExpired(false);
		if (!at) return;
		const timer = window.setTimeout(
			() => setExpired(true),
			Date.parse(at) - Date.now(),
		);
		return () => window.clearTimeout(timer);
	}, [at]);
	return expired;
}
