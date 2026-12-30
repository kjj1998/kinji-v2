import { createFileRoute } from "@tanstack/react-router";
import { apiSaveTransaction } from "../../../../../server/api";

// Save an edit.
export const Route = createFileRoute("/api/v1/transactions/$id/save")({
	server: {
		handlers: {
			POST: ({ request, params }) => apiSaveTransaction(request, params.id),
		},
	},
});
