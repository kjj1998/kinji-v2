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
	// Again after parsing, which turns "/.//evil.com" into "//evil.com".
	if (url.pathname.startsWith("//")) return "/";
	return url.pathname + url.search + url.hash;
}

// The page a server function was called from, as a path on this site. The browser says so in the
// Referer header, which can be missing or point elsewhere: then it's the start page.
export function returnPath(
	referer: string | null,
	host: string | null,
): string {
	if (!referer || !URL.canParse(referer)) return "/";
	const url = new URL(referer);
	return url.host === host ? safeRedirect(url.pathname + url.search) : "/";
}
