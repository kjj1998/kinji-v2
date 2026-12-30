// Better Auth: username + password login with database sessions, against the tables from
// 00001_init.sql and 00010_better_auth.sql. Better Auth uses camelCase field names; the maps below
// point each one at our snake_case column. Sign-up is off: credentials come from set-password.

import { type BetterAuthOptions, betterAuth } from "better-auth";
import { bearer, username } from "better-auth/plugins";
import { tanstackStartCookies } from "better-auth/tanstack-start";
import pg from "pg";
import { describeError } from "./describe-error";
import { type ServerEnv, serverEnv } from "./env";

const timestamps = { createdAt: "created_at", updatedAt: "updated_at" };

function createPool(connectionString: string): pg.Pool {
	const pool = new pg.Pool({ connectionString, max: 3 });
	// Neon closes idle connections when it suspends. The pool replaces them by itself, but without
	// a listener each one is an uncaught exception, dumped with the host and user.
	pool.on("error", (e) => {
		console.error(
			`auth: idle database connection dropped (${describeError(e)})`,
		);
	});
	return pool;
}

// Better Auth logs the errors it catches in full, including the database's address. Sometimes the
// error is the message itself.
function log(_level: string, message: unknown, ...details: unknown[]) {
	const error = [message, ...details].find((d) => d instanceof Error);
	const text = typeof message === "string" && message ? message : "error";
	console.error(`auth: ${text}${error ? ` (${describeError(error)})` : ""}`);
}

// Pure apart from creating the pool, which doesn't connect until the first query, so tests can
// build the options from a fake env.
export function buildAuthOptions(env: ServerEnv) {
	return {
		database: createPool(env.databaseUrl),
		secret: env.authSecret,
		baseURL: env.authUrl,
		logger: { log },
		emailAndPassword: {
			enabled: true,
			disableSignUp: true,
			minPasswordLength: 12,
		},
		user: {
			modelName: "users",
			fields: { emailVerified: "email_verified", ...timestamps },
		},
		session: {
			fields: {
				userId: "user_id",
				expiresAt: "expires_at",
				ipAddress: "ip_address",
				userAgent: "user_agent",
				...timestamps,
			},
		},
		account: {
			fields: {
				userId: "user_id",
				accountId: "account_id",
				providerId: "provider_id",
				accessToken: "access_token",
				refreshToken: "refresh_token",
				idToken: "id_token",
				accessTokenExpiresAt: "access_token_expires_at",
				refreshTokenExpiresAt: "refresh_token_expires_at",
				...timestamps,
			},
		},
		verification: {
			fields: { expiresAt: "expires_at", ...timestamps },
		},
		advanced: {
			// ids default to uuidv7() in the database.
			database: { generateId: false },
		},
		plugins: [
			username({
				schema: { user: { fields: { displayUsername: "display_username" } } },
			}),
			// The iPhone app logs in with a token instead of a cookie (server/api.ts). Signed only, so
			// a session token copied from the database isn't a login.
			bearer({ requireSignature: true }),
			// Must stay last: it copies Better Auth's Set-Cookie headers onto the response.
			tanstackStartCookies(),
		],
	} satisfies BetterAuthOptions;
}

let instance: ReturnType<typeof createAuth> | undefined;

function createAuth() {
	return betterAuth(buildAuthOptions(serverEnv()));
}

// Created on first use, so importing this module never needs the env.
export function getAuth() {
	instance ??= createAuth();
	return instance;
}
