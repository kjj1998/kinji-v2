import { createFileRoute } from "@tanstack/react-router";
import { apiSave } from "../../../../../server/api";

export const Route = createFileRoute("/api/v1/review/$id/save")({
	server: {
		handlers: { POST: ({ request, params }) => apiSave(request, params.id) },
	},
});
