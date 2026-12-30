import Foundation
import Observation

/// What a screen says at the bottom.
enum Notice: Equatable {
    case message(String)
    /// Shown with "Try again".
    case unreachable
}

/// The payments waiting for review, and the changes not saved yet. Everything here is only in memory.
@MainActor @Observable final class ReviewModel {
    private(set) var payments: [Payment] = []
    private(set) var categories: [Category] = []
    private(set) var hasLoaded = false
    private(set) var isLoading = false
    private(set) var notice: Notice?
    /// Goes up each time a save ends, whatever its result.
    private(set) var savesEnded = 0
    private var drafts: [String: Draft] = [:]
    private var cardNotices: [String: String] = [:]
    private var saving: Set<String> = []

    private let session: Session
    // Reloads are numbered, so a slow old one can't undo what happened since.
    private var loadsStarted = 0
    private var lastShown = 0
    // For each payment handled here: the newest reload that had started by then.
    private var handled: [String: Int] = [:]
    // A tap this soon after the cards moved was probably meant for another card.
    private let settle: Duration
    private var movedAt: ContinuousClock.Instant?

    init(session: Session, settle: Duration = .milliseconds(500)) {
        self.session = session
        self.settle = settle
    }

    func draft(_ id: String) -> Draft { drafts[id] ?? Draft() }
    func cardNotice(_ id: String) -> String? { cardNotices[id] }
    func isSaving(_ id: String) -> Bool { saving.contains(id) }
    func dismissNotice() { notice = nil }
    func say(_ text: String) { notice = .message(text) }

    func pick(_ category: String, for id: String) {
        drafts[id, default: Draft()].category = category
        cardNotices[id] = nil
        forgetToRemember(id)
    }

    /// nil ends the change. The server accepts at most 200 characters, counted as UTF-16.
    func rename(_ name: String?, for id: String) {
        var name = name
        while let long = name, long.utf16.count > 200 { name = String(long.dropLast()) }
        drafts[id, default: Draft()].merchant = name
        // Not while typing: an emptied field may be about to get a new name.
        if name == nil { forgetToRemember(id) }
    }

    /// The switch starts off again after it has been hidden.
    private func forgetToRemember(_ id: String) {
        guard let payment = payments.first(where: { $0.id == id }) else { return }
        if rememberLabel(payment, draft(id)) == nil { drafts[id]?.remember = false }
    }

    func remember(_ on: Bool, for id: String) { drafts[id, default: Draft()].remember = on }

    /// Loads the list. Unsaved changes stay.
    func load() async {
        guard let token = session.token else { return }
        loadsStarted += 1
        let number = loadsStarted
        isLoading = true
        defer { if number == loadsStarted { isLoading = false } }
        do {
            let page = try await session.api.review(token: token)
            guard number > lastShown else { return }
            lastShown = number
            show(page, from: number)
        } catch {
            // A newer reload has already answered.
            if number > lastShown { fail(error, token) }
        }
    }

    /// Does what the card's main button says.
    func submit(_ id: String) async {
        guard let token = session.token, !saving.contains(id),
            let payment = payments.first(where: { $0.id == id })
        else { return }
        if let movedAt, ContinuousClock.now - movedAt < settle { return }
        let draft = draft(id)
        let action = mainAction(payment, draft)
        if case .blocked = action { return }

        saving.insert(id)
        cardNotices[id] = nil
        defer {
            saving.remove(id)
            savesEnded += 1
        }
        do {
            let result: SaveResult
            if case .save = action, let category = draft.category ?? payment.category {
                let change = Change(
                    version: payment.version, category: category,
                    merchant: changedMerchant(payment, draft),
                    remember: draft.remember && rememberLabel(payment, draft) != nil)
                result = try await session.api.save(token: token, id: id, change: change)
            } else {
                result = try await session.api.approve(token: token, id: id, version: payment.version)
            }
            await finish(payment, result)
        } catch {
            fail(error, token)
        }
    }

    private func finish(_ payment: Payment, _ result: SaveResult) async {
        let name = displayName(payment)
        // The server answered, so it can be reached.
        if notice == .unreachable { notice = nil }
        switch result {
        case .saved:
            leave(payment.id)
        case .reviewed:
            leave(payment.id)
            notice = .message("Already reviewed: \(name).")
        case .gone:
            leave(payment.id)
            notice = .message("This payment was deleted: \(name).")
        case .invalid:
            drafts[payment.id]?.category = nil
            await reload(payment, saying: "That category no longer exists. Pick another.")
        // "uncategorized": the category was removed after this list loaded.
        case .changed, .uncategorized:
            await reload(payment, saying: "Not saved: this changed somewhere else.")
        case .unknown:
            await reload(payment, saying: "Not saved.")
        }
    }

    /// Shows the latest version. The unsaved name and category stay, but remembering them must be
    /// chosen again.
    private func reload(_ payment: Payment, saying text: String) async {
        drafts[payment.id]?.remember = false
        await load()
        if payments.contains(where: { $0.id == payment.id }) {
            cardNotices[payment.id] = text
        } else if session.isSignedIn, notice != .unreachable {
            notice = .message("Not saved: \(displayName(payment)).")
        }
    }

    private func leave(_ id: String) {
        handled[id] = loadsStarted
        replace(with: payments.filter { $0.id != id })
    }

    private func show(_ page: ReviewPage, from number: Int) {
        // Handled after this reload started: its answer is out of date.
        replace(with: page.payments.filter { handled[$0.id, default: 0] < number })
        categories = page.categories
        let names = Set(categories.map(\.name))
        for (id, draft) in drafts {
            if let category = draft.category, !names.contains(category) { drafts[id]?.category = nil }
        }
        hasLoaded = true
        if notice == .unreachable { notice = nil }
    }

    private func replace(with new: [Payment]) {
        if !payments.isEmpty, payments.map(\.id) != new.map(\.id) { movedAt = .now }
        payments = new
        let ids = Set(new.map(\.id))
        drafts = drafts.filter { ids.contains($0.key) }
        cardNotices = cardNotices.filter { ids.contains($0.key) }
    }

    private func fail(_ error: any Error, _ token: String) {
        if error as? APIError == .signedOut {
            session.expire(token)
        } else {
            notice = .unreachable
        }
    }
}
