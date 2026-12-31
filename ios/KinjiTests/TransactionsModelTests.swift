import Foundation
import Testing

@testable import Kinji

struct MonthTests {
    @Test func reading() {
        #expect(Month("2026-12")?.title == "December 2026")
        #expect(Month("2026-02")?.text == "2026-02")
        for bad in ["", "2026", "2026-13", "2026-00", "x-1"] { #expect(Month(bad) == nil) }
    }
    @Test func moving() throws {
        let december = try #require(Month("2026-12"))
        #expect(december.moved(by: 1).text == "2027-01")
        #expect(december.moved(by: -12).text == "2025-12")
        #expect(december.moved(by: -1) < december)
    }
}

extension TransactionsModel {
    fileprivate func canStep(_ by: Int) -> Bool { month.map { canShow($0.moved(by: by)) } ?? false }
    fileprivate func step(_ by: Int) async { if let month { await show(month.moved(by: by)) } }
}

@MainActor struct TransactionsModelTests {
    func page(_ month: String, _ payments: [Payment], months: [String] = ["2026-12", "2026-10"]) -> TransactionsPage {
        TransactionsPage(
            month: Month(month)!, months: months.map { Month($0)! },
            categories: [Category(name: "Food", type: "expense")], payments: payments)
    }
    final class Clock {
        var now: Date
        init(_ text: String) { now = try! Date(text, strategy: .iso8601) }
    }
    /// The clock starts long after December, so that December isn't the current month.
    func start(
        _ payments: [Payment] = [payment()], clock: Clock = Clock("2027-06-01T00:00:00Z")
    ) async -> (TransactionsModel, FakeAPI, Session) {
        let api = FakeAPI([])
        api.month = .success(page("2026-12", payments))
        let session = Session(api: api, store: MemoryTokenStore("t"))
        let model = TransactionsModel(session: session, pause: .zero, now: { clock.now })
        await model.load()
        return (model, api, session)
    }

    @Test func startsAtTheServersMonthGroupedBySingaporeDay() async {
        let (model, api, _) = await start([
            payment(id: "a", at: "2026-12-12T16:00:00Z"), payment(id: "b", at: "2026-12-12T15:59:00Z"),
            payment(id: "c", at: "2026-12-11T16:00:00Z"),
        ])
        #expect(api.sent == ["month - -"])
        #expect(model.month == Month("2026-12"))
        #expect(model.sections.map(\.title) == ["Sun 13 Dec", "Sat 12 Dec"])
        #expect(model.sections.map { $0.payments.map(\.id) } == [["a"], ["b", "c"]])
    }

    @Test func theArrowsStopAtTheFirstAndLastMonth() async {
        let (model, api, _) = await start()
        #expect(!model.canStep(1))
        await model.step(1)
        #expect(api.sent.count == 1)
        api.month = .success(page("2026-11", [], months: ["2026-12", "2026-11", "2026-10"]))
        await model.step(-1)
        #expect(model.month == Month("2026-11"))
        #expect(model.isEmpty)
        #expect(model.canStep(1))
        api.month = .success(page("2026-10", [payment()]))
        await model.step(-1)
        #expect(!model.canStep(-1))
        #expect(api.sent == ["month - -", "month 2026-11 -", "month 2026-10 -"])
    }

    @Test func theCategoryStaysWhenTheMonthChanges() async {
        let (model, api, _) = await start()
        await model.filter("Food")
        await model.step(-1)
        await model.filter(nil)
        #expect(api.sent.suffix(3) == ["month 2026-12 Food", "month 2026-11 Food", "month 2026-12 -"])
    }

    @Test func aSlowAnswerForAnotherMonthIsIgnored() async {
        let (model, api, _) = await start()
        let gate = Gate()
        api.beforeReview = { await gate.wait() }
        api.month = .success(page("2026-11", [payment(id: "old")]))
        let slow = Task { await model.step(-1) }
        await gate.reached()
        #expect(model.sections.isEmpty, "December's rows are not November's")
        #expect(!model.isEmpty, "not known yet")
        api.beforeReview = nil
        api.month = .success(page("2026-10", [payment(id: "new")]))
        await model.step(-1)
        gate.open()
        await slow.value
        #expect(model.month == Month("2026-10"))
        #expect(model.sections.flatMap(\.payments).map(\.id) == ["new"])
    }

