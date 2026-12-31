import SwiftUI

/// The app once you're logged in.
struct MainTabs: View {
    let session: Session
    @State private var dashboard: DashboardModel
    @State private var review: ReviewModel
    @State private var transactions: TransactionsModel
    @State private var chat: ChatModel
    @State private var tab = TabName.dashboard
    @State private var form: TransactionFormModel?
    @Environment(\.scenePhase) private var phase

    private enum TabName { case dashboard, review, transactions, chat }

    init(session: Session) {
        self.session = session
        _dashboard = State(initialValue: DashboardModel(session: session))
        _review = State(initialValue: ReviewModel(session: session))
        _transactions = State(initialValue: TransactionsModel(session: session))
        _chat = State(initialValue: ChatModel(session: session))
    }

    var body: some View {
        TabView(selection: $tab) {
            Tab("Dashboard", systemImage: "chart.bar", value: .dashboard) {
                DashboardView(
                    model: dashboard, onLogOut: logOut, onReview: { tab = .review },
                    onOpen: { month, category in
                        // Changing tab loads it.
                        transactions.open(month, category)
                        tab = .transactions
                    })
            }
            Tab("Review", systemImage: "tray", value: .review) {
                ReviewView(model: review, onLogOut: logOut) { payment in
                    form = TransactionFormModel(
                        session: session, editing: payment, draft: review.draft(payment.id),
                        categories: review.categories)
                }
            }
            .badge(review.payments.count)
            Tab("Transactions", systemImage: "list.bullet", value: .transactions) {
                TransactionsView(model: transactions, onLogOut: logOut, onAdd: add) { payment in
                    form = TransactionFormModel(
                        session: session, editing: payment, categories: transactions.categories)
                }
            }
            Tab("Chat", systemImage: "bubble.left", value: .chat) {
                ChatView(model: chat, onLogOut: logOut) { payment in
                    // Opening it takes a moment. You may have left by then.
                    guard tab == .chat else { return }
                    form = TransactionFormModel(session: session, editing: payment, categories: chat.categories)
                }
            }
        }
        .tint(.indigoInk)
        .foregroundStyle(.indigoInk)
        .sheet(item: $form) { TransactionFormView(model: $0) { finish($0) } }
        .task { await review.load() }
        .task { await dashboard.load() }
        // Also the first time the tab opens. Something may have changed on the other one.
        .onChange(of: tab) { reload(tab) }
        // Approved, then changed tab before the answer came.
        .onChange(of: review.savesEnded) { if tab != .review { reload(tab) } }
        .onChange(of: chat.savesEnded) { reload(tab) }
        .onChange(of: phase) {
            if phase == .active, review.hasLoaded || review.notice != nil {
                reload(.review)
                if tab != .review { reload(tab) }
            }
        }
    }

    private func reload(_ tab: TabName) {
        Task {
            switch tab {
            case .dashboard: await dashboard.load()
            case .review: await review.load()
            case .transactions: await transactions.changed(addedIn: nil)
            // The conversation stays as it was.
            case .chat: break
            }
        }
    }

    private func add() {
        form = TransactionFormModel(session: session, addingAt: .now, categories: transactions.categories)
    }

    private func finish(_ model: TransactionFormModel) {
        // Another form may already be opening while this one slides away.
        if form === model { form = nil }
        var addedIn: Month?
        switch model.outcome {
        case .saved(let month): addedIn = month
        case .deleted: break
        case .gone:
            let text = "This payment was deleted."
            switch tab {
            case .review: review.say(text)
            case .chat: chat.say(text)
            case .dashboard, .transactions: transactions.say(text)
            }
        case nil: if !model.mayHaveSaved { return }
        }
        Task {
            async let first: Void = review.load()
            if tab == .transactions { await transactions.changed(addedIn: addedIn) }
            await first
        }
    }

    private func logOut() { Task { await session.signOut() } }
}

/// The menu in the corner of each tab.
struct AppMenu: View {
    let onLogOut: () -> Void

    var body: some View {
        Menu {
            Button("Log out", action: onLogOut)
        } label: {
            Label("Menu", systemImage: "ellipsis")
        }
        .tint(.indigoInk)
    }
}

/// The dark strip at the bottom of a screen.
struct NoticeBanner: View {
    let notice: Notice?
    let onRetry: () async -> Void
    let onDismiss: () -> Void

    var body: some View {
        Group {
            if let notice {
                HStack(spacing: 12) {
                    Text(text(notice)).foregroundStyle(.white).frame(maxWidth: .infinity, alignment: .leading)
                    Button {
                        if notice == .unreachable { Task { await onRetry() } } else { onDismiss() }
                    } label: {
                        Text(notice == .unreachable ? "Try again" : "Dismiss")
                            .font(.kinji(15, .semibold)).foregroundStyle(.gold)
                            .frame(minHeight: 44).contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                }
                .font(.kinji(15))
                .padding(.horizontal, 16)
                .padding(.vertical, 4)
                .background(.indigoInk, in: .rect(cornerRadius: 14))
                .padding(.horizontal, 16)
                .padding(.bottom, 8)
            }
        }
        .onChange(of: notice) { _, notice in
            if let notice { AccessibilityNotification.Announcement(text(notice)).post() }
        }
    }

    private func text(_ notice: Notice) -> String {
        switch notice {
        case .message(let text): text
        case .unreachable: "Couldn’t reach kinji."
        }
    }
}

/// The logo with a few words, where a list would be.
struct EmptyState: View {
    let title: String
    var detail: String?

    var body: some View {
        VStack(spacing: 0) {
            KinjiMark(width: 58)
            Text(title)
                .font(.kinji(21, .bold, relativeTo: .title3))
                .padding(.top, 20)
            if let detail {
                Text(detail).font(.kinji(16)).foregroundStyle(.slate).padding(.top, 4)
            }
        }
        .multilineTextAlignment(.center)
        .padding(.horizontal, 40)
    }
}
