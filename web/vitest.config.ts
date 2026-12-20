import { defineConfig } from "vitest/config";

// Unit tests only: no TanStack Start or Nitro plugins, Node environment.
export default defineConfig({
	resolve: { tsconfigPaths: true },
	test: {
		environment: "node",
		include: ["src/**/*.test.ts", "scripts/**/*.test.ts"],
	},
});
