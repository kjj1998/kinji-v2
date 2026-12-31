import Foundation

enum APIError: Error, Equatable {
    case signedOut, badLogin, tooManyAttempts
    /// No connection, the server is down, or an answer that makes no sense.
    case unreachable
}

protocol KinjiAPI: Sendable {
    /// Returns the login token.
    func signIn(username: String, password: String) async throws -> String
    func signOut(token: String) async throws
    func review(token: String) async throws -> ReviewPage
    func approve(token: String, id: String, version: String) async throws -> SaveResult
    func save(token: String, id: String, change: Change) async throws -> SaveResult

    /// The server's current month when `month` is nil.
    func dashboard(token: String, month: String?) async throws -> DashboardPage
    /// The server's current month when `month` is nil.
    func transactions(token: String, month: String?, category: String?) async throws -> TransactionsPage
    func search(token: String, text: String) async throws -> SearchPage
    /// nil when it was deleted.
    func transaction(token: String, id: String) async throws -> Payment?
    /// Sending the same id again never adds a second payment.
    /// SGD when `currency` is nil.
    func add(token: String, id: String, form: TransactionForm, currency: String?) async throws -> FormAnswer
    func saveTransaction(
        token: String, id: String, version: String, form: TransactionForm, remember: Bool
    ) async throws -> FormAnswer
    func delete(token: String, id: String, version: String) async throws -> FormResult

    /// `history` holds the turns of earlier answers, oldest first.
    func ask(token: String, text: String, history: [JSONValue]) async throws -> ChatAnswer
    func categories(token: String) async throws -> [Category]
}

struct APIClient: KinjiAPI {
    private let baseURL: URL
    private let session: URLSession

    init(baseURL: URL, configuration: URLSessionConfiguration = Self.privateConfiguration) {
        self.baseURL = baseURL
        session = URLSession(configuration: configuration)
    }

    /// Keeps nothing on the phone: no cache, no cookies, no saved passwords.
    static var privateConfiguration: URLSessionConfiguration {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.urlCache = nil
        configuration.requestCachePolicy = .reloadIgnoringLocalCacheData
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.urlCredentialStorage = nil
        configuration.timeoutIntervalForRequest = 20
        return configuration
    }

    func signIn(username: String, password: String) async throws -> String {
        let body = ["username": username, "password": password]
        let (_, response) = try await send("POST", "api/auth/sign-in/username", body: body)
        switch response.statusCode {
        case 200:
            guard let token = response.value(forHTTPHeaderField: "set-auth-token"), !token.isEmpty
            else { throw APIError.unreachable }
            return token
        // 400 and 422: a username that is too short or has characters no username can have.
        case 400, 401, 422: throw APIError.badLogin
        case 429: throw APIError.tooManyAttempts
        default: throw APIError.unreachable
        }
    }

    func signOut(token: String) async throws {
        let (_, response) = try await send(
            "POST", "api/auth/sign-out", token: token, body: [String: String]())
        try check(response)
    }

    func review(token: String) async throws -> ReviewPage {
        let (data, response) = try await send("GET", "api/v1/review", token: token)
        return try read(data, response)
    }

    func approve(token: String, id: String, version: String) async throws -> SaveResult {
        try await submit(token, id, "approve", ["version": version])
    }

    func save(token: String, id: String, change: Change) async throws -> SaveResult {
        try await submit(token, id, "save", change)
    }

    func dashboard(token: String, month: String?) async throws -> DashboardPage {
        let query = month.map { [URLQueryItem(name: "month", value: $0)] } ?? []
        let (data, response) = try await send("GET", "api/v1/dashboard", query: query, token: token)
        return try read(data, response)
    }

    private let transactionsPath = "api/v1/transactions"

    func transactions(token: String, month: String?, category: String?) async throws -> TransactionsPage {
        let query = [("month", month), ("category", category)].compactMap { name, value in
            value.map { URLQueryItem(name: name, value: $0) }
        }
        let (data, response) = try await send("GET", transactionsPath, query: query, token: token)
        return try read(data, response)
    }

