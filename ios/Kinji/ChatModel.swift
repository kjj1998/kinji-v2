import Foundation
import Observation

/// A payment typed into the chat, from its card appearing to its end.
struct TypedPayment: Equatable, Identifiable {
    enum State { case open, adding, added, cancelled, replaced }

    /// Made once per card, so adding it again can't save a second payment.
    let id: String
    let proposal: ProposedPayment
    var category: String?
    var state = State.open
    var notice: String?
    /// An Add got no answer, so it may be saved.
    var isUnsure = false
    /// It corrects a payment that may be saved, and shares its ID.
    var isCorrection = false
    let madeAt: Date

    var canAdd: Bool { state == .open && category != nil }
    /// It can't be called off once it may be saved.
    var canCancel: Bool { state == .open && !isUnsure }
}

/// The conversation. Only in memory: it ends when the app closes or you log out.
@MainActor @Observable final class ChatModel {
    enum Content: Equatable {
        case question(String), text(String), card(ChatCard), payment(TypedPayment)
    }
    struct Entry: Equatable, Identifiable {
        let id: Int
        var content: Content
    }
    /// Why a question has no answer.
    enum Failure { case canRetry, unanswered }

    static let maxLength = 500
    private static let maxTurns = 5
    private static let correctable: TimeInterval = 30 * 60

    var text = ""
    private(set) var entries: [Entry] = []
    private(set) var isWaiting = false
    private(set) var notice: Notice?
    private(set) var categories: [Category] = []
    /// Goes up when an Add ends, whether or not it worked.
    private(set) var savesEnded = 0
    private(set) var isOpening = false

    private let session: Session
    private let now: () -> Date
    private var turns: [JSONValue] = []
    private var failed: Set<Int> = []
    private var adds: [String: Task<Void, Never>] = [:]

    init(session: Session, now: @escaping () -> Date = { .now }) {
        self.session = session
        self.now = now
    }

    // MARK: Asking

    /// Counted as the server does.
    var isTooLong: Bool { trimmed(text).unicodeScalars.count > Self.maxLength }
    var canSend: Bool { !isWaiting && !isTooLong && !trimmed(text).isEmpty }
    var lastQuestion: Entry? {
        entries.last { if case .question = $0.content { true } else { false } }
    }

    func send() async {
        guard canSend else { return }
        let question = trimmed(text)
        text = ""
        await ask(question)
    }

    /// Sends an example. What you typed stays.
    func ask(_ question: String) async {
        guard !isWaiting else { return }
        await answer(append(.question(question)), question)
    }

    func failure(_ id: Int) -> Failure? {
        guard failed.contains(id) else { return nil }
        return id == lastQuestion?.id && !isWaiting ? .canRetry : .unanswered
    }

    func retry() async {
        guard !isWaiting, let last = lastQuestion, failed.contains(last.id),
            case .question(let question) = last.content
        else { return }
        failed.remove(last.id)
        await answer(last.id, question)
    }

    private func answer(_ id: Int, _ question: String) async {
        guard let token = session.token else { return }
        isWaiting = true
        defer { isWaiting = false }
        do {
            let answer = try await session.api.ask(token: token, text: question, history: turns)
            if let text = answer.text { append(.text(text)) }
            for card in answer.cards { append(.card(card)) }
            var allShown = true
            for payment in answer.payments { allShown = await propose(payment, after: id) && allShown }
            // A follow-up must not build on a payment that got no card.
            if allShown, let turn = answer.turn { turns = Array((turns + [turn]).suffix(Self.maxTurns)) }
            if !answer.payments.isEmpty { Task { await loadCategories() } }
        } catch {
            if error as? APIError == .signedOut { session.expire(token) } else { failed.insert(id) }
        }
    }

    @discardableResult private func append(_ content: Content) -> Int {
        let id = entries.count
        entries.append(Entry(id: id, content: content))
        return id
    }

    /// The newest answer, as VoiceOver reads it out.
    var spoken: String? {
        guard let question = lastQuestion else { return nil }
        if failed.contains(question.id) { return "Couldn’t reach kinji." }
        let parts = entries.drop { $0.id <= question.id }.compactMap { spoken($0.content) }
        return parts.reduce(nil) { said, part in
            guard let said else { return part }
            return said + (said.last.map { ".?!".contains($0) } == true ? " " : ". ") + part
        }
    }

    private func spoken(_ content: Content) -> String? {
        switch content {
        case .question: nil
        case .text(let text): text
        case .card(let card):
            // The start of a long list. The rest can be read by swiping.
            ([card.title] + card.totals.flatMap { [$0.amount, $0.note] }
                + card.sections.flatMap { section in
                    [section.title].compactMap(\.self) + section.rows.prefix(5).flatMap { [$0.name, $0.amount] }
                } + [card.footer].compactMap(\.self)).joined(separator: ", ")
        case .payment(let payment):
            "Add this payment? \(payment.proposal.merchant), \(payment.proposal.amountText)"
        }
    }

    // MARK: Payments

