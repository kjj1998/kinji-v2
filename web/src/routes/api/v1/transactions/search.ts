import { createFileRoute } from "@tanstack/react-router";
import { apiSearch } from "../../../../server/api";

// Transactions from every month, by merchant.
export const Route = createFileRoute("/api/v1/transactions/search")({
	server: { handlers: { POST: ({ request }) => apiSearch(request) } },
});
