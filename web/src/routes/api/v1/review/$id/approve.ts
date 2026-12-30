import { createFileRoute } from "@tanstack/react-router";
import { apiApprove } from "../../../../../server/api";

export const Route = createFileRoute("/api/v1/review/$id/approve")({
	server: {
		handlers: { POST: ({ request, params }) => apiApprove(request, params.id) },
	},
});