    @Test func aFailedReloadKeepsTheListAndAFailedMonthIsNotEmpty() async {
        let (model, api, _) = await start()
        api.month = .failure(.unreachable)
        await model.load()
        #expect(model.sections.count == 1)
        #expect(model.notice == .unreachable)
        await model.step(-1)
        #expect(!model.isEmpty)
        #expect(model.notice == .unreachable)
        api.month = .success(page("2026-11", []))
        await model.load()
        #expect(model.isEmpty)
        #expect(model.notice == nil)
    }

    @Test func anExpiredLogin() async {
        let (model, api, session) = await start()
        api.month = .failure(.signedOut)
        await model.load()
        #expect(!session.isSignedIn)
        #expect(model.notice == nil)
    }

    @Test func searching() async {
        let (model, api, _) = await start()
        api.found = .success(
            SearchPage(
                payments: [
                    payment(id: "a"), payment(id: "b", at: "2026-12-01T00:00:00Z"),
                    payment(id: "c", at: "2025-12-01T00:00:00Z"),
                ], more: true))
        model.searchText = " k "
        await model.search()
        #expect(model.found == nil)
        model.searchText = " koufu "
        await model.search()
        #expect(api.sent.dropFirst() == ["search koufu"])
        #expect(model.found?.sections.map(\.title) == ["December 2026", "December 2025"])
        #expect(model.found?.more == true)
        model.searchText = ""
        await model.search()
        #expect(model.found == nil)
    }

    @Test func onlyTheLastSearchCounts() async {
        let (model, api, _) = await start()
        let gate = Gate()
        api.beforeReview = { await gate.wait() }
        api.found = .success(SearchPage(payments: [payment(id: "old")], more: false))
        model.searchText = "ko"
        let slow = Task { await model.search() }
        await gate.reached()
        api.beforeReview = nil
        api.found = .success(SearchPage(payments: [payment(id: "new")], more: false))
        model.searchText = "koufu"
        await model.search()
        gate.open()
        await slow.value
        #expect(model.found?.sections.flatMap(\.payments).map(\.id) == ["new"])
    }

    @Test func aFailedSearchIsNotNoMatches() async {
        let (model, _, _) = await start()
        model.searchText = "koufu"
        await model.search()
        #expect(model.found == nil)
        #expect(model.searchNotice == .unreachable)
        #expect(model.notice == nil, "the list is fine")
        model.searchText = "k"
        await model.search()
        #expect(model.searchNotice == nil, "nothing to try again")
    }

    // The list would be blank, with nothing to tap.
    @Test func searchingDoesNotHideThatTheListFailed() async {
        let (model, api, _) = await start()
        api.month = .failure(.unreachable)
        await model.step(-1)
        #expect(model.searchNotice == nil)
        api.found = .success(SearchPage(payments: [], more: false))
        model.searchText = "koufu"
        await model.search()
        model.endSearch()
        #expect(model.notice == .unreachable)
    }

    @Test func aMessageShowsOnBothScreens() async {
        let (model, _, _) = await start()
        model.say("Hello")
        #expect(model.notice == .message("Hello"))
        #expect(model.searchNotice == .message("Hello"))
        model.dismissNotice()
        #expect(model.notice == nil)
    }

    @Test func aChangeReloadsTheListAndTheSearch() async {
        let (model, api, _) = await start()
        api.found = .success(SearchPage(payments: [], more: false))
        model.searchText = "koufu"
        await model.search()
        await model.changed(addedIn: nil)
        #expect(Set(api.sent.suffix(2)) == ["month 2026-12 -", "search koufu"])
        model.endSearch()
        await model.changed(addedIn: Month("2026-10"))
        #expect(api.sent.last == "month 2026-10 -")
        #expect(model.found == nil)
    }

