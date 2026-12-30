import Foundation
import Testing

@testable import Kinji

func payment(
    id: String = "p1", version: String = "v1", merchant: String? = "Toast Box",
    raw: String? = "TOAST BOX SG", cents: Int = 1250, currency: String = "SGD",
    direction: Direction = .outflow, category: String? = "Food", confidence: Double? = 0.62,
    canRemember: Bool = true, at: String = "2026-12-12T00:41:00Z", status: String? = nil
) -> Payment {
    Payment(
        id: id, version: version, occurredAt: try! Date(at, strategy: .iso8601),
        merchant: merchant, merchantRaw: raw, amountCents: cents, currency: currency,
        direction: direction, category: category, card: nil, notes: nil, confidence: confidence,
        canRemember: canRemember, status: status)
}

struct PaymentFormatTests {
    @Test(arguments: [
        (1250, "SGD", Direction.outflow, "$12.50"), (1800, "SGD", .inflow, "+$18.00"),
        (1230, "USD", .outflow, "USD 12.30"), (5, "SGD", .outflow, "$0.05"),
        (123_456_789, "SGD", .outflow, "$1,234,567.89"), (100_000, "SGD", .outflow, "$1,000.00"),
        (0, "SGD", .outflow, "$0.00"), (-1230, "SGD", .outflow, "-$12.30"),
        (1230, "XYZ", .unknown, "XYZ 12.30"),
    ])
    func amounts(cents: Int, currency: String, direction: Direction, text: String) {
        #expect(signedAmount(payment(cents: cents, currency: currency, direction: direction)) == text)
    }

    @Test func datesAreInSingaporeTimeWhereverThePhoneIs() throws {
        let phone = NSTimeZone.default
        defer { NSTimeZone.default = phone }
        for zone in ["America/Los_Angeles", "Asia/Tokyo"] {
            NSTimeZone.default = try #require(TimeZone(identifier: zone))
            #expect(paymentDate(try Date("2026-12-12T00:41:00Z", strategy: .iso8601)) == "Sat 12 Dec, 08:41")
            #expect(paymentDate(try Date("2026-12-12T15:59:59Z", strategy: .iso8601)) == "Sat 12 Dec, 23:59")
            #expect(paymentDate(try Date("2026-12-12T16:00:00Z", strategy: .iso8601)) == "Sun 13 Dec, 00:00")
        }
    }

    @Test func names() {
        #expect(merchantName(payment()) == "Toast Box")
        #expect(merchantName(payment(merchant: "  ")) == "TOAST BOX SG")
        #expect(merchantName(payment(merchant: nil, raw: " ")) == nil)
    }

    @Test func suggestions() {
        #expect(suggestion(payment()) == "Suggested: Food (62%)")
        #expect(suggestion(payment(confidence: nil)) == "Suggested: Food")
        #expect(suggestion(payment(category: nil)) == nil)
    }

    @Test func mainActions() {
        let p = payment()
        #expect(mainAction(p, Draft()) == .approve)
        #expect(mainAction(p, Draft(category: "Food")) == .approve)
        #expect(mainAction(p, Draft(category: "Travel")) == .save(label: "Save as Travel"))
        #expect(mainAction(p, Draft(category: "Travel", merchant: "TB")) == .save(label: "Save as Travel"))
        #expect(mainAction(p, Draft(merchant: "TB")) == .save(label: "Save"))
        for same in ["", "   ", "Toast Box", " Toast Box "] {
            #expect(mainAction(p, Draft(merchant: same)) == .approve)
        }
    }

    @Test func aPaymentThatIsNotReadyIsBlocked() {
        let empty = payment(category: nil)
        #expect(mainAction(empty, Draft()) == .blocked(reason: .noCategory))
        #expect(mainAction(empty, Draft(merchant: "TB")) == .blocked(reason: .noCategory))
        #expect(mainAction(empty, Draft(category: "Food")) == .save(label: "Save as Food"))
        let free = payment(cents: 0)
        for draft in [Draft(), Draft(category: "Travel"), Draft(merchant: "TB")] {
            #expect(mainAction(free, draft) == .blocked(reason: .noAmount))
            #expect(rememberLabel(free, draft) == nil)
        }
    }

    @Test func rememberLabels() {
        let p = payment()
        #expect(rememberLabel(p, Draft()) == nil)
        #expect(
            rememberLabel(p, Draft(category: "Travel"))
                == "Use this category for future payments from TOAST BOX SG")
        for draft in [Draft(merchant: "TB"), Draft(category: "Travel", merchant: "TB")] {
            #expect(
                rememberLabel(p, draft)
                    == "Use this name and category for future payments from TOAST BOX SG")
        }
        #expect(rememberLabel(payment(canRemember: false), Draft(category: "Travel")) == nil)
        #expect(rememberLabel(payment(category: nil), Draft(merchant: "TB")) == nil)
    }
}
