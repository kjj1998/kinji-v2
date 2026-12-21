// One message for every failed login, so the page never reveals whether a username exists.
// Rate limiting is the only failure worth naming, since retrying straight away won't help.

export function loginErrorMessage(error: unknown): string {
	if (
		typeof error === "object" &&
		error !== null &&
		"status" in error &&
		error.status === 429
	)
		return "Too many attempts. Try again in a minute.";
	return "Wrong username or password";
}
