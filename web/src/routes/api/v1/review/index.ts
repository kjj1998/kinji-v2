import { createFileRoute } from "@tanstack/react-router";
import { apiReview } from "../../../../server/api";

// GET /api/v1/review: the payments waiting for review, for the iPhone app.
export const Route = createFileRoute("/api/v1/review/")({
	server: { handlers: { GET: ({ request }) => apiReview(request) } },
});
