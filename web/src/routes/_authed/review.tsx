import { createFileRoute } from "@tanstack/react-router";
import { ComingSoon } from "../../components/ComingSoon";

export const Route = createFileRoute("/_authed/review")({
	head: () => ({ meta: [{ title: "Review · kinji" }] }),
	component: () => <ComingSoon title="Review" />,
});
