import { loadServerEnv } from "./env";

// For the container healthcheck and the deploy's `--wait`: the server is up and its env is valid.
// Never touches the DB, so a cold or unreachable Neon doesn't make the container unhealthy.
export function healthResponse(
	env: Record<string, string | undefined> = process.env,
): Response {
	const headers = { "content-type": "text/plain", "cache-control": "no-store" };
	try {
		loadServerEnv(env);
	} catch (e) {
		// These messages name the variable, never its value. The public response names neither.
		console.error(`health: ${(e as Error).message}`);
		return new Response("misconfigured", { status: 503, headers });
	}
	return new Response("ok", { status: 200, headers });
}
