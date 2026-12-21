import { createFileRoute } from "@tanstack/react-router";
import { ComingSoon } from "../../components/ComingSoon";

export const Route = createFileRoute("/_authed/transactions")({
	head: () => ({ meta: [{ title: "Transactions · kinji" }] }),
	component: () => <ComingSoon title="Transactions" />,
});
