import { createFileRoute } from "@tanstack/react-router";
import { healthResponse } from "../server/health";

// GET /health: the container healthcheck. No DB, no session.
export const Route = createFileRoute("/health")({
	server: { handlers: { GET: () => healthResponse() } },
});