    // Added while a category is shown: without this the new payment could be hidden.
    @Test func addingInAnotherCategoryShowsEverything() async {
        let (model, api, _) = await start()
        await model.filter("Food")
        await model.changed(addedIn: Month("2026-12"))
        #expect(api.sent.last == "month 2026-12 -")
    }

    @Test func openingFromTheDashboard() async {
        let (model, api, _) = await start()
        model.isSearchOpen = true
        model.searchText = "koufu"
        await model.search()
        model.open(Month("2026-10")!, "Food")
        #expect(!model.isSearchOpen)
        #expect(model.searchText.isEmpty)
        #expect(model.searchNotice == nil)
        #expect(model.sections.isEmpty, "not the old month's")
        #expect(!model.isEmpty)
        api.month = .success(page("2026-10", [payment(id: "x")]))
        await model.changed(addedIn: nil)
        #expect(api.sent.last == "month 2026-10 Food")
        #expect(model.sections.count == 1)
    }

    @Test func openingClearsTheOldError() async {
        let (model, api, _) = await start()
        api.month = .failure(.unreachable)
        await model.load()
        model.open(Month("2026-10")!, "Food")
        #expect(model.notice == nil)
    }

    // Left open on 31 December and opened again on 1 January, in Singapore.
    @Test func theCurrentMonthMovesOn() async {
        let clock = Clock("2026-12-31T15:59:00Z")
        let (model, api, _) = await start(clock: clock)
        await model.filter("Food")
        clock.now += 120
        api.month = .success(page("2027-01", [], months: ["2027-01", "2026-12"]))
        await model.changed(addedIn: nil)
        #expect(api.sent.last == "month - Food")
        #expect(model.month == Month("2027-01"))
    }

    @Test func aMonthChosenOnPurposeStays() async {
        let clock = Clock("2026-12-31T15:59:00Z")
        let (model, api, _) = await start(clock: clock)
        api.month = .success(page("2026-11", []))
        await model.step(-1)
        clock.now += 120
        await model.load()
        #expect(api.sent.last == "month 2026-11 -")
        // December is chosen now, not current.
        api.month = .success(page("2026-12", []))
        await model.step(1)
        await model.load()
        #expect(api.sent.suffix(2) == ["month 2026-12 -", "month 2026-12 -"])
    }

    @Test func openingDecemberInJanuaryShowsDecember() async {
        let clock = Clock("2026-12-31T15:59:00Z")
        let (model, api, _) = await start(clock: clock)
        clock.now += 120
        model.open(Month("2026-12")!, "Food")
        await model.load()
        #expect(api.sent.last == "month 2026-12 Food")
    }

    // Back to December before midnight, but that load failed.
    @Test func theCurrentMonthMovesOnAfterAFailedLoad() async {
        let clock = Clock("2026-12-31T15:59:00Z")
        let (model, api, _) = await start(clock: clock)
        api.month = .success(page("2026-11", []))
        await model.step(-1)
        api.month = .failure(.unreachable)
        await model.step(1)
        clock.now += 120
        await model.load()
        #expect(api.sent.last == "month - -")
    }

    // The first load on 1 January failed.
    @Test func tryingAgainInTheNewMonthMovesOn() async {
        let clock = Clock("2026-12-31T15:59:00Z")
        let (model, api, _) = await start(clock: clock)
        clock.now += 120
        api.month = .failure(.unreachable)
        await model.load()
        await model.load()
        #expect(api.sent.last == "month - -")
    }

    // An answer still on its way is for the month before.
    @Test func openingIgnoresAnAnswerOnItsWay() async {
        let (model, api, _) = await start()
        let gate = Gate()
        api.beforeReview = { await gate.wait() }
        let slow = Task { await model.load() }
        await gate.reached()
        model.open(Month("2026-10")!, "Food")
        gate.open()
        await slow.value
        #expect(model.month == Month("2026-10"))
        #expect(model.sections.isEmpty)
    }
}
