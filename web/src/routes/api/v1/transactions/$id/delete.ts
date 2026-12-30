import { createFileRoute } from "@tanstack/react-router";
import { apiDelete } from "../../../../../server/api";

// Delete one transaction.
export const Route = createFileRoute("/api/v1/transactions/$id/delete")({
	server: {
		handlers: { POST: ({ request, params }) => apiDelete(request, params.id) },
	},
});
