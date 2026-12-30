import SwiftUI

struct ReviewView: View {
    let session: Session
    @State private var model: ReviewModel
    @Environment(\.scenePhase) private var phase

    init(session: Session) {
        self.session = session
        _model = State(initialValue: ReviewModel(session: session))
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    header
                    ForEach(model.payments) { PaymentCard(payment: $0, model: model) }
                }
                // Without cards, nothing else makes the page as wide as the screen.
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
                .animation(.snappy, value: model.payments.map(\.id))
            }
            // Pinned, so it is seen however far down the list is. At the bottom it moves no card.
            .safeAreaInset(edge: .bottom) {
                if let notice = model.notice {
                    banner(notice).padding(.horizontal, 16).padding(.bottom, 8)
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .overlay { if model.payments.isEmpty { empty } }
            // Its own task: SwiftUI cancels a refresh when the screen redraws.
            .refreshable { await Task { await model.load() }.value }
            .background(.mist)
            .toolbarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button("Log out") { Task { await session.signOut() } }
                    } label: {
                        Label("Menu", systemImage: "ellipsis")
                    }
                    .tint(.indigoInk)
                }
            }
        }
        .foregroundStyle(.indigoInk)
        .task { await model.load() }
        .onChange(of: phase) { old, new in
            // The first load is above; this is for coming back.
            if new == .active, model.hasLoaded || model.notice != nil { Task { await model.load() } }
        }
        .onChange(of: model.notice) { _, notice in
            if let notice { AccessibilityNotification.Announcement(text(notice)).post() }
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

    private func text(_ notice: ReviewModel.Notice) -> String {
        switch notice {
        case .message(let text): text
        case .unreachable: "Couldn’t reach kinji."
        }
    }

    private func banner(_ notice: ReviewModel.Notice) -> some View {
        HStack(spacing: 12) {
            Text(text(notice)).foregroundStyle(.white).frame(maxWidth: .infinity, alignment: .leading)
            Button {
                if notice == .unreachable { Task { await model.load() } } else { model.dismissNotice() }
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
    }

    @ViewBuilder private var empty: some View {
        if model.hasLoaded {
            VStack(spacing: 0) {
                KinjiMark(width: 58)
                Text("Nothing to review")
                    .font(.kinji(21, .bold, relativeTo: .title3)).multilineTextAlignment(.center)
                    .padding(.top, 20)
                Text("New payments that need a look will show up here.")
                    .font(.kinji(16)).foregroundStyle(.slate).multilineTextAlignment(.center)
                    .padding(.top, 4)
            }
            .padding(.horizontal, 40)
            .allowsHitTesting(false)
        } else if model.isLoading {
            ProgressView().accessibilityLabel("Loading")
        }
    }
}
