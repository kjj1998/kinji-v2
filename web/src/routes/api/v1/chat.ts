import { createFileRoute } from "@tanstack/react-router";
import { apiChat } from "../../../server/api";

export const Route = createFileRoute("/api/v1/chat")({
	server: { handlers: { POST: ({ request }) => apiChat(request) } },
});
