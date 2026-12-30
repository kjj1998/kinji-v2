import { describe, expect, test, vi } from "vitest";
import { buildAuthOptions } from "./auth";

// A fake env: building the options never connects (pg.Pool connects on first query).
const options = buildAuthOptions({
	databaseUrl: "postgres://u:p@localhost:1/db",
	authSecret: "x".repeat(32),
	authUrl: "https://example.test",
});

describe("buildAuthOptions", () => {
	test("sign-up disabled", () =>
		expect(options.emailAndPassword?.disableSignUp).toBe(true));

	test("password minimum matches set-password", () =>
		expect(options.emailAndPassword?.minPasswordLength).toBe(12));

	test("maps users table", () => {
		expect(options.user?.modelName).toBe("users");
		expect(options.user?.fields).toMatchObject({
			emailVerified: "email_verified",
			createdAt: "created_at",
			updatedAt: "updated_at",
		});
	});

	test("maps session columns", () =>
		expect(options.session?.fields).toEqual({
			userId: "user_id",
			expiresAt: "expires_at",
			ipAddress: "ip_address",
			userAgent: "user_agent",
			createdAt: "created_at",
			updatedAt: "updated_at",
		}));

	test("maps account columns", () =>
		expect(options.account?.fields).toEqual({
			userId: "user_id",
			accountId: "account_id",
			providerId: "provider_id",
			accessToken: "access_token",
			refreshToken: "refresh_token",
			idToken: "id_token",
			accessTokenExpiresAt: "access_token_expires_at",
			refreshTokenExpiresAt: "refresh_token_expires_at",
			createdAt: "created_at",
			updatedAt: "updated_at",
		}));

	test("maps verification columns", () =>
		expect(options.verification?.fields).toEqual({
			expiresAt: "expires_at",
			createdAt: "created_at",
			updatedAt: "updated_at",
		}));

	test("DB generates ids", () =>
		expect(options.advanced?.database?.generateId).toBe(false));

	test("username plugin on, cookie plugin last", () => {
		const ids = options.plugins.map((p) => p.id);
		expect(ids).toContain("username");
		expect(ids.at(-1)).toBe("tanstack-start-cookies");
	});

	// Unsigned, a session token copied from the database would log in.
	test("login tokens must be signed", () =>
		expect(options.plugins.find((p) => p.id === "bearer")?.options).toEqual({
			requireSignature: true,
		}));

	test("secret and base URL come from env", () => {
		expect(options.secret).toBe("x".repeat(32));
		expect(options.baseURL).toBe("https://example.test");
	});
});

// Neon closes idle connections when it suspends. Without a listener, pg turns that into an
// uncaught exception whose dump includes the host and user.
test("a dropped idle connection is logged by code only", () => {
	const log = vi.spyOn(console, "error").mockImplementation(() => {});
	const dropped = Object.assign(new Error("terminating ep-secret.neon.tech"), {
		code: "57P01",
	});
	try {
		options.database.emit("error", dropped, {} as never);
		expect(log.mock.calls).toEqual([
			["auth: idle database connection dropped (57P01)"],
		]);
	} finally {
		log.mockRestore();
	}
});

// Better Auth logs the errors it catches in full: address, stack and all.
test("Better Auth's own errors are logged without details", () => {
	const log = vi.spyOn(console, "error").mockImplementation(() => {});
	const failed = Object.assign(
		new Error("connect ECONNREFUSED ep-secret.neon.tech:5432"),
		{ code: "ECONNREFUSED" },
	);
	try {
		options.logger.log("error", "INTERNAL_SERVER_ERROR", failed);
		options.logger.log("error", failed as never);
		options.logger.log("error", "Failed to get session");
		expect(log.mock.calls).toEqual([
			["auth: INTERNAL_SERVER_ERROR (ECONNREFUSED)"],
			["auth: error (ECONNREFUSED)"],
			["auth: Failed to get session"],
		]);
	} finally {
		log.mockRestore();
	}
});
