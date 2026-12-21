import { createFileRoute, useRouterState } from "@tanstack/react-router";
import { UsageView } from "../components/usage/UsageView";

// Fork (Icosa2050): Usage is a normal page, not a Developer Mode one. The fork
// keeps its own Spend and Limits view; upstream's links to the Cloud scope or
// its AO Cloud view (#11055) open the local Limits view, never Cloud usage.
type UsageSearch = { scope?: "local" | "cloud"; view?: "spend" | "limits" | "aoCloud" };

export const Route = createFileRoute("/_shell/usage")({
	validateSearch: (search: Record<string, unknown>): UsageSearch => ({
		scope: search.scope === "local" || search.scope === "cloud" ? search.scope : undefined,
		view: search.view === "spend" || search.view === "limits" || search.view === "aoCloud" ? search.view : undefined,
	}),
	component: UsageRoute,
});

function UsageRoute() {
	const { scope, view } = Route.useSearch();
	const entry = useRouterState({ select: (state) => state.location.state.__TSR_key });
	const initialView = view === "spend" && scope !== "cloud" ? "spend" : view || scope ? "limits" : undefined;
	// Keyed by the requested view and history entry: each link to a view, even the one open, reopens it there.
	return <UsageView key={initialView ? `${initialView}:${entry ?? ""}` : ""} initialView={initialView} />;
}
