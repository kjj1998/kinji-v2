import { expect, test } from "vitest";
import { generateToken, hashToken } from "./token";

// The same pair as TestHashKnownValue in lambdas/internal/token/token_test.go: ingest looks tokens
// up by the hash Go makes.
test("hashes as Go does", () =>
	expect(hashToken("kji_test").toString("hex")).toBe(
		"5599f803da8e2d09efe14fc0c1568508b663ef5e07f0e722d29a761f5dbc1b33",
	));

test("a token is kji_ and 32 random bytes", () => {
	const token = generateToken();
	expect(token).toMatch(/^kji_[A-Za-z0-9_-]{43}$/);
	expect(Buffer.from(token.slice(4), "base64url")).toHaveLength(32);
	expect(generateToken()).not.toBe(token);
});
