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
    /// The model's confidence in the category, from 0 to 1.
    let confidence: Double?
    let canRemember: Bool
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
