import Foundation
import Testing

@testable import Kinji

struct APIClientTests {
    @Test func signInSendsThePasswordAndReturnsTheToken() async throws {
        let server = StubServer(.http(200, "{}", headers: ["set-auth-token": "abc.def"]))
        let token = try await server.client.signIn(username: "sam", password: "pass word")
        #expect(token == "abc.def")
        let request = try #require(server.seen.first)
        #expect(request.method == "POST")
        #expect(request.path == "/api/auth/sign-in/username")
        #expect(request.json["username"] as? String == "sam")
        #expect(request.json["password"] as? String == "pass word")
        #expect(request.headers["Content-Type"] == "application/json")
        #expect(request.headers["Authorization"] == nil)
    }

    @Test(arguments: [
        (400, APIError.badLogin), (401, .badLogin), (422, .badLogin), (429, .tooManyAttempts),
        (403, .unreachable), (503, .unreachable),
    ])
    func signInErrors(status: Int, expected: APIError) async {
        let server = StubServer(.http(status, #"{"message":"no"}"#))
        await #expect(throws: expected) {
            try await server.client.signIn(username: "sam", password: "x")
        }
    }

    @Test func aLoginWithoutATokenIsNotALogin() async {
        let server = StubServer(.http(200, "{}"))
        await #expect(throws: APIError.unreachable) {
            try await server.client.signIn(username: "sam", password: "x")
        }
    }

    @Test func reviewSendsOnlyTheTokenAndReadsThePayments() async throws {
        let server = StubServer(.http(200, reviewJSON))
        let page = try await server.client.review(token: "abc.def")
        let request = try #require(server.seen.first)
        #expect(request.method == "GET")
        #expect(request.path == "/api/v1/review")
        #expect(request.headers["Authorization"] == "Bearer abc.def")
        #expect(request.headers["Cookie"] == nil)

        #expect(page.payments.count == 2)
        let first = page.payments[0]
        #expect(first.version == "2026-12-12 00:41:00.123456+00")
        #expect(first.occurredAt == Date(timeIntervalSince1970: 1_797_036_060))
        #expect(first.merchantRaw == "TOAST BOX SG")
        #expect(first.amountCents == 1250)
        #expect(first.direction == .outflow)
        #expect(first.canRemember)
        let second = page.payments[1]
        #expect(second.merchant == nil)
        #expect(second.category == nil)
        #expect(second.direction == .unknown)
        #expect(second.occurredAt.timeIntervalSince(first.occurredAt) == 0.5)
        #expect(page.categories.map(\.name) == ["Food", "Travel"])
    }

