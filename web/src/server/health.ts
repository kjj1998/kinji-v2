// Liveness for the container healthcheck and Caddy. Deliberately touches nothing else (no DB, no
// env), so it answers "is the server process up" and nothing more.
export function healthResponse(): Response {
	return new Response("ok", {
		status: 200,
		headers: { "content-type": "text/plain", "cache-control": "no-store" },
	});
}
