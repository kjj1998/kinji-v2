import SwiftUI

/// Questions about your spending, and payments to add.
struct ChatView: View {
    @Bindable var model: ChatModel
    let onLogOut: () -> Void
    /// Opens the edit form.
    let onOpen: (Payment) -> Void
    @FocusState private var isTyping: Bool
    @Environment(\.dynamicTypeSize) private var typeSize

    private static let examples = [
        "How much have I spent this month?", "Where did my money go last week?",
        "Did I spend more on food than last month?", "Add $5 chicken rice",
    ]

    var body: some View {
        NavigationStack {
            GeometryReader { space in
                ScrollViewReader { scroll in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 10) {
                            Text("Chat")
                                .font(.kinji(32, .bold, relativeTo: .largeTitle)).tracking(-0.6)
                                .accessibilityAddTraits(.isHeader)
                                .padding(.horizontal, 4)
                            if model.entries.isEmpty {
                                welcome
                            } else {
                                // A short conversation sits just above the message box.
                                Spacer(minLength: 0)
                                conversation(scroll)
                            }
                        }
                        .frame(maxWidth: .infinity, minHeight: space.size.height, alignment: .topLeading)
                        .padding(.horizontal, 16)
                    }
                    .scrollDismissesKeyboard(.interactively)
                    // The start of the answer, however long it is.
                    .onChange(of: model.entries.count) { show(model.lastQuestion?.id, .top, scroll) }
                    .onChange(of: model.isWaiting) { _, isWaiting in
                        show(model.lastQuestion?.id, .top, scroll)
                        if !isWaiting, let text = model.spoken {
                            AccessibilityNotification.Announcement(text).post()
                        }
                    }
                    .onChange(of: space.size.height) { if isTyping { show(model.entries.last?.id, .bottom, scroll) } }
                }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                VStack(spacing: 0) {
                    NoticeBanner(notice: model.notice, onRetry: {}, onDismiss: model.dismissNotice)
                    messageBox
                }
            }
            .background(.mist)
            .toolbarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .topBarTrailing) { AppMenu(onLogOut: onLogOut) } }
        }
    }

    private func show(_ id: Int?, _ anchor: UnitPoint?, _ scroll: ScrollViewProxy) {
        guard let id else { return }
        // Once the new messages are laid out.
        Task { withAnimation(.snappy) { scroll.scrollTo(id, anchor: anchor) } }
    }

    // MARK: A new chat

    private var welcome: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Ask about your spending, or tell me about a payment to add it.")
                .font(.kinji(17))
                .padding(.horizontal, 4)
                .padding(.bottom, 4)
            ForEach(Self.examples, id: \.self) { example in
                Button { Task { await model.ask(example) } } label: {
                    Text(example)
                        .font(.kinji(17))
                        .multilineTextAlignment(.leading)
                        .padding(.horizontal, 15)
                        .padding(.vertical, 10)
                        .frame(minHeight: 46)
                        .background(.white, in: .rect(cornerRadius: 16))
                        .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityHint("Sends this")
            }
        }
    }

    // MARK: Messages

    @ViewBuilder private func conversation(_ scroll: ScrollViewProxy) -> some View {
        ForEach(model.entries) { entry in
            Group {
                switch entry.content {
                case .question(let text): question(text, model.failure(entry.id))
                case .text(let text): Text(text).font(.kinji(17)).padding(.horizontal, 4).textSelection(.enabled)
                case .card(let card): AnswerCard(card: card, onOpen: open)
                case .payment(let payment): 
                    TypedPaymentCard(payment: payment, model: model) { open(payment.id) }
                        // The card grew: keep its buttons in view.
                        .onChange(of: payment.notice) { show(entry.id, nil, scroll) }
                }
            }
            .id(entry.id)
        }
        if model.isWaiting { Waiting().padding(.horizontal, 4).padding(.vertical, 4) }
        Color.clear.frame(height: 2)
    }

    private func question(_ text: String, _ failure: ChatModel.Failure?) -> some View {
        VStack(alignment: .trailing, spacing: 0) {
            Text(text)
                .font(.kinji(17))
                .foregroundStyle(.white)
                .padding(.horizontal, 15)
                .padding(.vertical, 10)
                .background(.indigoInk, in: .rect(cornerRadius: 18))
                .accessibilityLabel("You: \(text)")
            if let failure {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 6) { problem(failure) }
                    VStack(alignment: .trailing, spacing: 0) { problem(failure) }
                }
                .font(.kinji(15))
                .foregroundStyle(.beniInk)
                .padding(.trailing, 2)
            }
        }
        .padding(.leading, 44)
        .frame(maxWidth: .infinity, alignment: .trailing)
    }

    @ViewBuilder private func problem(_ failure: ChatModel.Failure) -> some View {
        Text("Couldn’t reach kinji.").padding(.vertical, 4)
        if failure == .canRetry {
            Button { Task { await model.retry() } } label: {
                Text("Try again").font(.kinji(15, .semibold)).underline()
                    .frame(minWidth: 44, minHeight: 44).contentShape(.rect)
            }
            .buttonStyle(.plain)
        }
    }

    private func open(_ id: String) {
        isTyping = false
        Task { if let payment = await model.open(id) { onOpen(payment) } }
    }

    // MARK: The message box

    private var messageBox: some View {
        VStack(alignment: .leading, spacing: 4) {
            if model.isTooLong {
                Text("Too long. Use \(ChatModel.maxLength) characters or fewer.")
                    .font(.kinji(15, .semibold)).foregroundStyle(.beniInk).padding(.horizontal, 18)
            }
            HStack(alignment: .bottom, spacing: 9) {
                TextField("Message", text: $model.text, prompt: prompt, axis: .vertical)
                    .font(.kinji(17))
                    .lineLimit(1...5)
                    .focused($isTyping)
                    .padding(.horizontal, 18)
                    .padding(.vertical, 11)
                    .frame(minHeight: 46)
                    .background(.white, in: .rect(cornerRadius: 23))
                    .contentShape(.rect)
                    .onTapGesture { isTyping = true }
                Button(action: send) {
                    Image(systemName: "arrow.up")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(model.canSend ? .indigoInk : .slateLight)
                        .frame(width: 46, height: 46)
                        .background(model.canSend ? .gold : .line, in: .circle)
                        .contentShape(.circle)
                }
                .buttonStyle(.plain)
                .disabled(!model.canSend)
                .accessibilityLabel("Send")
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(.mist)
    }

    private func send() {
        // With the largest text, the keyboard would leave no room for the answer.
        if typeSize.isAccessibilitySize { isTyping = false }
        Task { await model.send() }
    }

    private var prompt: Text { Text("Ask, or add a payment").foregroundStyle(.slate) }
}

// MARK: Pieces

private struct Waiting: View {
    @Environment(\.accessibilityReduceMotion) private var isStill

    var body: some View {
        HStack(spacing: 10) {
            PhaseAnimator(isStill ? [0] : [0, 1, 2]) { lit in
                HStack(spacing: 5) {
                    ForEach(0..<3, id: \.self) { dot in
                        Circle().fill(.slate).frame(width: 8, height: 8).opacity(dot == lit ? 1 : 0.35)
                    }
                }
            } animation: { _ in .easeInOut(duration: 0.4) }
            .accessibilityHidden(true)
            Text("Checking your payments").font(.kinji(17)).foregroundStyle(.slate)
        }
    }
}

private struct AnswerCard: View {
    let card: ChatCard
    let onOpen: (String) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            small(card.title).accessibilityAddTraits(.isHeader)
            ForEach(card.totals.indices, id: \.self) { index in
                let total = card.totals[index]
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .firstTextBaseline, spacing: 7) { amount(total.amount); small(total.note) }
                    VStack(alignment: .leading, spacing: 0) { amount(total.amount); small(total.note) }
                }
                .padding(.top, 2)
                .accessibilityElement(children: .combine)
            }
            ForEach(card.sections.indices, id: \.self) { index in
                let section = card.sections[index]
                if let title = section.title {
                    small(title).padding(.top, 10).accessibilityAddTraits(.isHeader)
                }
                if section.rows.contains(where: { $0.share != nil }) {
                    ForEach(section.rows.indices, id: \.self) { bar(section.rows[$0], isFirst: $0 == 0) }
                } else {
                    Rows(section.rows) { row($0) }
                }
            }
            if let footer = card.footer { small(footer).padding(.top, 6) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .background(.white, in: .rect(cornerRadius: 18))
    }

    private func small(_ text: String) -> some View {
        Text(text).font(.kinji(15)).foregroundStyle(.slate)
    }

    private func amount(_ text: String) -> some View {
        Text(text).font(.kinji(23, .semibold, relativeTo: .title2)).lineLimit(1).minimumScaleFactor(0.5)
    }

    private func bar(_ row: ChatCard.Row, isFirst: Bool) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            NameAndAmount(name: row.name, amount: row.amount)
            if let note = row.note { small(note) }
            if let share = row.share, share > 0 {
                GeometryReader { space in
                    Bar(fill: isFirst ? .gold : .barMuted, isSideways: true)
                        .frame(width: max(2, space.size.width * min(1, share)))
                }
                .frame(height: 8)
            }
        }
        .padding(.top, 9)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder private func row(_ row: ChatCard.Row) -> some View {
        let text = TextRow(title: row.name, note: row.note, amount: row.amount, color: color(row.tone))
        if let id = row.id {
            Button { onOpen(id) } label: { text.frame(minHeight: 44).contentShape(.rect) }
                .buttonStyle(.plain)
                .accessibilityHint("Opens this payment")
        } else {
            text
        }
    }

    private func color(_ tone: String?) -> Color {
        switch tone {
        case "in", "down": .tokiwaInk
        case "up": .beniInk
        default: .indigoInk
        }
    }
}

