import { createFileRoute } from "@tanstack/react-router";
import { apiTransaction } from "../../../../../server/api";

// The latest version of one transaction.
export const Route = createFileRoute("/api/v1/transactions/$id/")({
	server: {
		handlers: {
			GET: ({ request, params }) => apiTransaction(request, params.id),
		},
	},
});
