import { Stack, Text } from "@mantine/core";
import { useMediaQuery } from "@mantine/hooks";
import {
	type CellKeyDownEvent,
	CellStyleModule,
	ClientSideRowModelModule,
	type ColDef,
	EventApiModule,
	RowStyleModule,
	themeQuartz,
	ValidationModule,
} from "ag-grid-community";
import {
	AgGridProvider,
	AgGridReact,
	type CustomCellRendererProps,
} from "ag-grid-react";
import { formatSgt } from "../lib/sgt";
import {
	merchantName,
	signedAmount,
	statusLabel,
} from "../lib/transaction-display";
import type { TransactionRow } from "../server/db/transactions";
import { tokens } from "../theme";
import { Figures } from "./Figures";

// Loaded in the browser only, and only by the transactions page (see its lazy import): AG Grid is
// the app's largest dependency. In development it also explains a missing module in the console.
const modules = [
	ClientSideRowModelModule,
	CellStyleModule,
	EventApiModule,
	RowStyleModule,
	...(import.meta.env.DEV ? [ValidationModule] : []),
];

const gridTheme = themeQuartz.withParams({
	fontFamily: "inherit",
	fontSize: 14,
	foregroundColor: tokens.indigo,
	backgroundColor: tokens.panel,
	headerBackgroundColor: tokens.panel,
	headerTextColor: tokens.ink2,
	headerFontWeight: 600,
	borderColor: tokens.rule,
	rowHoverColor: tokens.mist,
	accentColor: tokens.gold,
	wrapperBorderRadius: 12,
});

type CellProps = CustomCellRendererProps<TransactionRow>;

function MerchantCell({ data }: CellProps) {
	const name = data && merchantName(data);
	return (
		<Text span inherit c={name ? undefined : tokens.ink2}>
			{name ?? "Unknown merchant"}
		</Text>
	);
}

function CategoryCell({ data }: CellProps) {
	return (
		<Text span inherit c={data?.category ? undefined : tokens.beni}>
			{data?.category ?? "Needs category"}
		</Text>
	);
}

// On a phone: the merchant, with the category and date underneath, so the amount always fits.
function StackedCell(props: CellProps) {
	if (!props.data) return null;
	return (
		<Stack gap={2} h="100%" justify="center" style={{ lineHeight: 1.35 }}>
			<Text inherit fw={500} truncate>
				<MerchantCell {...props} />
			</Text>
			<Text size="xs" c={tokens.ink2} truncate>
				<CategoryCell {...props} /> · {formatSgt(props.data.occurredAt)}
			</Text>
		</Stack>
	);
}

function AmountCell({ data }: CellProps) {
	if (!data) return null;
	return (
		<Text
			span
			inherit
			fw={600}
			c={data.direction === "inflow" ? tokens.tokiwa : undefined}
		>
			<Figures>{signedAmount(data)}</Figures>
		</Text>
	);
}

const date: ColDef<TransactionRow> = {
	headerName: "Date",
	field: "occurredAt",
	valueFormatter: ({ value }) => formatSgt(value),
	width: 160,
};
const merchant: ColDef<TransactionRow> = {
	headerName: "Merchant",
	colId: "merchant",
	valueGetter: ({ data }) => (data && merchantName(data)) ?? "",
	cellRenderer: MerchantCell,
	flex: 2,
	minWidth: 110,
};
const amount: ColDef<TransactionRow> = {
	headerName: "Amount",
	field: "amountCents",
	cellRenderer: AmountCell,
	type: "rightAligned",
	width: 130,
};

const wideColumns: ColDef<TransactionRow>[] = [
	date,
	merchant,
	{
		headerName: "Category",
		field: "category",
		cellRenderer: CategoryCell,
		width: 150,
	},
	amount,
	{
		headerName: "Status",
		field: "status",
		valueFormatter: ({ value }) => statusLabel(value),
		width: 130,
	},
	{ headerName: "Notes", field: "notes", flex: 1 },
];

const phoneColumns: ColDef<TransactionRow>[] = [
	{ ...date, headerName: "Payment", cellRenderer: StackedCell, flex: 1 },
	amount,
];

export interface TransactionsGridProps {
	rows: TransactionRow[];
	onOpen: (row: TransactionRow) => void;
}

export default function TransactionsGrid({
	rows,
	onOpen,
}: TransactionsGridProps) {
	// The same width at which the sidebar collapses (theme breakpoint md).
	const wide = useMediaQuery("(min-width: 60em)", true, {
		getInitialValueInEffect: false,
	});

	const columns = wide ? wideColumns : phoneColumns;

	function onCellKeyDown({ data, event }: CellKeyDownEvent<TransactionRow>) {
		if (data && event instanceof KeyboardEvent && event.key === "Enter")
			onOpen(data);
	}

	return (
		<AgGridProvider modules={modules}>
			<AgGridReact
				theme={gridTheme}
				rowData={rows}
				rowHeight={wide ? 44 : 60}
				columnDefs={columns}
				getRowId={({ data }) => data.id}
				defaultColDef={{ resizable: false, suppressMovable: true }}
				rowStyle={{ cursor: "pointer" }}
				// A month is at most a few hundred rows: let the page scroll, not a box inside it.
				domLayout="autoHeight"
				onRowClicked={({ data }) => data && onOpen(data)}
				onCellKeyDown={(event) => {
					if ("column" in event) onCellKeyDown(event);
				}}
			/>
		</AgGridProvider>
	);
}
