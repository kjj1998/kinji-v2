import { Button, Group, Modal, Text } from "@mantine/core";
import { type ReactNode, useRef } from "react";

interface ConfirmProps {
	opened: boolean;
	title: string;
	action: string;
	cancel: string;
	onCancel: () => void;
	onConfirm: () => void;
	// Once it has faded out.
	onClosed?: () => void;
	children?: ReactNode;
}

// Asks before something that can't be undone.
export function Confirm({
	opened,
	title,
	action,
	cancel,
	onCancel,
	onConfirm,
	onClosed,
	children,
}: ConfirmProps) {
	return (
		<Modal
			opened={opened}
			onClose={onCancel}
			onExitTransitionEnd={onClosed}
			title={title}
			centered
			size="sm"
			zIndex={300}
			withCloseButton={false}
			styles={{ title: { fontWeight: 700, overflowWrap: "anywhere" } }}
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

// The drawer and the dialogs each listen for Escape on the window, so one key press reaches them
// all: the one that opens a dialog would also close it. Runs only the first action per event.
export function useOncePerEvent() {
	const last = useRef<Event>(undefined);
	return (action: () => void) => {
		const event = window.event;
		if (event && event === last.current) return;
		last.current = event;
		action();
	};
}
