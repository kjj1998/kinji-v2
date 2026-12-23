import { defineConfig } from "vitest/config";

// Tests against a real Postgres. Run through `npm run test:db`, which starts one.
export default defineConfig({
	resolve: { tsconfigPaths: true },
	test: {
		environment: "node",
		include: ["src/**/*.db.test.ts"],
		// One database for every file.
		fileParallelism: false,
	},
});
