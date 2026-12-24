// Server-only settings, read from the environment (the droplet's .env in production, web/.env
// locally). Error messages name the variable, never its value: these hold secrets.

export interface ServerEnv {
	databaseUrl: string;
	authSecret: string;
	authUrl: string;
}

const MIN_SECRET_LENGTH = 32;

function required(
	env: Record<string, string | undefined>,
	name: string,
): string {
	const value = env[name]?.trim();
	if (!value) throw new Error(`${name} is not set`);
	if (value === "placeholder")
		throw new Error(`${name} is still the placeholder`);
	return value;
}

export function loadServerEnv(
	env: Record<string, string | undefined>,
): ServerEnv {
	const databaseUrl = required(env, "DATABASE_URL");
	const authSecret = required(env, "BETTER_AUTH_SECRET");
	const authUrl = required(env, "BETTER_AUTH_URL");
	if (authSecret.length < MIN_SECRET_LENGTH) {
		throw new Error(
			`BETTER_AUTH_SECRET must be at least ${MIN_SECRET_LENGTH} characters`,
		);
	}
	if (!URL.canParse(authUrl)) {
		throw new Error("BETTER_AUTH_URL is not a valid URL");
	}
	return { databaseUrl, authSecret, authUrl };
}

let cached: ServerEnv | undefined;

// serverEnv reads process.env once, on first use, so importing a module never needs the env.
export function serverEnv(): ServerEnv {
	cached ??= loadServerEnv(process.env);
	return cached;
}

// The review bot's public username, for the t.me link. Not a secret, and optional: without it only
// linking Telegram is unavailable, so it is not part of ServerEnv.
export function telegramBotUsername(
	env: Record<string, string | undefined>,
): string | null {
	const name = env.TELEGRAM_BOT_USERNAME?.trim().replace(/^@/, "") ?? "";
	return /^[A-Za-z0-9_]{5,32}$/.test(name) ? name : null;
}
