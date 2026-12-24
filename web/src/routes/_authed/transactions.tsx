import {
	Button,
	Group,
	Paper,
	Select,
	Stack,
	Text,
	TextInput,
	Title,
} from "@mantine/core";
import { useDebouncedCallback, useDisclosure } from "@mantine/hooks";
import {
	ClientOnly,
	createFileRoute,
	useRouter,
	useRouterState,
} from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { LoadError } from "../../components/LoadError";
import { StaleNotice } from "../../components/StaleNotice";
import {
	type DrawerMode,
	TransactionDrawer,
} from "../../components/TransactionDrawer";
import { keepLast } from "../../lib/keep-last";
import { type Month, monthLabel } from "../../lib/sgt";
import {
	hasFilters,
	parseTransactionsSearch,
	type TransactionsSearch,
} from "../../lib/transactions-search";
import { getTransactionsPage } from "../../server/transactions";
import type { TransactionsPage as TransactionsPageData } from "../../server/transactions-logic";
import { tokens } from "../../theme";

// A separate download, so other pages don't pay for AG Grid.
const TransactionsGrid = lazy(
	() => import("../../components/TransactionsGrid"),
);

const kept = keepLast<TransactionsPageData>();

export const Route = createFileRoute("/_authed/transactions")({
	validateSearch: parseTransactionsSearch,
	loaderDeps: ({ search }) => search,
	loader: ({ deps, cause }) =>
		kept.load(JSON.stringify(deps), cause, () =>
			getTransactionsPage({ data: deps }),
		),
	head: () => ({ meta: [{ title: "Transactions · kinji" }] }),
	component: TransactionsPage,
	errorComponent: LoadError,
});

function TransactionsPage() {
	const data = Route.useLoaderData();
	const deps = Route.useLoaderDeps();
	useEffect(() => kept.shown(JSON.stringify(deps), data));
	const { month, months, categories, rows, stale } = data;
	const search = Route.useSearch();
	const navigate = Route.useNavigate();
	const router = useRouter();
	const loading = useRouterState({ select: (s) => s.isLoading });
	const merchant = useMerchantFilter(search.merchant ?? "", (value) =>
		setFilter({ merchant: value || undefined }, true),
	);

	const [mode, setMode] = useState<DrawerMode>({ kind: "add" });
	const [opened, drawer] = useDisclosure(false);

	function open(next: DrawerMode) {
		setMode(next);
		drawer.open();
	}

	// Typing replaces the history entry, so Back doesn't step through half-typed names.
	function setFilter(change: TransactionsSearch, replace = false) {
		return navigate({
			search: (previous) => ({ ...previous, ...change }),
			replace,
		});
	}

	function clearFilters() {
		merchant.reset();
		return setFilter({ category: undefined, merchant: undefined });
	}

	// A new row that this month or these filters would hide looks like it wasn't added, so go to it.
	function showChanges(addedIn?: Month) {
		if (addedIn && (addedIn !== month || hasFilters(search)))
			return navigate({ search: { month: addedIn } });
		return router.invalidate();
	}

	return (
		<Stack gap="lg">
			<Group justify="space-between">
				<Title order={1} size="h2">
					Transactions
				</Title>
				<Button onClick={() => open({ kind: "add" })}>Add transaction</Button>
			</Group>

			{stale && <StaleNotice />}

			<Group gap="sm" align="flex-end">
				<Select
					label="Month"
					data={months.map((m) => ({ value: m, label: monthLabel(m) }))}
					value={month}
					onChange={(value) => setFilter({ month: value ?? undefined })}
					allowDeselect={false}
					w={{ base: "100%", xs: 180 }}
				/>
				<Select
					label="Category"
					placeholder="All categories"
					data={categories.map((c) => c.name)}
					value={search.category ?? null}
					onChange={(value) => setFilter({ category: value ?? undefined })}
					clearable
					searchable
					w={{ base: "100%", xs: 200 }}
				/>
				<TextInput
					label="Merchant"
					placeholder="Any merchant"
					type="search"
					value={merchant.text}
					onChange={(event) => merchant.type(event.currentTarget.value)}
					maxLength={200}
					w={{ base: "100%", xs: 220 }}
				/>
			</Group>

			{rows.length > 0 ? (
				<div
					aria-busy={loading}
					style={{ opacity: loading ? 0.6 : 1, transition: "opacity 120ms" }}
				>
					<ClientOnly fallback={<GridPlaceholder />}>
						<Suspense fallback={<GridPlaceholder />}>
							<TransactionsGrid
								rows={rows}
								onOpen={(row) => open({ kind: "edit", row })}
							/>
						</Suspense>
					</ClientOnly>
				</div>
			) : (
				<Paper p="xl" bg={tokens.panel}>
					{hasFilters(search) ? (
						<Stack align="flex-start" gap="sm">
							<Text>Nothing matches these filters.</Text>
							<Button variant="default" onClick={clearFilters}>
								Clear filters
							</Button>
						</Stack>
					) : (
						<Text>No transactions in {monthLabel(month)}.</Text>
					)}
				</Paper>
			)}

			<TransactionDrawer
				opened={opened}
				mode={mode}
				categories={categories}
				onClose={drawer.close}
				onDone={showChanges}
			/>
		</Stack>
	);
}

function GridPlaceholder() {
	return (
		<Paper p="xl" bg={tokens.panel}>
			<Text c={tokens.ink2}>Loading transactions…</Text>
		</Paper>
	);
}

// The text box updates as you type; the URL (and so the query) 300 ms after you stop. When the URL
// changes for another reason, e.g. Back, the box follows it.
function useMerchantFilter(inUrl: string, apply: (value: string) => void) {
	const [text, setText] = useState(inUrl);
	const applied = useRef(inUrl);
	const applyLater = useDebouncedCallback((value: string) => {
		applied.current = value.trim();
		apply(applied.current);
	}, 300);

	useEffect(() => {
		if (inUrl === applied.current) return;
		applied.current = inUrl;
		applyLater.cancel();
		setText(inUrl);
	}, [inUrl, applyLater]);

	return {
		text,
		type(value: string) {
			setText(value);
			applyLater(value);
		},
		reset() {
			applyLater.cancel();
			applied.current = "";
			setText("");
		},
	};
}
