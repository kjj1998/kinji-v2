import { afterAll, beforeEach, expect, test } from "vitest";
import { createSql } from "./db/client";
import { loadSettings } from "./settings-logic";

function requiredUrl(name: string): string {
	const url = process.env[name];
	if (!url) throw new Error(`${name} is not set: run npm run test:db`);
	return url;
}

const admin = createSql(requiredUrl("TEST_ADMIN_URL"));
const app = createSql(requiredUrl("TEST_APP_URL"));

beforeEach(async () => {
	await admin`TRUNCATE users CASCADE`;
});
afterAll(async () => {
	await Promise.all([admin.end(), app.end()]);
});

// The web app can be deployed before 00012 has run: then only creating a link may fail.
test("the page loads without the link codes table", async () => {
	const [user] = await admin<{ id: string }[]>`
		INSERT INTO users (name, email) VALUES ('Test', 'me@example.com') RETURNING id`;
	if (!user) throw new Error("no user");
	await admin`ALTER TABLE telegram_link_codes RENAME TO hidden`;
	try {
		const page = await loadSettings(app, user.id, "kinji_bot");
		expect(page).toMatchObject({
			tokens: [],
			aliases: [],
			telegram: { linkedSince: null, bot: "kinji_bot" },
		});
		expect(page.categories.map(({ name }) => name)).toEqual(
			page.categories.map(({ name }) => name).sort(),
		);
		expect(page.categories.length).toBeGreaterThan(10);
	} finally {
		await admin`ALTER TABLE hidden RENAME TO telegram_link_codes`;
	}
});
