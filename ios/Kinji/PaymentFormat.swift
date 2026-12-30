import Foundation

// How a payment reads, and what its card offers. The same rules as the web app
// (web/src/lib/review-card.ts and transaction-display.ts), plus naming the merchant.

/// What was changed on a card and not saved yet.
struct Draft: Equatable {
    var category: String?
    var merchant: String?
    var remember = false
}

enum BlockReason { case noCategory, noAmount }

enum MainAction: Equatable {
    case approve
    case save(label: String)
    case blocked(reason: BlockReason)
}

/// The cleaned-up name, else the bank's. nil when neither is known.
func merchantName(_ payment: Payment) -> String? {
    [payment.merchant, payment.merchantRaw].lazy.compactMap { $0.map(trimmed) }.first { !$0.isEmpty }
}

func displayName(_ payment: Payment) -> String { merchantName(payment) ?? "Unknown merchant" }

/// nil when it is the category the payment already has.
func changedCategory(_ payment: Payment, _ draft: Draft) -> String? {
    draft.category == payment.category ? nil : draft.category
}

/// nil when the name is empty or the one the payment already has.
func changedMerchant(_ payment: Payment, _ draft: Draft) -> String? {
    guard let name = draft.merchant.map(trimmed), !name.isEmpty, name != merchantName(payment)
    else { return nil }
    return name
}

func mainAction(_ payment: Payment, _ draft: Draft) -> MainAction {
    // Enrich stores 0 when it couldn't read the amount.
    if payment.amountCents == 0 { return .blocked(reason: .noAmount) }
    if let category = changedCategory(payment, draft) { return .save(label: "Save as \(category)") }
    if payment.category == nil { return .blocked(reason: .noCategory) }
    return changedMerchant(payment, draft) == nil ? .approve : .save(label: "Save")
}

/// The text beside the "remember" switch. nil when there is no switch.
func rememberLabel(_ payment: Payment, _ draft: Draft) -> String? {
    guard payment.canRemember, let raw = payment.merchantRaw, case .save = mainAction(payment, draft)
    else { return nil }
    let what = changedMerchant(payment, draft) == nil ? "category" : "name and category"
    return "Use this \(what) for future payments from \(trimmed(raw))"
}

func suggestion(_ payment: Payment) -> String? {
    guard let category = payment.category else { return nil }
    guard let confidence = payment.confidence else { return "Suggested: \(category)" }
    return "Suggested: \(category) (\(Int((confidence * 100).rounded()))%)"
}

/// "$12.50", "+$18.00" for money in, "USD 12.30".
func signedAmount(_ payment: Payment) -> String {
    let cents = payment.amountCents.magnitude
    var dollars = String(cents / 100)
    var at = dollars.count - 3
    while at > 0 {
        dollars.insert(",", at: dollars.index(dollars.startIndex, offsetBy: at))
        at -= 3
    }
    let rest = String(cents % 100)
    let sign = (payment.direction == .inflow ? "+" : "") + (payment.amountCents < 0 ? "-" : "")
    let currency = payment.currency == "SGD" ? "$" : "\(payment.currency) "
    return "\(sign)\(currency)\(dollars).\(rest.count == 1 ? "0" : "")\(rest)"
}

/// "Sat 12 Dec, 08:41", in Singapore time.
func paymentDate(_ date: Date) -> String { singaporeTime.string(from: date) }

private let singaporeTime: DateFormatter = {
    let formatter = DateFormatter()
    formatter.locale = Locale(identifier: "en_US_POSIX")
    formatter.timeZone = TimeZone(identifier: "Asia/Singapore")
    formatter.dateFormat = "EEE d MMM, HH:mm"
    return formatter
}()

private func trimmed(_ text: String) -> String {
    text.trimmingCharacters(in: .whitespacesAndNewlines)
}
