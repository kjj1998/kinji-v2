import { createFileRoute } from "@tanstack/react-router";
import { healthResponse } from "../server/health";

// GET /health: the container healthcheck. Checks the env, not the DB or session.
export const Route = createFileRoute("/health")({
	server: { handlers: { GET: () => healthResponse() } },
});
