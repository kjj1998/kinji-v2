import { createFileRoute } from "@tanstack/react-router";
import { apiDashboard } from "../../../server/api";

export const Route = createFileRoute("/api/v1/dashboard")({
	server: { handlers: { GET: ({ request }) => apiDashboard(request) } },
});