    /// Whether it got a card. `question` is the message it came from.
    private func propose(_ proposal: ProposedPayment, after question: Int) async -> Bool {
        var id = UUID().uuidString.lowercased()
        var isUnsure = false
        var category = proposal.category
        if let name = proposal.replaces, let old = latest(name, before: question) {
            // Being saved now: wait to see whether it was.
            await adds[old.id]?.value
            guard let old = payment(old.id) else { return false }
            if old.state == .added {
                append(.text("That one is already saved. Tap it to change it."))
                return false
            }
            if old.isUnsure {
                // The server never changes the currency of a saved payment.
                guard old.proposal.currency == proposal.currency else {
                    append(.text("That one may already be saved. Tap Try again on it first."))
                    return false
                }
                // With the same ID, adding this one changes the first if it was saved.
                id = old.id
                isUnsure = true
            }
            // The assistant doesn't know what you picked on the card.
            if category == old.proposal.category, proposal.direction == old.proposal.direction {
                category = old.category
            }
            change(old.id) {
                $0.state = .replaced
                $0.notice = nil
            }
        }
        append(
            .payment(
                TypedPayment(
                    id: id, proposal: proposal, category: category,
                    notice: isUnsure ? Self.unsure : nil, isUnsure: isUnsure, isCorrection: isUnsure,
                    madeAt: now())))
        return true
    }

    /// The newest card with this name that is open or added. Cards from the same answer don't count: it can
    /// correct two payments with one name.
    private func latest(_ merchant: String, before question: Int) -> TypedPayment? {
        let since = now().addingTimeInterval(-Self.correctable)
        return payments(before: question).last {
            $0.proposal.merchant.caseInsensitiveCompare(merchant) == .orderedSame && $0.madeAt >= since
                && [.open, .adding, .added].contains($0.state)
        }
    }

    private func payments(before id: Int = .max) -> [TypedPayment] {
        entries.prefix { $0.id < id }.compactMap { if case .payment(let payment) = $0.content { payment } else { nil } }
    }

    // A replaced card can share its ID with the newer one, so the last is the one that counts.
    private func payment(_ id: String) -> TypedPayment? { payments().last { $0.id == id } }

    private func change(_ id: String, _ edit: (inout TypedPayment) -> Void) {
        for index in entries.indices.reversed() {
            guard case .payment(var payment) = entries[index].content, payment.id == id else { continue }
            edit(&payment)
            entries[index].content = .payment(payment)
            return
        }
    }

    /// The categories this payment can have. The bot's rule.
    func choices(for proposal: ProposedPayment) -> [Category] {
        guard proposal.direction == Direction.outflow.rawValue else { return categories }
        return categories.filter { $0.type == "expense" || $0.type == "transfer" }
    }

    func pick(_ category: String, for id: String) {
        guard payment(id)?.state == .open else { return }
        change(id) {
            $0.category = category
            $0.notice = $0.isUnsure ? Self.unsure : nil
        }
    }

    func cancel(_ id: String) {
        guard payment(id)?.canCancel == true else { return }
        change(id) { $0.state = .cancelled }
    }

    func add(_ id: String) async {
        guard let payment = payment(id), payment.canAdd, let category = payment.category, let token = session.token
        else { return }
        change(id) {
            $0.state = .adding
            $0.notice = nil
        }
        let task = Task { await save(payment, category, token) }
        adds[id] = task
        await task.value
        adds[id] = nil
        savesEnded += 1
    }

    private func save(_ payment: TypedPayment, _ category: String, _ token: String) async {
        let proposal = payment.proposal
        let form = TransactionForm(
            merchant: proposal.merchant, category: category, amount: proposal.amount, direction: proposal.direction,
            occurredAt: formTime(proposal.occurredAt), notes: proposal.notes ?? "")
        do {
            let answer = try await session.api.add(
                token: token, id: payment.id, form: form, currency: proposal.currency)
            switch answer.result {
            case .saved: change(payment.id) { $0.state = .added }
            // An earlier try saved it, and it was edited since.
            case .changed:
                change(payment.id) {
                    $0.state = .added
                    $0.notice =
                        $0.isCorrection
                        ? "Already saved, without this correction. Tap it to change it."
                        : "This changed somewhere else. Tap it to see the latest version."
                }
            case .invalid:
                let isCategory = answer.errors?["category"] != nil
                change(payment.id) {
                    $0.state = .open
                    $0.notice = isCategory ? "Pick a category" : answer.errors?.values.sorted().first ?? "Not saved."
                    if isCategory { $0.category = nil }
                }
                if isCategory { Task { await loadCategories() } }
            case .gone, .deleted, .unknown:
                change(payment.id) {
                    $0.state = .open
                    $0.notice = "Not saved."
                }
            }
        } catch {
            change(payment.id) {
                $0.state = .open
                $0.isUnsure = true
                $0.notice = Self.unsure
            }
            if error as? APIError == .signedOut { session.expire(token) }
        }
    }

    private static let unsure = "Couldn’t confirm that this saved. Try again: it won’t be added twice."

    // MARK: Opening

    /// The latest version of a payment, for the edit form.
    func open(_ id: String) async -> Payment? {
        guard !isOpening, let token = session.token else { return nil }
        isOpening = true
        notice = nil
        defer { isOpening = false }
        do {
            async let hasCategories = loadCategories()
            let payment = try await session.api.transaction(token: token, id: id)
            guard let payment else {
                notice = .message("This payment was deleted.")
                return nil
            }
            guard await hasCategories else { throw APIError.unreachable }
            return payment
        } catch {
            if error as? APIError == .signedOut {
                session.expire(token)
            } else {
                notice = .message("Couldn’t open this payment. Check your connection, then try again.")
            }
            return nil
        }
    }

    /// Whether there are categories to pick from. An older list is better than none.
    @discardableResult func loadCategories() async -> Bool {
        guard let token = session.token else { return false }
        do {
            categories = try await session.api.categories(token: token)
        } catch {
            if error as? APIError == .signedOut { session.expire(token) }
        }
        return !categories.isEmpty
    }

    func say(_ text: String) { notice = .message(text) }
    func dismissNotice() { notice = nil }
}
