import { afterEach, expect, test, vi } from "vitest";
import { healthResponse } from "./health";

const env = {
	DATABASE_URL: "postgres://app:db-pass@host/db",
	BETTER_AUTH_SECRET: "s".repeat(40),
	BETTER_AUTH_URL: "https://example.com",
};

afterEach(() => vi.restoreAllMocks());

test("health is 200 ok without DB", async () => {
	const r = healthResponse(env);
	expect(r.status).toBe(200);
	expect(await r.text()).toBe("ok");
	expect(r.headers.get("cache-control")).toBe("no-store");
});

test("health is 503 when the env is misconfigured, naming the variable only in the log", async () => {
	const log = vi.spyOn(console, "error").mockImplementation(() => {});
	const r = healthResponse({ ...env, BETTER_AUTH_SECRET: "too-short" });
	expect(r.status).toBe(503);
	expect(await r.text()).toBe("misconfigured");
	expect(r.headers.get("cache-control")).toBe("no-store");
	expect(log).toHaveBeenCalledWith(
		"health: BETTER_AUTH_SECRET must be at least 32 characters",
	);
});
