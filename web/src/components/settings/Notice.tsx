import { CloseButton, Text } from "@mantine/core";

// Something that went wrong with a row, on screen however far down the list it was. The element is
// always there, so screen readers notice when text appears in it.
export function Notice({
	text,
	onDismiss,
}: {
	text: string | null;
	onDismiss: () => void;
}) {
	return (
		<div className="kinji-notice" data-shown={text !== null || undefined}>
			<Text role="alert">{text}</Text>
			{text !== null && (
				<CloseButton
					variant="transparent"
					c="white"
					aria-label="Dismiss"
					onClick={onDismiss}
				/>
			)}
		</div>
	);
}
