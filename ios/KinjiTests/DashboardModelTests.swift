import Foundation
import Testing

@testable import Kinji

func dashboardPage(
    _ month: String = "2026-12", isCurrent: Bool = true, months: [String] = ["2026-12", "2026-10"],
    amount: String = "$59.00", days: [String] = ["2026-12-19", "2026-12-20"], emptyDays: [String] = []
) -> DashboardPage {
    DashboardPage(
        month: Month(month)!, months: months.map { Month($0)! }, isCurrent: isCurrent,
        headline: .init(before: "You spent ", amount: amount, after: "."), comparison: "", comparedWith: "",
        uncategorized: .init(count: 0, allInReview: true), figures: [], categories: [],
        week: .init(
            title: "This week", range: "", total: "",
            days: (days + emptyDays).map {
                .init(
                    day: $0, weekday: "Sat", cents: 1, amount: "$0", label: "",
                    payments: days.contains($0)
                        ? [.init(time: "08:41", name: "Koufu", amount: "$1.00", inflow: false, needsReview: false)] : [])
            }),
        trend: [], changes: [], otherCurrencies: [])
}

@MainActor struct DashboardModelTests {
    func start() async -> (DashboardModel, FakeAPI, Session) {
        let api = FakeAPI([])
        api.dashboard = .success(dashboardPage())
        let session = Session(api: api, store: MemoryTokenStore("t"))
        let model = DashboardModel(session: session)
        await model.load()
        return (model, api, session)
    }

    @Test func startsAtTheServersMonth() async {
        let (model, api, _) = await start()
        #expect(api.sent == ["dashboard -"])
        #expect(model.month == Month("2026-12"))
        #expect(model.page?.headline.amount == "$59.00")
        #expect(!model.isLoading)
    }

    @Test func onlyMonthsBetweenTheFirstAndLast() async throws {
        let (model, api, _) = await start()
        #expect(model.canShow(try #require(Month("2026-11"))))
        #expect(!model.canShow(try #require(Month("2027-01"))))
        #expect(!model.canShow(try #require(Month("2026-09"))))
        await model.show(try #require(Month("2026-09")))
        #expect(api.sent.count == 1)
        api.dashboard = .success(dashboardPage("2026-10", isCurrent: false))
        await model.show(try #require(Month("2026-10")))
        #expect(api.sent.last == "dashboard 2026-10")
        #expect(model.month == Month("2026-10"))
    }

    // Left open on 31 December and opened again on 1 January.
    @Test func theCurrentMonthMovesOn() async throws {
        let (model, api, _) = await start()
        api.dashboard = .success(dashboardPage("2027-01"))
        await model.load()
        #expect(api.sent == ["dashboard -", "dashboard -"])
        #expect(model.month == Month("2027-01"))
        api.dashboard = .success(dashboardPage("2026-12", isCurrent: false))
        await model.show(try #require(Month("2026-12")))
        await model.load()
        #expect(api.sent.last == "dashboard 2026-12", "chosen, so it stays")
    }

    @Test func aFailedMonthNeverShowsTheOldNumbers() async throws {
        let (model, api, _) = await start()
        api.dashboard = .failure(.unreachable)
        await model.load()
        #expect(model.page != nil, "a reload keeps them")
        #expect(model.notice == .unreachable)
        await model.show(try #require(Month("2026-11")))
        #expect(model.month == Month("2026-11"))
        #expect(model.page == nil)
        #expect(model.notice == .unreachable)
        #expect(model.canShow(try #require(Month("2026-12"))), "the way back still works")
        api.dashboard = .success(dashboardPage("2026-11", isCurrent: false))
        await model.load()
        #expect(api.sent.last == "dashboard 2026-11")
        #expect(model.page != nil)
        #expect(model.notice == nil)
    }

    @Test func aSlowAnswerForAnotherMonthIsIgnored() async throws {
        let (model, api, _) = await start()
        let gate = Gate()
        api.beforeReview = { await gate.wait() }
        api.dashboard = .success(dashboardPage("2026-11", isCurrent: false, amount: "$1.00"))
        let slow = Task { await model.show(Month("2026-11")!) }
        await gate.reached()
        #expect(model.page == nil)
        #expect(model.isLoading)
        api.beforeReview = nil
        api.dashboard = .success(dashboardPage("2026-10", isCurrent: false, amount: "$2.00"))
        await model.show(try #require(Month("2026-10")))
        gate.open()
        await slow.value
        #expect(model.month == Month("2026-10"))
        #expect(model.page?.headline.amount == "$2.00")
    }

    @Test func choosingADay() async throws {
        let (model, api, _) = await start()
        model.toggle("2026-12-19")
        #expect(model.day == "2026-12-19")
        await model.load()
        #expect(model.day == "2026-12-19", "a reload keeps it")
        model.toggle("2026-12-20")
        #expect(model.day == "2026-12-20")
        model.toggle("2026-12-20")
        #expect(model.day == nil)
        model.toggle("2026-12-19")
        api.dashboard = .success(dashboardPage(days: ["2026-12-20", "2026-12-21"]))
        await model.load()
        #expect(model.day == nil, "no longer in the week")
        model.toggle("2026-12-20")
        await model.show(try #require(Month("2026-11")))
        #expect(model.day == nil)
    }

    // Its only payment was deleted in Transactions.
    @Test func aDayWithNothingLeftCloses() async {
        let (model, api, _) = await start()
        model.toggle("2026-12-19")
        api.dashboard = .success(dashboardPage(days: ["2026-12-20"], emptyDays: ["2026-12-19"]))
        await model.load()
        #expect(model.day == nil)
    }

    // Away and back, but the way back failed. The next day is 1 January.
    @Test func theCurrentMonthMovesOnAfterAFailedLoad() async throws {
        let (model, api, _) = await start()
        api.dashboard = .success(dashboardPage("2026-11", isCurrent: false))
        await model.show(try #require(Month("2026-11")))
        api.dashboard = .failure(.unreachable)
        await model.show(try #require(Month("2026-12")))
        api.dashboard = .success(dashboardPage("2027-01"))
        await model.load()
        #expect(api.sent.last == "dashboard -")
        #expect(model.month == Month("2027-01"))
    }

    @Test func anotherMonthClearsTheOldError() async throws {
        let (model, api, _) = await start()
        api.dashboard = .failure(.unreachable)
        await model.load()
        let gate = Gate()
        api.beforeReview = { await gate.wait() }
        let next = Task { await model.show(Month("2026-11")!) }
        await gate.reached()
        #expect(model.notice == nil)
        gate.open()
        await next.value
        #expect(model.notice == .unreachable)
    }

    @Test func anExpiredLogin() async {
        let (model, api, session) = await start()
        api.dashboard = .failure(.signedOut)
        await model.load()
        #expect(!session.isSignedIn)
        #expect(model.notice == nil)
    }
}
