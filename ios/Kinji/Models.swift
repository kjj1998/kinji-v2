import Foundation

// What the API sends and accepts (web/src/server/api.ts).

/// A value this version of the app doesn't know becomes `unknown`, so a newer server can't break it.
enum Direction: String, Decodable, Sendable {
    case inflow, outflow, unknown

    init(from decoder: any Decoder) throws {
        let text = try decoder.singleValueContainer().decode(String.self)
        self = Direction(rawValue: text) ?? .unknown
    }
}

struct Payment: Decodable, Identifiable, Equatable, Sendable {
    let id: String
    /// Goes back to the server exactly as it came.
    let version: String
    let occurredAt: Date
    let merchant: String?
    /// The name as the bank sent it.
    let merchantRaw: String?
    let amountCents: Int
    let currency: String
    let direction: Direction
    let category: String?
    let card: String?
    let notes: String?
    /// The model's confidence in the category, from 0 to 1. Only on the review list.
    let confidence: Double?
    let canRemember: Bool
    /// Only on the transactions list.
    let status: String?
    var needsReview: Bool { status == "needs_review" }
}

struct Category: Decodable, Identifiable, Equatable, Sendable {
    let name: String
    let type: String
    var id: String { name }
}

struct ReviewPage: Decodable, Equatable, Sendable {
    let payments: [Payment]
    let categories: [Category]
}

struct Change: Encodable, Equatable, Sendable {
    var version: String
    var category: String
    /// nil when the name didn't change. It is then left out of the request.
    var merchant: String?
    var remember: Bool
}

enum SaveResult: String, Decodable, Sendable {
    case saved, uncategorized, reviewed, changed, gone, invalid
    /// An answer from a newer server. Never treat it as saved.
    case unknown

    init(from decoder: any Decoder) throws {
        let text = try decoder.singleValueContainer().decode(String.self)
        self = SaveResult(rawValue: text) ?? .unknown
    }
}

// The dashboard. The server writes every sentence and amount; `cents` is only for the size of a bar.

struct DashboardPage: Decodable, Equatable, Sendable {
    struct Headline: Decodable, Equatable, Sendable {
        let before: String
        let amount: String?
        let after: String
    }
    struct Uncategorized: Decodable, Equatable, Sendable {
        let count: Int
        let allInReview: Bool
    }
    struct Badge: Decodable, Equatable, Sendable {
        let text: String
        /// "good", "bad" or "same"
        let tone: String
    }
    struct Figure: Decodable, Equatable, Sendable {
        let label: String
        let value: String
        let badge: Badge?
    }
    struct Spending: Decodable, Equatable, Sendable {
        let name: String
        let cents: Int
        let amount: String
    }
    struct Week: Decodable, Equatable, Sendable {
        let title: String
        let range: String
        let total: String
        let days: [Day]
    }
    struct Day: Decodable, Equatable, Sendable {
        let day: String
        let weekday: String
        let cents: Int
        let amount: String
        let label: String
        let payments: [DayPayment]
    }
    struct DayPayment: Decodable, Equatable, Sendable {
        let time: String
        let name: String
        let amount: String
        let inflow: Bool
        let needsReview: Bool
    }
    struct MonthTotal: Decodable, Equatable, Sendable {
        let month: Month
        let cents: Int
        let amount: String
    }
    struct Change: Decodable, Equatable, Sendable {
        let name: String
        let note: String
        let amount: String
        /// "good", "bad" or nil
        let tone: String?
    }
    struct Currency: Decodable, Equatable, Sendable {
        let currency: String
        let note: String
        let amount: String
    }

    let month: Month
    let months: [Month]
    let isCurrent: Bool
    let headline: Headline
    let comparison: String
    let comparedWith: String
    let uncategorized: Uncategorized
    let figures: [Figure]
    let categories: [Spending]
    let week: Week?
    let trend: [MonthTotal]
    let changes: [Change]
    let otherCurrencies: [Currency]
}

// Transactions

struct TransactionsPage: Decodable, Equatable, Sendable {
    let month: Month
    /// The months with payments, and always the current one.
    let months: [Month]
    let categories: [Category]
    let payments: [Payment]
}

struct SearchPage: Decodable, Equatable, Sendable {
    let payments: [Payment]
    /// There are older matches that aren't here.
    let more: Bool
}

/// The add and edit form, as text. The server checks it (web/src/lib/transaction-form.ts).
struct TransactionForm: Encodable, Equatable, Sendable {
    var merchant: String
    var category: String
    var amount: String
    var direction: String
    /// Singapore time, such as "2026-12-30T14:41".
    var occurredAt: String
    var notes: String
}

enum FormResult: String, Decodable, Sendable {
    case saved, deleted, changed, gone, invalid
    /// An answer from a newer server. Never treat it as saved.
    case unknown

    init(from decoder: any Decoder) throws {
        let text = try decoder.singleValueContainer().decode(String.self)
        self = FormResult(rawValue: text) ?? .unknown
    }
}

struct FormAnswer: Decodable, Equatable, Sendable {
    let result: FormResult
    /// Messages by field name, when `result` is `invalid`.
    var errors: [String: String]?
}

/// A calendar month in Singapore.
struct Month: Hashable, Comparable, Decodable, Sendable {
    // Counted from year 0, so moving is adding.
    private let index: Int

    private init(index: Int) { self.index = index }

    /// "2026-12"
    init?(_ text: String) {
        let parts = text.split(separator: "-").map { Int($0) }
        guard parts.count == 2, let year = parts[0], let month = parts[1], 1...12 ~= month, year > 0
        else { return nil }
        index = year * 12 + month - 1
    }

    init(from decoder: any Decoder) throws {
        let container = try decoder.singleValueContainer()
        guard let month = Month(try container.decode(String.self)) else {
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "not a month")
        }
        self = month
    }

    var text: String { String(format: "%04d-%02d", index / 12, index % 12 + 1) }
    var name: String { Self.names[index % 12] }
    var title: String { "\(name) \(index / 12)" }
    func moved(by months: Int) -> Month { Month(index: index + months) }
    /// Whether it lies between the first and last of `months`, or this side of `shown`.
    func isReachable(from shown: Month?, in months: [Month]) -> Bool {
        let all = months + [shown].compactMap { $0 }
        guard !months.isEmpty, let first = all.min(), let last = all.max() else { return false }
        return first...last ~= self
    }
    static func < (a: Month, b: Month) -> Bool { a.index < b.index }

    private static let names = [
        "January", "February", "March", "April", "May", "June", "July", "August", "September",
        "October", "November", "December",
    ]
}
