import { Stack, Tabs, Title } from "@mantine/core";
import { createFileRoute } from "@tanstack/react-router";
import { useEffect } from "react";
import { LoadError } from "../../components/LoadError";
import { StaleNotice } from "../../components/StaleNotice";
import { CategoriesTab } from "../../components/settings/CategoriesTab";
import { MerchantsTab } from "../../components/settings/MerchantsTab";
import { TelegramTab } from "../../components/settings/TelegramTab";
import { TokensTab } from "../../components/settings/TokensTab";
import { keepLast } from "../../lib/keep-last";
import { parseTab, TABS, type Tab } from "../../lib/settings";
import { getSettings } from "../../server/settings";
import type { SettingsPage } from "../../server/settings-logic";

const kept = keepLast<SettingsPage>();

export const Route = createFileRoute("/_authed/settings")({
	validateSearch: (raw: Record<string, unknown>): { tab?: Tab } =>
		raw.tab === undefined ? {} : { tab: parseTab(raw.tab) },
	loader: ({ cause }) => kept.load("settings", cause, () => getSettings()),
	head: () => ({ meta: [{ title: "Settings · kinji" }] }),
	component: Settings,
	errorComponent: LoadError,
});

function Settings() {
	const data = Route.useLoaderData();
	useEffect(() => kept.shown("settings", data));
	const { tab = "tokens" } = Route.useSearch();
	const navigate = Route.useNavigate();

	return (
		<Stack gap="lg" maw={820}>
			<Title order={1} size="h2">
				Settings
			</Title>
			{data.stale && <StaleNotice />}

			<Tabs
				value={tab}
				onChange={(value) =>
					navigate({ search: { tab: parseTab(value) }, replace: true })
				}
				keepMounted={false}
			>
				<Tabs.List mb="lg">
					{TABS.map(({ value, label }) => (
						<Tabs.Tab key={value} value={value}>
							{label}
						</Tabs.Tab>
					))}
				</Tabs.List>
				<Tabs.Panel value="tokens">
					<TokensTab tokens={data.tokens} />
				</Tabs.Panel>
				<Tabs.Panel value="merchants">
					<MerchantsTab aliases={data.aliases} categories={data.categories} />
				</Tabs.Panel>
				<Tabs.Panel value="categories">
					<CategoriesTab categories={data.categories} />
				</Tabs.Panel>
				<Tabs.Panel value="telegram">
					<TelegramTab telegram={data.telegram} />
				</Tabs.Panel>
			</Tabs>
		</Stack>
	);
}
