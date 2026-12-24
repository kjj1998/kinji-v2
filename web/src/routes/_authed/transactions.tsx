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
import { useDebouncedCallback } from "@mantine/hooks";
import {
	ClientOnly,
	createFileRoute,
	useRouterState,
} from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { LoadError } from "../../components/LoadError";
import { monthLabel } from "../../lib/sgt";
import {
	hasFilters,
	parseTransactionsSearch,
	type TransactionsSearch,
} from "../../lib/transactions-search";
import { getTransactionsPage } from "../../server/transactions";
import { tokens } from "../../theme";

// A separate download, so other pages don't pay for AG Grid.
const TransactionsGrid = lazy(
	() => import("../../components/TransactionsGrid"),
);

export const Route = createFileRoute("/_authed/transactions")({
	validateSearch: parseTransactionsSearch,
	loaderDeps: ({ search }) => search,
	loader: ({ deps }) => getTransactionsPage({ data: deps }),
	head: () => ({ meta: [{ title: "Transactions · kinji" }] }),
	component: TransactionsPage,
	errorComponent: LoadError,
});

function TransactionsPage() {
	const { month, months, categories, rows } = Route.useLoaderData();
	const search = Route.useSearch();
	const navigate = Route.useNavigate();
	const loading = useRouterState({ select: (s) => s.isLoading });
	const merchant = useMerchantFilter(search.merchant ?? "", (value) =>
		setFilter({ merchant: value || undefined }, true),
	);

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

	return (
		<Stack gap="lg">
			<Title order={1} size="h2">
				Transactions
			</Title>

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
							<TransactionsGrid rows={rows} onOpen={() => {}} />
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
