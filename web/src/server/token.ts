// Ingest tokens, the same as lambdas/internal/token/token.go: ingest looks them up by this hash.

import { createHash, randomBytes } from "node:crypto";

// Makes a leaked token easy to search for.
const PREFIX = "kji_";

export function generateToken(): string {
	return PREFIX + randomBytes(32).toString("base64url");
}

// SHA-256 of the whole token, prefix included.
export function hashToken(token: string): Buffer {
	return createHash("sha256").update(token).digest();
}
