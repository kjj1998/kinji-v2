// Sets (or changes) the login password for an existing user. Sign-up is disabled, so this is the
// only way to create credentials.
//
//   npm run set-password -- --email <email> --username <name>
//
// The password is read from the terminal with no echo: never from an argument or env var, so it
// stays out of shell history and process listings. Prints only the username, never the email,
// the hash or the password.

import { createInterface } from "node:readline/promises";
import { Writable } from "node:stream";
import { parseArgs } from "node:util";
import { hashPassword } from "better-auth/crypto";
import { createSql } from "../src/server/db/client";
import { serverEnv } from "../src/server/env";
import { normalizeUsername, validatePassword } from "./set-password-lib";

class CliError extends Error {}

async function promptHidden(question: string): Promise<string> {
	process.stdout.write(question);
	// Readline echoes typed characters to its output; a discarding stream mutes the echo.
	const muted = new Writable({
		write(_chunk, _encoding, callback) {
			callback();
		},
	});
	const rl = createInterface({
		input: process.stdin,
		output: muted,
		terminal: true,
	});
	try {
		return await rl.question("");
	} finally {
		rl.close();
		process.stdout.write("\n");
	}
}

async function main(): Promise<string> {
	const { values } = parseArgs({
		options: {
			email: { type: "string" },
			username: { type: "string" },
		},
		strict: true,
	});
	const email = values.email?.trim();
	if (!email || !values.username) {
		throw new CliError(
			"Usage: npm run set-password -- --email <email> --username <name>",
		);
	}
	let names: { username: string; displayUsername: string };
	try {
		names = normalizeUsername(values.username);
	} catch (e) {
		throw new CliError((e as Error).message);
	}

	// Check the env before asking for a password. Its errors name the variable, never its value.
	let databaseUrl: string;
	try {
		databaseUrl = serverEnv().databaseUrl;
	} catch (e) {
		throw new CliError((e as Error).message);
	}

	if (!process.stdin.isTTY) {
		throw new CliError(
			"Run this in an interactive terminal (docker exec -it ...)",
		);
	}
	const password = await promptHidden("New password: ");
	const problem = validatePassword(password);
	if (problem) throw new CliError(problem);
	if ((await promptHidden("Repeat password: ")) !== password) {
		throw new CliError("Passwords don't match");
	}

	const hash = await hashPassword(password);
	const sql = createSql(databaseUrl);
	try {
		await sql.begin(async (tx) => {
			const users = await tx<{ id: string; username: string | null }[]>`
				SELECT id, username FROM users WHERE lower(email) = lower(${email})
			`;
			if (users.length !== 1) throw new CliError("User not found");
			const user = users[0];

			if (user.username === null) {
				await tx`
					UPDATE users
					SET username = ${names.username},
						display_username = ${names.displayUsername},
						updated_at = now()
					WHERE id = ${user.id} AND username IS NULL
				`;
			} else if (user.username !== names.username) {
				throw new CliError(
					`This user already has a different username (${user.username})`,
				);
			}

			await tx`
				INSERT INTO account (user_id, account_id, provider_id, password)
				VALUES (${user.id}, ${user.id}, 'credential', ${hash})
				ON CONFLICT (provider_id, account_id)
				DO UPDATE SET password = EXCLUDED.password, updated_at = now()
			`;

			// Log out everywhere: a password is often changed because the old one leaked.
			await tx`DELETE FROM session WHERE user_id = ${user.id}`;
		});
	} catch (e) {
		if (e instanceof CliError) throw e;
		// Database errors can carry connection details; report only the SQLSTATE code.
		const code = (e as { code?: string }).code;
		if (code === "23505") throw new CliError("That username is already taken");
		throw new CliError(`Database error${code ? ` (${code})` : ""}`);
	} finally {
		await sql.end();
	}
	return names.username;
}

main().then(
	(username) => {
		console.log(`Password set for ${username}`);
	},
	(e: unknown) => {
		console.error(e instanceof CliError ? e.message : "set-password failed");
		process.exit(1);
	},
);
