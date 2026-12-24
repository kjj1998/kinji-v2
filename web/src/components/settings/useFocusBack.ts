import { useRef } from "react";

// Keyboard users would land back at the top of the page after a dialog closes, or when the button
// they pressed is gone or was disabled while it worked. back() returns to that button, or to the
// tab if it no longer exists. It does nothing when focus is already somewhere.
export function useFocusBack() {
	const root = useRef<HTMLDivElement>(null);
	const pressed = useRef<HTMLButtonElement | null>(null);

	function back() {
		// After the next draw, when a finished button is enabled again.
		requestAnimationFrame(() => {
			if (document.activeElement !== document.body) return;
			if (document.querySelector('[role="dialog"]')) return;
			const button = pressed.current;
			const target =
				button?.isConnected && !button.disabled ? button : root.current;
			target?.focus({ preventScroll: true });
		});
	}

	return {
		back,
		root: {
			ref: root,
			tabIndex: -1,
			style: { outline: "none" },
			// Clicks inside a dialog arrive here too: React follows its own tree, not the page's.
			onClickCapture: ({ target }: { target: EventTarget }) => {
				if (target instanceof Element && root.current?.contains(target))
					pressed.current = target.closest("button");
			},
		},
	};
}
