import { createFileRoute } from "@tanstack/react-router";
import { apiCategories } from "../../../server/api";

export const Route = createFileRoute("/api/v1/categories")({
	server: { handlers: { GET: ({ request }) => apiCategories(request) } },
});