/// A payment typed into the chat.
private struct TypedPaymentCard: View {
    let payment: TypedPayment
    let model: ChatModel
    let onOpen: () -> Void
    @State private var isPicking = false
    @Environment(\.dynamicTypeSize) private var typeSize

    private var proposal: ProposedPayment { payment.proposal }
    private var isAsking: Bool { payment.state == .open || payment.state == .adding }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if isAsking { Text("Add this payment?").font(.kinji(17)).padding(.horizontal, 4) }
            if payment.state == .added {
                Button(action: onOpen) { card.contentShape(.rect) }
                    .buttonStyle(.plain)
                    .accessibilityHint("Opens this payment")
            } else {
                card.opacity(payment.state == .replaced || payment.state == .cancelled ? 0.6 : 1)
            }
        }
        .onChange(of: payment.state) { _, state in
            // A correction arrived while the picker was open.
            if state != .open { isPicking = false }
            if state == .added { AccessibilityNotification.Announcement("Added").post() }
        }
        .onChange(of: payment.notice) { _, notice in
            if let notice { AccessibilityNotification.Announcement(notice).post() }
        }
        .sheet(isPresented: $isPicking) {
            CategoryPicker(
                categories: model.choices(for: proposal), selected: payment.category, suggested: proposal.category
            ) { model.pick($0, for: payment.id) }
        }
    }

    private var card: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 2) {
                if typeSize.isAccessibilitySize {
                    name
                    amount.minimumScaleFactor(0.5)
                } else {
                    ViewThatFits(in: .horizontal) {
                        HStack(alignment: .firstTextBaseline, spacing: 12) {
                            name.frame(minWidth: 130, idealWidth: 130, maxWidth: .infinity, alignment: .leading)
                            amount.fixedSize()
                        }
                        VStack(alignment: .leading, spacing: 4) { name; amount.minimumScaleFactor(0.5) }
                    }
                }
                Group {
                    Text(isAsking ? proposal.dateText : [proposal.dateText, payment.category].compactMap(\.self).joined(separator: ", "))
                    if let notes = proposal.notes { Text("Note: \(notes)") }
                }
                .font(.kinji(15))
                .foregroundStyle(.slate)
            }
            .accessibilityElement(children: .combine)
            if isAsking {
                if !proposal.similar.isEmpty { similar.padding(.top, 12) }
                CategoryButton(category: payment.category) { pick() }
                    .disabled(payment.state == .adding)
                    .padding(.top, 12)
            }
            if let notice = payment.notice {
                Text(notice).font(.kinji(15, .semibold))
                    .foregroundStyle(payment.state == .added ? .slate : .beniInk)
                    .padding(.top, 10)
            }
            ending.padding(.top, 10)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background(.white, in: .rect(cornerRadius: 18))
    }

    private func pick() {
        guard model.categories.isEmpty else { return isPicking = true }
        Task {
            if await model.loadCategories() {
                isPicking = true
            } else {
                model.say("Couldn’t load the categories. Check your connection, then try again.")
            }
        }
    }

    private var name: some View {
        Text(proposal.merchant).font(.kinji(19, .semibold, relativeTo: .headline)).multilineTextAlignment(.leading)
    }

    private var amount: some View {
        Text(proposal.amountText)
            .font(.kinji(19, .semibold, relativeTo: .headline))
            .foregroundStyle(proposal.direction == Direction.inflow.rawValue ? .tokiwa : .indigoInk)
            .lineLimit(1)
    }

    private var similar: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("You may already have this").font(.kinji(15, .semibold))
            ForEach(proposal.similar.indices, id: \.self) { Text(proposal.similar[$0].text).font(.kinji(15)) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 13)
        .padding(.vertical, 10)
        .background(.goldSoft.opacity(0.5), in: .rect(cornerRadius: 12))
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder private var ending: some View {
        switch payment.state {
        case .open, .adding:
            VStack(alignment: .leading, spacing: 8) {
                let sideBySide = !typeSize.isAccessibilitySize
                let layout = sideBySide ? AnyLayout(HStackLayout(spacing: 10)) : AnyLayout(VStackLayout(spacing: 10))
                layout {
                    if payment.canCancel || (payment.state == .adding && !payment.isUnsure) {
                        Button("Cancel") { model.cancel(payment.id) }
                            .buttonStyle(QuietButtonStyle())
                            .disabled(payment.state == .adding)
                    }
                    Button { Task { await model.add(payment.id) } } label: {
                        if payment.state == .adding {
                            ProgressView().tint(.indigoInk).accessibilityLabel("Adding")
                        } else {
                            Text(payment.isUnsure ? "Try again" : "Add")
                        }
                    }
                    .buttonStyle(MainButtonStyle())
                    .disabled(!payment.canAdd)
                }
                if payment.category == nil, payment.notice == nil {
                    Text("Pick a category first.").font(.kinji(15)).foregroundStyle(.slate)
                }
            }
        case .added:
            Label("Added", systemImage: "checkmark").font(.kinji(15, .semibold)).foregroundStyle(.tokiwaInk)
        case .cancelled: Text("Cancelled").font(.kinji(15)).foregroundStyle(.slate)
        case .replaced: Text("Replaced").font(.kinji(15)).foregroundStyle(.slate)
        }
    }
}

/// Beside the gold button.
private struct QuietButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.kinji(17, .semibold))
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, minHeight: 48)
            .background(.mist, in: .rect(cornerRadius: 12))
            .opacity(configuration.isPressed ? 0.6 : 1)
            .contentShape(.rect)
    }
}
