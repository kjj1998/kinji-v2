// Pure helpers for the set-password CLI, kept apart so they can be tested without a database.

export const MIN_PASSWORD_LENGTH = 12;
export const MAX_PASSWORD_LENGTH = 128;

// Returns an error message, or null when the password is acceptable. Never echoes the password.
export function validatePassword(pw: string): string | null {
	if (pw.length < MIN_PASSWORD_LENGTH)
		return `Password must be at least ${MIN_PASSWORD_LENGTH} characters`;
	if (pw.length > MAX_PASSWORD_LENGTH)
		return `Password must be at most ${MAX_PASSWORD_LENGTH} characters`;
	return null;
}

// Same rules as Better Auth's username plugin defaults: [a-zA-Z0-9_.], 3 to 30 characters,
// stored lowercased with the typed casing kept for display.
const USERNAME_PATTERN = /^[a-zA-Z0-9_.]{3,30}$/;

export function normalizeUsername(input: string): {
	username: string;
	displayUsername: string;
} {
	const displayUsername = input.trim();
	if (!USERNAME_PATTERN.test(displayUsername)) {
		throw new Error(
			"Username must be 3 to 30 characters: letters, digits, underscore or dot",
		);
	}
	return { username: displayUsername.toLowerCase(), displayUsername };
}
