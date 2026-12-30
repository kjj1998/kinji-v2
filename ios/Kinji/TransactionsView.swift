import SwiftUI

struct TransactionsView: View {
    @Bindable var model: TransactionsModel
    let onLogOut: () -> Void
    let onAdd: () -> Void
    let onEdit: (Payment) -> Void
    @State private var isSearching = false
    @State private var isFiltering = false
    @FocusState private var searchFocused: Bool

    var body: some View {
        NavigationStack {
            Group { if isSearching { search } else { list } }
                .safeAreaInset(edge: .bottom) {
                    NoticeBanner(
                        notice: isSearching ? model.searchNotice : model.notice,
                        onRetry: { if isSearching { await model.search() } else { await model.load() } },
                        onDismiss: model.dismissNotice)
                }
                .background(.mist)
                .toolbarTitleDisplayMode(.inline)
                .toolbar(isSearching ? .hidden : .visible, for: .navigationBar)
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) { AppMenu(onLogOut: onLogOut) }
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        Button("Search", systemImage: "magnifyingglass") { isSearching = true }
                        Button("Filter by category", systemImage: "line.3.horizontal.decrease") {
                            isFiltering = true
                        }
                        .disabled(model.categories.isEmpty)
                    }
                    if #available(iOS 26, *) { ToolbarSpacer(.fixed, placement: .topBarTrailing) }
                    ToolbarItem(placement: .topBarTrailing) {
                        Button(action: onAdd) {
                            Label {
                                Text("Add a payment")
                            } icon: {
                                // A palette, because the gold style would draw it white.
                                Image(systemName: "plus")
                                    .symbolRenderingMode(.palette).foregroundStyle(.indigoInk)
                            }
                        }
                        .modifier(GoldButton())
                        .disabled(model.categories.isEmpty)
                    }
                }
        }
        .sheet(isPresented: $isFiltering) {
            CategoryPicker(categories: model.categories, selected: model.category, suggested: nil) { name in
                Task { await model.filter(name) }
            }
        }
    }

    // MARK: The list

    private var list: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                Text("Transactions")
                    .font(.kinji(32, .bold, relativeTo: .largeTitle)).tracking(-0.6)
                    .accessibilityAddTraits(.isHeader)
                    .padding(.horizontal, 4)
                    .padding(.bottom, 10)
                if let month = model.month { months(month) }
                if let category = model.category { chip(category) }
                if model.isEmpty {
                    EmptyState(title: emptyTitle).frame(maxWidth: .infinity).padding(.top, 110)
                } else if model.sections.isEmpty, model.isLoading {
                    ProgressView().accessibilityLabel("Loading").frame(maxWidth: .infinity).padding(.top, 130)
                }
                sections(model.sections) { "\($0.category ?? "No category") · \(paymentTime($0.occurredAt))" }
            }
            .padding(.horizontal, 16)
            .padding(.bottom, 24)
        }
        // Its own task: SwiftUI cancels a refresh when the screen redraws.
        .refreshable { await Task { await model.load() }.value }
    }

    private var emptyTitle: String {
        let month = model.month?.name ?? "this month"
        return if let category = model.category { "No \(category) in \(month)" } else { "No transactions in \(month)" }
    }

    private func months(_ month: Month) -> some View {
        HStack {
            step(-1, "chevron.left", "Previous month")
            Text(month.title)
                .font(.kinji(17, .semibold)).multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
            step(1, "chevron.right", "Next month")
        }
        .frame(minHeight: 46)
        .background(.white, in: .rect(cornerRadius: 12))
    }

    private func step(_ by: Int, _ image: String, _ label: String) -> some View {
        Button { Task { await model.step(by) } } label: {
            Image(systemName: image)
                .fontWeight(.semibold)
                .frame(width: 52, height: 46)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .opacity(model.canStep(by) ? 1 : 0.25)
        .disabled(!model.canStep(by))
        .accessibilityLabel(label)
    }

    private func chip(_ category: String) -> some View {
        Button { Task { await model.filter(nil) } } label: {
            HStack(spacing: 8) {
                Text(category)
                Image(systemName: "xmark").font(.caption.weight(.bold))
            }
            .font(.kinji(15, .semibold))
            .foregroundStyle(.white)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(.indigoInk, in: .rect(cornerRadius: 18))
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .padding(.top, 6)
        .accessibilityLabel("Showing \(category)")
        .accessibilityHint("Shows every category")
    }

    // MARK: Search

    private var search: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                TextField("Search every month", text: $model.searchText)
                    .font(.kinji(17))
                    .autocorrectionDisabled()
                    .submitLabel(.search)
                    .focused($searchFocused)
                    .padding(.horizontal, 14)
                    .frame(minHeight: 46)
                    .background(.white, in: .rect(cornerRadius: 12))
                Button("Cancel") {
                    isSearching = false
                    model.endSearch()
                }
                .font(.kinji(17, .semibold))
                .foregroundStyle(.goldInk)
                .frame(minHeight: 44)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if let found = model.found {
                        sections(found.sections) {
                            "\($0.category ?? "No category") · \(paymentDay($0.occurredAt))"
                        }
                        if found.sections.isEmpty {
                            hint("No payments match.")
                        } else if found.more {
                            hint("Showing the newest 100. Type more to narrow it down.")
                        }
                    } else if model.isSearching {
                        ProgressView().accessibilityLabel("Searching")
                            .frame(maxWidth: .infinity).padding(.top, 60)
                    } else if model.notice == nil {
                        hint("Type at least 2 letters of the merchant’s name.")
                    }
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
            }
            .scrollDismissesKeyboard(.immediately)
        }
        .onAppear { searchFocused = true }
        // Not .task(id:), which would also search again each time the screen comes back.
        .onChange(of: model.searchText) { Task { await model.search() } }
    }

    private func hint(_ text: String) -> some View {
        Text(text)
            .font(.kinji(16)).foregroundStyle(.slate).multilineTextAlignment(.center)
            .frame(maxWidth: .infinity)
            .padding(.top, 24)
    }

    // MARK: Rows

    private func sections(
        _ sections: [TransactionsModel.Section], detail: @escaping (Payment) -> String
    ) -> some View {
        ForEach(sections) { section in
            Text(section.title)
                .font(.kinji(15, .semibold)).foregroundStyle(.slate)
                .accessibilityAddTraits(.isHeader)
                .padding(.horizontal, 4)
                .padding(.top, 14)
                .padding(.bottom, 6)
            VStack(spacing: 0) {
                ForEach(section.payments) { payment in
                    if payment.id != section.payments.first?.id { Divider().overlay(.line) }
                    TransactionRow(payment: payment, detail: detail(payment)) { onEdit(payment) }
                }
            }
            .padding(.horizontal, 16)
            .background(.white, in: .rect(cornerRadius: 16))
        }
    }
}

private struct GoldButton: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 26, *) {
            content.buttonStyle(.glassProminent).tint(.gold)
        } else {
            content
        }
    }
}

private struct TransactionRow: View {
    let payment: Payment
    let detail: String
    let onTap: () -> Void

    var body: some View {
        Button(action: onTap) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 12) {
                    words.frame(minWidth: 170, idealWidth: 170, maxWidth: .infinity, alignment: .leading)
                    amount
                }
                VStack(alignment: .leading, spacing: 2) { words; amount }
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.vertical, 11)
            .frame(minHeight: 62)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityHint("Edits this payment")
    }

    private var words: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(displayName(payment)).font(.kinji(17, .semibold))
            Text(detail).font(.kinji(15)).foregroundStyle(.slate)
            if payment.needsReview {
                Text("Needs review").font(.kinji(15, .semibold)).foregroundStyle(.beni)
            }
        }
        .multilineTextAlignment(.leading)
    }

    private var amount: some View {
        Text(signedAmount(payment))
            .font(.kinji(17, .semibold))
            .foregroundStyle(payment.direction == .inflow ? .tokiwa : .indigoInk)
            .fixedSize()
    }
}
