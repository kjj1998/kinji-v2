// Keeps a page on screen when refreshing it fails. The router would show the error page instead,
// and take unsaved edits in an open drawer with it. Refreshes happen often: after every change, and
// even when Back is stopped to ask about those edits.

import { isRedirect } from "@tanstack/react-router";

export type Kept<T> = T & { stale: boolean };

export function keepLast<T extends object>() {
	let last: { key: string; data: Kept<T> } | undefined;
	return {
		// Call from an effect, so it only runs in the browser: on the server this module is shared by
		// every request.
		shown(key: string, data: Kept<T>) {
			last = { key, data };
		},
		// key: what was asked for, so one month never stands in for another. cause: the router's;
		// "stay" means the page is already open.
		async load(
			key: string,
			cause: "preload" | "enter" | "stay",
			fetch: () => Promise<T>,
		): Promise<Kept<T>> {
			try {
				return { ...(await fetch()), stale: false };
			} catch (e) {
				if (isRedirect(e) || cause !== "stay" || last?.key !== key) throw e;
				return { ...last.data, stale: true };
			}
		},
	};
}
