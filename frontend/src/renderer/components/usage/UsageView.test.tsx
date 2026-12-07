import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useUiStore } from "../../stores/ui-store";
import { TooltipProvider } from "../ui/tooltip";
import { UsageView } from "./UsageView";

vi.mock("../NotificationCenter", () => ({ NotificationCenter: () => null }));
vi.mock("../nudges/Nudges", () => ({ UsageNudge: () => <p>Usage nudge content</p> }));

const mocks = vi.hoisted(() => ({
	report: vi.fn(),
	reportRefetch: vi.fn(),
	workspaces: [] as Array<{ id: string; name: string; kind?: string }>,
	remoteHosts: [] as Array<{ hostId: string; label: string; status: "connecting" | "connected" | "offline"; failureReason?: "unauthorized" | "incompatible" }>,
	scope: "",
}));

vi.mock("../../hooks/useWorkspaceQuery", () => ({ useWorkspaceQuery: () => ({ data: mocks.workspaces }) }));
vi.mock("../../hooks/useUsageReport", () => ({
	useUsageReport: (days: number, offset: number, projectId?: string) => {
		mocks.report(days, offset, projectId);
		return { data: undefined, isLoading: false, isFetching: false, error: null, isPlaceholderData: false, refetch: mocks.reportRefetch };
	},
}));
vi.mock("../../hooks/useFleetLimits", () => ({
	ALL_HOSTS: "all",
	useFleetLimits: (_enabled: boolean, scope: string) => {
		mocks.scope = scope;
		return { rows: [], history: [], hosts: [], isLoading: false, isFetching: false, refresh: vi.fn() };
	},
	useFleetRemoteHosts: () => mocks.remoteHosts,
}));
vi.mock("./UsageFleetLimits", () => ({ UsageFleetLimits: () => <p>Limits content</p> }));

function renderView() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	return render(<QueryClientProvider client={client}><TooltipProvider><UsageView /></TooltipProvider></QueryClientProvider>);
}

