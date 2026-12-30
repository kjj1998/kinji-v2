import SwiftUI

struct ReviewView: View {
    let model: ReviewModel
    let onLogOut: () -> Void
    /// Opens the edit form, for a payment with no amount.
    let onEdit: (Payment) -> Void

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    header
                    ForEach(model.payments) { payment in
                        PaymentCard(payment: payment, model: model) { onEdit(payment) }
                    }
                }
                // Without cards, nothing else makes the page as wide as the screen.
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
                .animation(.snappy, value: model.payments.map(\.id))
            }
            // Pinned, so it is seen however far down the list is. At the bottom it moves no card.
            .safeAreaInset(edge: .bottom) {
                NoticeBanner(notice: model.notice, onRetry: model.load, onDismiss: model.dismissNotice)
            }
            .scrollDismissesKeyboard(.interactively)
            .overlay { if model.payments.isEmpty { empty } }
            // Its own task: SwiftUI cancels a refresh when the screen redraws.
            .refreshable { await Task { await model.load() }.value }
            .background(.mist)
            .toolbarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .topBarTrailing) { AppMenu(onLogOut: onLogOut) } }
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("Review")
                .font(.kinji(32, .bold, relativeTo: .largeTitle)).tracking(-0.6)
                .accessibilityAddTraits(.isHeader)
            if !model.payments.isEmpty {
                let count = model.payments.count
                Text("\(count) \(count == 1 ? "payment" : "payments") to review")
                    .font(.kinji(16)).foregroundStyle(.slate)
            }
        }
        .padding(.horizontal, 4)
    }

    @ViewBuilder private var empty: some View {
        if model.hasLoaded {
            EmptyState(title: "Nothing to review", detail: "New payments that need a look will show up here.")
                .allowsHitTesting(false)
        } else if model.isLoading {
            ProgressView().accessibilityLabel("Loading")
        }
    }
}
