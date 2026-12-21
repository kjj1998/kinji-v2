// Where to send someone after login. Only same-site paths are allowed, so a crafted
// /login?redirect=https://evil.com link can't bounce a fresh session off-site.

const BASE = "http://kinji.invalid";

export function safeRedirect(target: string | undefined): string {
	// Backslashes count too: browsers treat "/\evil.com" like "//evil.com".
	if (!target || !target.startsWith("/") || /^[/\\]{2}|^\/\\/.test(target))
		return "/";
	let url: URL;
	try {
		url = new URL(target, BASE);
	} catch {
		return "/";
	}
	if (url.origin !== BASE || url.pathname === "/login") return "/";
	return url.pathname + url.search + url.hash;
}