describe("UsageView", () => {
	beforeEach(() => {
		mocks.report.mockReset();
		mocks.reportRefetch.mockReset();
		mocks.workspaces = [{ id: "demo", name: "Demo" }, { id: "web", name: "Web app" }];
		mocks.remoteHosts = [];
		useUiStore.setState({ developerMode: false });
	});

	it("keeps only the title in the topbar and switches views from pills", async () => {
		const user = userEvent.setup();
		renderView();
		expect(screen.getByText("Usage nudge content")).toBeInTheDocument();
		const title = screen.getByRole("heading", { name: "Usage", level: 1 });
		expect(title.closest("header")?.querySelectorAll("button")).toHaveLength(0);
		const views = screen.getByRole("group", { name: "Usage view" });
		expect(within(views).getAllByRole("button").map((button) => button.textContent)).toEqual(["Spend", "Limits"]);
		expect(within(views).getByRole("button", { name: "Spend" })).toHaveAttribute("aria-pressed", "true");
		expect(screen.getByRole("button", { name: "Filter" })).toBeInTheDocument();
		await user.click(within(views).getByRole("button", { name: "Limits" }));
		expect(within(views).getByRole("button", { name: "Limits" })).toHaveAttribute("aria-pressed", "true");
		expect(screen.getByText("Limits content")).toBeInTheDocument();
		// Project and period only apply to spend; refresh stays for every view.
		expect(screen.queryByRole("button", { name: "Filter" })).not.toBeInTheDocument();
		expect(screen.queryByRole("button", { name: "Previous period" })).not.toBeInTheDocument();
		expect(screen.getByRole("button", { name: "Refresh" })).toBeInTheDocument();
	});

	it("filters spend by project from the Filter menu and clears it from the chip", async () => {
		const user = userEvent.setup();
		renderView();
		expect(mocks.report).toHaveBeenLastCalledWith(7, 0, undefined);
		await user.click(screen.getByRole("button", { name: "Filter" }));
		await user.click(await screen.findByRole("menuitemradio", { name: "Web app" }));
		expect(mocks.report).toHaveBeenLastCalledWith(7, 0, "web");
		await user.click(screen.getByRole("button", { name: "Remove filter Project: Web app" }));
		expect(mocks.report).toHaveBeenLastCalledWith(7, 0, undefined);
		expect(screen.queryByRole("button", { name: /Remove filter/ })).not.toBeInTheDocument();
	});

	it("steps the period back and forward from the toolbar", async () => {
		const user = userEvent.setup();
		renderView();
		const next = screen.getByRole("button", { name: "Next period" });
		expect(next).toBeDisabled();
		await user.click(screen.getByRole("button", { name: "Previous period" }));
		expect(mocks.report).toHaveBeenLastCalledWith(7, 1, undefined);
		await user.click(next);
		expect(mocks.report).toHaveBeenLastCalledWith(7, 0, undefined);
	});

	it("reads only this computer's limits and hides the Hosts menu without a saved remote", async () => {
		const user = userEvent.setup();
		renderView();
		await user.click(screen.getByRole("button", { name: "Limits" }));
		expect(mocks.scope).toBe("local");
		expect(screen.queryByRole("button", { name: "Hosts" })).not.toBeInTheDocument();
	});

	it("defaults to all hosts once a remote is saved and lists each host with its state", async () => {
		const user = userEvent.setup();
		mocks.remoteHosts = [
			{ hostId: "h1", label: "MacStudio", status: "connected" },
			{ hostId: "h2", label: "P50", status: "offline" },
			{ hostId: "h3", label: "MB (2)", status: "offline", failureReason: "unauthorized" },
		];
		renderView();
		// Spend stays this computer's in this release: no Hosts menu there.
		expect(screen.queryByRole("button", { name: "Hosts" })).not.toBeInTheDocument();
		await user.click(screen.getByRole("button", { name: "Limits" }));
		expect(mocks.scope).toBe("all");
		await user.click(screen.getByRole("button", { name: "Hosts" }));
		const items = await screen.findAllByRole("menuitem");
		expect(items.map((item) => item.textContent)).toEqual(["All hosts", "This computer", "MacStudio", "P50: offline", "MB (2): needs re-pair"]);
		await user.click(items[1]);
		expect(mocks.scope).toBe("local");
		expect(screen.getByRole("button", { name: "Remove filter Host: This computer" })).toBeInTheDocument();
	});

	it("hides the project filter when there is no project to choose", () => {
		mocks.workspaces = [];
		renderView();
		expect(screen.queryByRole("button", { name: "Filter" })).not.toBeInTheDocument();
	});

	it("offers no Cloud toggle when Cloud usage is unavailable", () => {
		renderView();
		expect(screen.queryByRole("group", { name: "Where sessions ran" })).not.toBeInTheDocument();
		expect(mocks.cloudUsage).toHaveBeenLastCalledWith(7, 0, false);
	});

	it("switches to Cloud token usage with the same period, and back", async () => {
		mocks.cloudAvailable = true;
		const user = userEvent.setup();
		renderView();
		const scope = screen.getByRole("group", { name: "Where sessions ran" });
		expect(within(scope).getAllByRole("button").map((button) => button.textContent)).toEqual(["Local", "Cloud"]);
		expect(within(scope).getByRole("button", { name: "Local" })).toHaveAttribute("aria-pressed", "true");
		expect(mocks.cloudUsage).toHaveBeenLastCalledWith(7, 0, false);

		await user.click(within(scope).getByRole("button", { name: "Cloud" }));
		expect(within(scope).getByRole("button", { name: "Cloud" })).toHaveAttribute("aria-pressed", "true");
		expect(screen.getByText("Cloud usage content")).toBeInTheDocument();
		expect(screen.getByText("Usage nudge content")).toBeInTheDocument();
		expect(mocks.cloudUsage).toHaveBeenLastCalledWith(7, 0, true);
		// Cloud has Local's views; the project filter is Local's alone.
		const cloudViews = screen.getByRole("group", { name: "Usage view" });
		expect(within(cloudViews).getAllByRole("button").map((button) => button.textContent)).toEqual(["Spend", "Limits"]);
		expect(screen.queryByRole("button", { name: "Filter" })).not.toBeInTheDocument();
		await user.click(screen.getByRole("button", { name: "Previous period" }));
		expect(mocks.cloudUsage).toHaveBeenLastCalledWith(7, 1, true);
		await user.click(screen.getByRole("button", { name: "Refresh" }));
		expect(mocks.cloudRefetch).toHaveBeenCalled();

		await user.click(within(scope).getByRole("button", { name: "Local" }));
		expect(screen.queryByText("Cloud usage content")).not.toBeInTheDocument();
		expect(screen.getByRole("group", { name: "Usage view" })).toBeInTheDocument();
	});

	it("keeps Local Limits to this computer's logins", async () => {
		mocks.cloudAvailable = true;
		const user = userEvent.setup();
		renderView();
		await user.click(screen.getByRole("button", { name: "Limits" }));
		expect(screen.getByText("Limits content")).toBeInTheDocument();
		expect(screen.queryByText("Cloud limits content")).not.toBeInTheDocument();
		expect(mocks.cloudEnabled.every((enabled) => !enabled)).toBe(true);
		await user.click(screen.getByRole("button", { name: "Refresh" }));
		expect(mocks.localRefresh).toHaveBeenCalledTimes(1);
		expect(mocks.cloudRefreshLimits).not.toHaveBeenCalled();
	});

	it("puts the Local / Cloud toggle last in the toolbar", () => {
		mocks.cloudAvailable = true;
		renderView();
		const toolbar = screen.getByRole("group", { name: "Where sessions ran" }).parentElement!;
		const groups = within(toolbar).getAllByRole("group");
		expect(groups[groups.length - 1]).toHaveAccessibleName("Where sessions ran");
		expect(within(toolbar).getByRole("button", { name: "Refresh" }).compareDocumentPosition(screen.getByRole("group", { name: "Where sessions ran" })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it("shows AO Cloud's plan limits in Cloud's Limits view and refreshes only them", async () => {
		mocks.cloudAvailable = true;
		const user = userEvent.setup();
		renderView();
		await user.click(screen.getByRole("button", { name: "Cloud" }));
		expect(screen.getByText("Cloud usage content")).toBeInTheDocument();
		expect(screen.queryByText("Cloud limits content")).not.toBeInTheDocument();
		await user.click(within(screen.getByRole("group", { name: "Usage view" })).getByRole("button", { name: "Limits" }));
		expect(screen.getByText("Cloud limits content")).toBeInTheDocument();
		expect(screen.queryByText("Cloud usage content")).not.toBeInTheDocument();
		expect(screen.queryByText("Limits content")).not.toBeInTheDocument();
		// Limits have no period.
		expect(screen.queryByRole("button", { name: "Previous period" })).not.toBeInTheDocument();
		await user.click(screen.getByRole("button", { name: "Refresh" }));
		expect(mocks.cloudRefreshLimits).toHaveBeenCalledTimes(1);
		expect(mocks.cloudRefetch).not.toHaveBeenCalled();
		expect(mocks.localRefresh).not.toHaveBeenCalled();
	});

	it("says when the control plane does not report plan limits", async () => {
		mocks.cloudAvailable = true;
		mocks.cloudLimits = null;
		const user = userEvent.setup();
		renderView();
		await user.click(screen.getByRole("button", { name: "Cloud" }));
		await user.click(within(screen.getByRole("group", { name: "Usage view" })).getByRole("button", { name: "Limits" }));
		expect(screen.getByText("Limits aren't available")).toBeInTheDocument();
		expect(screen.queryByText("Cloud limits content")).not.toBeInTheDocument();
	});

	it("offers only the AO Cloud view in Cloud when the control plane keeps no agent accounts", async () => {
		mocks.planAvailable = true;
		const user = userEvent.setup();
		renderView();
		await user.click(screen.getByRole("button", { name: "Cloud" }));
		expect(within(screen.getByRole("group", { name: "Usage view" })).getAllByRole("button").map((button) => button.textContent)).toEqual(["AO Cloud"]);
		expect(screen.getByText("Plan usage content")).toBeInTheDocument();
		expect(screen.queryByText("Cloud usage content")).not.toBeInTheDocument();
		expect(mocks.cloudUsage).toHaveBeenLastCalledWith(7, 0, false);
		expect(screen.queryByRole("button", { name: "Previous period" })).not.toBeInTheDocument();
		await user.click(screen.getByRole("button", { name: "Refresh" }));
		expect(mocks.cloudRefetch).not.toHaveBeenCalled();
	});

	it("gives AO Cloud plan usage its own view next to Spend and Limits, and falls back to Spend in Local", async () => {
		mocks.planAvailable = true;
		mocks.cloudAvailable = true;
		const user = userEvent.setup();
		renderView();
		await user.click(screen.getByRole("button", { name: "Cloud" }));
		const views = screen.getByRole("group", { name: "Usage view" });
		expect(within(views).getAllByRole("button").map((button) => button.textContent)).toEqual(["Spend", "Limits", "AO Cloud"]);
		await user.click(within(views).getByRole("button", { name: "AO Cloud" }));
		expect(screen.getByText("Plan usage content")).toBeInTheDocument();
		expect(screen.queryByText("Cloud usage content")).not.toBeInTheDocument();
		await user.click(screen.getByRole("button", { name: "Local" }));
		expect(within(screen.getByRole("group", { name: "Usage view" })).getByRole("button", { name: "Spend" })).toHaveAttribute("aria-pressed", "true");
		expect(screen.queryByText("Plan usage content")).not.toBeInTheDocument();
	});

	it("keeps Refresh busy until a Cloud limits refresh answers", async () => {
		mocks.cloudAvailable = true;
		let answer: () => void = () => {};
		mocks.cloudRefreshLimits.mockReturnValueOnce(new Promise<void>((resolve) => { answer = resolve; }));
		const user = userEvent.setup();
		renderView();
		await user.click(screen.getByRole("button", { name: "Cloud" }));
		await user.click(within(screen.getByRole("group", { name: "Usage view" })).getByRole("button", { name: "Limits" }));
		await user.click(screen.getByRole("button", { name: "Refresh" }));
		expect(screen.getByRole("button", { name: "Refresh" })).toBeDisabled();
		answer();
		await waitFor(() => expect(screen.getByRole("button", { name: "Refresh" })).toBeEnabled());
		expect(mocks.cloudRefreshLimits).toHaveBeenCalledTimes(1);
	});
});
