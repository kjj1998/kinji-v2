import { createFileRoute } from "@tanstack/react-router";
import { ComingSoon } from "../../components/ComingSoon";

export const Route = createFileRoute("/_authed/settings")({
	head: () => ({ meta: [{ title: "Settings · kinji" }] }),
	component: () => <ComingSoon title="Settings" />,
});
