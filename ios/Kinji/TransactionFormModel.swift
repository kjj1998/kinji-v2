import Foundation
import Observation

/// One add or edit form, from opening to closing.
@MainActor @Observable final class TransactionFormModel: Identifiable {
    enum Outcome: Equatable {
        /// `addedIn`: the month of a new payment.
        case saved(addedIn: Month?)
        case deleted
        /// Deleted somewhere else.
        case gone
    }
    enum Pending { case save, delete }

    var form: TransactionForm {
        didSet {
            for (name, field) in Self.fields where form[keyPath: field] != oldValue[keyPath: field] {
                errors[name] = nil
            }
            if rememberLabel == nil { remember = false }
        }
    }
    var remember = false
    /// Messages by field name.
    private(set) var errors: [String: String] = [:]
    private(set) var notice: String?
    private(set) var pending: Pending?
    /// Set once, when the form is finished with.
    private(set) var outcome: Outcome?
    /// The list may be out of date, even if the form is closed without saving.
    private(set) var mayHaveSaved = false

    let categories: [Category]
    /// Made once per form, so sending it again can't add a second payment.
    let newID = UUID().uuidString.lowercased()
    /// nil while adding.
    private(set) var payment: Payment?
    private var initial: TransactionForm
    /// A request got no answer, so it may have been carried out.
    private(set) var isUnsure = false
    // The server answered this request: nothing was changed.
    private var wasRefused = false
    private let session: Session

    init(session: Session, editing payment: Payment, draft: Draft = Draft(), categories: [Category]) {
        self.session = session
        self.payment = payment
        self.categories = categories
        let stored = Self.form(payment)
        initial = stored
        form = stored
        // Property observers don't run in an initialiser, so `remember` stays as given.
        if let name = changedMerchant(payment, draft) { form.merchant = name }
        if let category = changedCategory(payment, draft) { form.category = category }
        remember = draft.remember && rememberLabel != nil
    }

    init(session: Session, addingAt now: Date, categories: [Category]) {
        self.session = session
        self.categories = categories
        let empty = TransactionForm(
            merchant: "", category: "", amount: "", direction: Direction.outflow.rawValue,
            occurredAt: formTime(now), notes: "")
        initial = empty
        form = empty
    }

    var isChanged: Bool { form != initial }
    var canDelete: Bool { payment != nil }
    /// The picker's date. The form keeps it as Singapore time.
    var date: Date {
        get { Kinji.date(fromForm: form.occurredAt) ?? .now }
        set { form.occurredAt = formTime(newValue) }
    }

    /// The text beside the "remember" switch. nil when there is no switch. The web app's rule.
    var rememberLabel: String? {
        guard let payment, payment.canRemember, let raw = payment.merchantRaw, !form.category.isEmpty
        else { return nil }
        let newName = trimmed(form.merchant) != trimmed(payment.merchant ?? "")
        guard newName || form.category != payment.category else { return nil }
        return "Use this \(newName ? "name and category" : "category") for future payments from \(trimmed(raw))"
    }

    func save() async {
        let failure =
            payment == nil
            ? "Couldn’t confirm that this saved. Try again: it won’t be added twice."
            : "Couldn’t save this. Check your connection, then try again."
        await send(.save, failure) { [self] token in
            var form = form
            form.amount = amountText(form.amount, decimalSeparator: Locale.current.decimalSeparator ?? ".")
            let answer =
                if let payment {
                    try await session.api.saveTransaction(
                        token: token, id: payment.id, version: payment.version, form: form,
                        remember: remember && rememberLabel != nil)
                } else {
                    try await session.api.add(token: token, id: newID, form: form, currency: nil)
                }
            switch answer.result {
            case .saved:
                outcome = .saved(addedIn: payment == nil ? Month(String(form.occurredAt.prefix(7))) : nil)
            case .invalid:
                errors = answer.errors ?? [:]
                if errors.isEmpty { notice = "Not saved." }
            case .gone: outcome = .gone
            case .changed: try await showLatest(token)
            case .deleted, .unknown: notice = "Not saved."
            }
        }
    }

    func delete() async {
        guard let payment else { return }
        await send(.delete, "Couldn’t delete this. Check your connection, then try again.") { [self] token in
            switch try await session.api.delete(token: token, id: payment.id, version: payment.version) {
            // "gone": deleted somewhere else first, which is what was asked for.
            case .deleted, .gone: outcome = .deleted
            case .changed: try await showLatest(token)
            case .saved, .invalid, .unknown: notice = "Not deleted."
            }
        }
    }

    /// One request at a time, and none once the form is finished with.
    private func send(_ action: Pending, _ failure: String, _ work: (String) async throws -> Void) async {
        guard pending == nil, outcome == nil, let token = session.token else { return }
        pending = action
        wasRefused = false
        notice = nil
        errors = [:]
        do {
            try await work(token)
        } catch {
            if error as? APIError == .signedOut {
                session.expire(token)
            } else {
                if !wasRefused { isUnsure = true }
                mayHaveSaved = true
                notice = failure
            }
        }
        pending = nil
    }

    private func showLatest(_ token: String) async throws {
        wasRefused = true
        mayHaveSaved = true
        guard let latest = try await session.api.transaction(token: token, id: payment?.id ?? newID) else {
            outcome = .gone
            return
        }
        payment = latest
        initial = Self.form(latest)
        form = initial
        notice =
            isUnsure
            ? "Your last try may have gone through. Here’s the latest version."
            : "This changed somewhere else. Here’s the latest version."
        isUnsure = false
    }

    private static func form(_ payment: Payment) -> TransactionForm {
        TransactionForm(
            merchant: payment.merchant ?? "", category: payment.category ?? "",
            // Enrich stores 0 when it couldn't read the amount.
            amount: payment.amountCents == 0 ? "" : plainAmount(payment.amountCents),
            direction: payment.direction.rawValue, occurredAt: formTime(payment.occurredAt),
            notes: payment.notes ?? "")
    }

    private static let fields: [(String, KeyPath<TransactionForm, String> & Sendable)] = [
        ("merchant", \.merchant), ("category", \.category), ("amount", \.amount),
        ("direction", \.direction), ("occurredAt", \.occurredAt), ("notes", \.notes),
    ]
}