    func search(token: String, text: String) async throws -> SearchPage {
        let (data, response) = try await send(
            "POST", "\(transactionsPath)/search", token: token, body: ["text": text])
        return try read(data, response)
    }

    func transaction(token: String, id: String) async throws -> Payment? {
        struct Latest: Decodable { let payment: Payment? }
        let (data, response) = try await send("GET", "\(transactionsPath)/\(id)", token: token)
        return try (read(data, response) as Latest).payment
    }

    func add(token: String, id: String, form: TransactionForm, currency: String?) async throws -> FormAnswer {
        struct Body: Encodable { let id: String, form: TransactionForm, currency: String? }
        let (data, response) = try await send(
            "POST", transactionsPath, token: token, body: Body(id: id, form: form, currency: currency))
        return try read(data, response)
    }

    func saveTransaction(
        token: String, id: String, version: String, form: TransactionForm, remember: Bool
    ) async throws -> FormAnswer {
        struct Body: Encodable { let version: String, form: TransactionForm, remember: Bool }
        let (data, response) = try await send(
            "POST", "\(transactionsPath)/\(id)/save", token: token,
            body: Body(version: version, form: form, remember: remember))
        return try read(data, response)
    }

    func delete(token: String, id: String, version: String) async throws -> FormResult {
        let (data, response) = try await send(
            "POST", "\(transactionsPath)/\(id)/delete", token: token, body: ["version": version])
        return try (read(data, response) as FormAnswer).result
    }

    func ask(token: String, text: String, history: [JSONValue]) async throws -> ChatAnswer {
        struct Body: Encodable { let text: String, history: [JSONValue] }
        // The assistant can take 45 seconds.
        let (data, response) = try await send(
            "POST", "api/v1/chat", token: token, body: Body(text: text, history: history), timeout: 60)
        return try read(data, response)
    }

    func categories(token: String) async throws -> [Category] {
        struct List: Decodable { let categories: [Category] }
        let (data, response) = try await send("GET", "api/v1/categories", token: token)
        return try (read(data, response) as List).categories
    }

    private struct Answer: Decodable { let result: SaveResult }

    private func submit(
        _ token: String, _ id: String, _ action: String, _ body: some Encodable
    ) async throws -> SaveResult {
        let (data, response) = try await send(
            "POST", "api/v1/review/\(id)/\(action)", token: token, body: body)
        return try (read(data, response) as Answer).result
    }

    private func send(
        _ method: String, _ path: String, query: [URLQueryItem] = [], token: String? = nil,
        body: (any Encodable)? = nil, timeout: TimeInterval? = nil
    ) async throws -> (Data, HTTPURLResponse) {
        var url = baseURL.appending(path: path)
        if !query.isEmpty { url.append(queryItems: query) }
        var request = URLRequest(url: url)
        request.httpMethod = method
        if let timeout { request.timeoutInterval = timeout }
        if let token {
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        do {
            if let body {
                request.setValue("application/json", forHTTPHeaderField: "Content-Type")
                request.httpBody = try JSONEncoder().encode(body)
            }
            let (data, response) = try await session.data(for: request)
            guard let response = response as? HTTPURLResponse else { throw APIError.unreachable }
            return (data, response)
        } catch {
            throw APIError.unreachable
        }
    }

    private func check(_ response: HTTPURLResponse) throws {
        switch response.statusCode {
        case 200: return
        case 401: throw APIError.signedOut
        default: throw APIError.unreachable
        }
    }

    private func read<T: Decodable>(_ data: Data, _ response: HTTPURLResponse) throws -> T {
        try check(response)
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .custom { decoder in
            let text = try decoder.singleValueContainer().decode(String.self)
            // With and without fractions of a second.
            if let date = try? Date(text, strategy: .iso8601) { return date }
            return try Date(text, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: true))
        }
        do { return try decoder.decode(T.self, from: data) } catch { throw APIError.unreachable }
    }
}

/// kinji.dev. Debug builds can use a test server on this Mac instead (see ios/README.md).
func serverAddress(_ override: String?) -> URL {
    if let override, let url = URL(string: override), url.host() == "localhost" { return url }
    return URL(string: "https://kinji.dev")!
}