    @Test func chatSendsTheTurnsBackAsTheyCame() async throws {
        let turn = #"{"at":"2026-12-20T04:00:00Z","question":"q","reply":"","searches":[{"tool":"t","args":{"limit":5,"x":0.5,"y":null,"z":[true]}}]}"#
        let server = StubServer(.http(200, """
            {"text":null,"new_field":1,"cards":[{"title":"Food","totals":[{"amount":"$2.00","note":"1 transaction"}],
             "sections":[{"title":null,"rows":[{"id":"p1","name":"Koufu","note":null,"amount":"$2.00","tone":"in","share":0.5}]}],"footer":null}],
             "payments":[{"merchant":"Dinner","amount":"42.50","amountText":"$42.50","currency":"SGD","direction":"outflow",
              "occurredAt":"2026-12-19T04:00:00Z","dateText":"Sat 19 Dec","category":null,"notes":null,"similar":[{"text":"Soup"}],"replaces":null}],
             "turn":\(turn)}
            """))
        let answer = try await server.client.ask(token: "abc", text: "how much?", history: [])
        #expect(answer.text == nil)
        #expect(answer.cards[0].sections[0].rows[0].id == "p1")
        #expect(answer.payments[0].similar.map(\.text) == ["Soup"])

        _ = try await server.client.ask(token: "abc", text: "and?", history: [try #require(answer.turn)])
        let request = try #require(server.seen.last)
        #expect(request.method == "POST")
        #expect(request.path == "/api/v1/chat")
        #expect(request.headers["Authorization"] == "Bearer abc")
        let sent = try #require(JSONSerialization.jsonObject(with: request.body) as? NSDictionary)
        let want = try JSONSerialization.jsonObject(with: Data(#"{"text":"and?","history":[\#(turn)]}"#.utf8))
        #expect(sent == want as? NSDictionary)
        // Go refuses 5.0 where it wants a whole number.
        #expect(String(decoding: request.body, as: UTF8.self).contains(#""limit":5}"#) || String(decoding: request.body, as: UTF8.self).contains(#""limit":5,"#))
    }

    @Test func categoriesAndCurrency() async throws {
        let server = StubServer(
            .http(200, #"{"categories":[{"name":"Food","type":"expense"}]}"#), .http(200, #"{"result":"saved"}"#))
        #expect(try await server.client.categories(token: "t").map(\.name) == ["Food"])
        let form = TransactionForm(merchant: "", category: "", amount: "", direction: "", occurredAt: "", notes: "")
        _ = try await server.client.add(token: "t", id: "1", form: form, currency: "MYR")
        _ = try await server.client.add(token: "t", id: "1", form: form, currency: nil)
        #expect(server.seen[0].path == "/api/v1/categories")
        #expect(server.seen[1].json["currency"] as? String == "MYR")
        #expect(server.seen[2].json.keys.contains("currency") == false)
    }

    @Test func aCookieFromTheServerIsNeverSentBack() async throws {
        let server = StubServer(
            .http(200, "{}", headers: ["set-auth-token": "abc", "Set-Cookie": "s=1; Path=/"]),
            .http(200, reviewJSON))
        let client = server.client
        _ = try await client.signIn(username: "sam", password: "x")
        _ = try await client.review(token: "abc")
        #expect(server.seen.count == 2)
        #expect(server.seen[1].headers["Cookie"] == nil)
        let configuration = APIClient.privateConfiguration
        #expect(configuration.httpCookieStorage == nil)
        #expect(configuration.urlCache == nil)
    }

    @Test func approveSendsTheVersionAsItCame() async throws {
        let server = StubServer(.http(200, #"{"result":"saved"}"#))
        let result = try await server.client.approve(
            token: "t", id: "p1", version: "2026-12-12 00:41:00.123456+00")
        #expect(result == .saved)
        let request = try #require(server.seen.first)
        #expect(request.method == "POST")
        #expect(request.path == "/api/v1/review/p1/approve")
        #expect(request.json.count == 1)
        #expect(request.json["version"] as? String == "2026-12-12 00:41:00.123456+00")
        #expect(request.headers["Authorization"] == "Bearer t")
    }

    @Test func saveSendsTheChange() async throws {
        let server = StubServer(.http(200, #"{"result":"reviewed"}"#))
        let change = Change(version: "v", category: "Travel", merchant: "COS", remember: true)
        #expect(try await server.client.save(token: "t", id: "p1", change: change) == .reviewed)
        let request = try #require(server.seen.first)
        #expect(request.path == "/api/v1/review/p1/save")
        #expect(request.json["category"] as? String == "Travel")
        #expect(request.json["merchant"] as? String == "COS")
        #expect(request.json["remember"] as? Bool == true)
    }

    @Test func saveLeavesOutAnUnchangedName() async throws {
        let server = StubServer(.http(200, #"{"result":"saved"}"#))
        let change = Change(version: "v", category: "Travel", merchant: nil, remember: false)
        _ = try await server.client.save(token: "t", id: "p1", change: change)
        #expect(try #require(server.seen.first).json.keys.sorted() == ["category", "remember", "version"])
    }

    @Test func aResultFromANewerServerIsUnknown() async throws {
        let server = StubServer(.http(200, #"{"result":"archived"}"#))
        #expect(try await server.client.approve(token: "t", id: "p1", version: "v") == .unknown)
    }

    @Test(arguments: [
        (StubServer.Answer.http(401, #"{"error":"signed_out"}"#), APIError.signedOut),
        (.http(400, #"{"error":"bad_request"}"#), .unreachable),
        (.http(503, #"{"error":"unavailable"}"#), .unreachable),
        (.http(200, "<html>"), .unreachable),
        (.http(200, "{}"), .unreachable),
        (.offline, .unreachable),
    ])
    func requestErrors(answer: StubServer.Answer, expected: APIError) async {
        let client = StubServer(answer).client
        await #expect(throws: expected) { try await client.review(token: "t") }
        await #expect(throws: expected) {
            try await client.approve(token: "t", id: "p1", version: "v")
        }
    }

    @Test func signOutSendsTheToken() async throws {
        let server = StubServer(.http(200, #"{"success":true}"#))
        try await server.client.signOut(token: "abc")
        let request = try #require(server.seen.first)
        #expect(request.path == "/api/auth/sign-out")
        #expect(request.headers["Authorization"] == "Bearer abc")
        #expect(String(decoding: request.body, as: UTF8.self) == "{}")
    }
}

private let reviewJSON = #"""
    {"payments":[
     {"id":"p1","version":"2026-12-12 00:41:00.123456+00","occurredAt":"2026-12-12T00:41:00Z",
      "merchant":"Toast Box","merchantRaw":"TOAST BOX SG","amountCents":1250,"currency":"SGD",
      "direction":"outflow","category":"Food","card":"1234","notes":"low confidence",
      "confidence":0.62,"canRemember":true},
     {"id":"p2","version":"v2","occurredAt":"2026-12-12T00:41:00.500Z","merchant":null,
      "merchantRaw":null,"amountCents":0,"currency":"SGD","direction":"sideways","category":null,
      "card":null,"notes":null,"confidence":null,"canRemember":false,"addedLater":1}],
     "categories":[{"name":"Food","type":"expense"},{"name":"Travel","type":"brand new"}]}
    """#

struct TransactionsAPITests {
    private let form = TransactionForm(
        merchant: "COS", category: "Shopping", amount: "59", direction: "outflow",
        occurredAt: "2026-12-12T08:41", notes: "")
    private let payment = #"""
        {"id":"p1","version":"v1","occurredAt":"2026-12-12T00:41:00.000Z","merchant":"COS",
         "merchantRaw":null,"amountCents":5900,"currency":"SGD","direction":"outflow",
         "category":"Shopping","card":null,"notes":null,"status":"needs_review","canRemember":false}
        """#

    @Test func aMonth() async throws {
        let server = StubServer(
            .http(200, #"{"month":"2026-12","months":["2026-12","2026-10"],"categories":[],"payments":[\#(payment)]}"#))
        let page = try await server.client.transactions(token: "t", month: "2026-12", category: "Food & Drink")
        #expect(page.month == Month("2026-12"))
        #expect(page.months.count == 2)
        #expect(page.payments.first?.needsReview == true)
        let request = try #require(server.seen.first)
        #expect(request.path == "/api/v1/transactions")
        #expect(request.query == "month=2026-12&category=Food%20%26%20Drink")
        _ = try await server.client.transactions(token: "t", month: nil, category: nil)
        #expect(server.seen[1].query == nil)
    }

    @Test func searchIsNotInTheAddress() async throws {
        let server = StubServer(.http(200, #"{"payments":[],"more":true}"#))
        #expect(try await server.client.search(token: "t", text: "koufu").more)
        let request = try #require(server.seen.first)
        #expect(request.path == "/api/v1/transactions/search")
        #expect(request.query == nil)
        #expect(request.json["text"] as? String == "koufu")
    }

    @Test func theLatestVersion() async throws {
        let server = StubServer(.http(200, #"{"payment":\#(payment)}"#), .http(200, #"{"payment":null}"#))
        #expect(try await server.client.transaction(token: "t", id: "p1")?.merchant == "COS")
        #expect(try await server.client.transaction(token: "t", id: "p1") == nil)
    }

    @Test func writing() async throws {
        let server = StubServer(
            .http(200, #"{"result":"saved"}"#),
            .http(200, #"{"result":"invalid","errors":{"amount":"Enter an amount"}}"#),
            .http(200, #"{"result":"deleted"}"#), .http(200, #"{"result":"archived"}"#))
        let client = server.client
        #expect(try await client.add(token: "t", id: "n1", form: form, currency: nil).result == .saved)
        #expect(server.seen[0].path == "/api/v1/transactions")
        #expect(server.seen[0].json["id"] as? String == "n1")
        let sent = try #require(server.seen[0].json["form"] as? [String: any Sendable])
        #expect(sent["occurredAt"] as? String == "2026-12-12T08:41")
        #expect(sent.count == 6)

        let answer = try await client.saveTransaction(
            token: "t", id: "p1", version: "v1", form: form, remember: true)
        #expect(answer == FormAnswer(result: .invalid, errors: ["amount": "Enter an amount"]))
        #expect(server.seen[1].path == "/api/v1/transactions/p1/save")
        #expect(server.seen[1].json["remember"] as? Bool == true)

        #expect(try await client.delete(token: "t", id: "p1", version: "v1") == .deleted)
        #expect(server.seen[2].path == "/api/v1/transactions/p1/delete")
        #expect(try await client.delete(token: "t", id: "p1", version: "v1") == .unknown)
    }
}

struct DashboardAPITests {
    @Test func aDashboard() async throws {
        let server = StubServer(
            .http(
                200,
                #"""
                {"month":"2026-12","months":["2026-12"],"isCurrent":true,
                 "headline":{"before":"You've spent ","amount":"$12.50","after":" in December."},
                 "comparison":"No income yet.","comparedWith":"vs 1–20 Nov",
                 "uncategorized":{"count":1,"allInReview":false},
                 "figures":[{"label":"Saved","value":"-$13","badge":{"text":"↓ 5%","tone":"bad"}},
                            {"label":"Savings rate","value":"–","badge":null}],
                 "categories":[{"name":"Food","cents":1250,"amount":"$12.50"}],
                 "week":{"title":"This week","range":"14–20 Dec","total":"$12.50","days":[
                   {"day":"2026-12-20","weekday":"Sun","cents":1250,"amount":"$13","label":"Sun","payments":[
                     {"time":"08:41","name":"Toast Box","amount":"$12.50","inflow":false,"needsReview":true}]}]},
                 "trend":[{"month":"2026-12","cents":1250,"amount":"$13"}],
                 "changes":[{"name":"Food","note":"","amount":"$12.50","tone":null}],
                 "otherCurrencies":[{"currency":"MYR","note":"1 payment","amount":"MYR 1.00"}],"later":1}
                """#),
            .http(200, #"""
                {"month":"2026-12","months":[],"isCurrent":true,
                 "headline":{"before":"Nothing.","amount":null,"after":""},"comparison":"","comparedWith":"",
                 "uncategorized":{"count":0,"allInReview":true},"figures":[],"categories":[],"week":null,
                 "trend":[],"changes":[],"otherCurrencies":[]}
                """#))
        let page = try await server.client.dashboard(token: "t", month: "2026-12")
        #expect(page.week?.days.first?.payments.first?.needsReview == true)
        #expect(page.figures.map(\.badge?.tone) == ["bad", nil])
        let request = try #require(server.seen.first)
        #expect(request.path == "/api/v1/dashboard")
        #expect(request.query == "month=2026-12")
        #expect(request.headers["Authorization"] == "Bearer t")
        #expect(try await server.client.dashboard(token: "t", month: nil).week == nil)
        #expect(server.seen[1].query == nil)
    }
}
