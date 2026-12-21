import { createFileRoute } from "@tanstack/react-router";
import { ComingSoon } from "../../components/ComingSoon";

export const Route = createFileRoute("/_authed/")({
	head: () => ({ meta: [{ title: "Dashboard · kinji" }] }),
	component: () => <ComingSoon title="Dashboard" />,
});
