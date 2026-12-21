import { expect, test } from "vitest";
import { healthResponse } from "./health";

test("health is 200 ok without DB", async () => {
	const r = healthResponse();
	expect(r.status).toBe(200);
	expect(await r.text()).toBe("ok");
	expect(r.headers.get("cache-control")).toBe("no-store");
});
