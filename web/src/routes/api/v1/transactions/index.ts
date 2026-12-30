import { createFileRoute } from "@tanstack/react-router";
import { apiAdd, apiTransactions } from "../../../../server/api";

// GET: one month's transactions. POST: add one.
export const Route = createFileRoute("/api/v1/transactions/")({
	server: {
		handlers: {
			GET: ({ request }) => apiTransactions(request),
			POST: ({ request }) => apiAdd(request),
		},
	},
});
