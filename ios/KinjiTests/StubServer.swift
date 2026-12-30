import Foundation
import Synchronization

@testable import Kinji

/// A fake server. Each test makes its own host, so tests can run side by side.
final class StubServer: Sendable {
    struct Seen: Sendable {
        var method: String
        var path: String
        var query: String?
        var headers: [String: String]
        var body: Data
        var json: [String: any Sendable] {
            (try? JSONSerialization.jsonObject(with: body)) as? [String: any Sendable] ?? [:]
        }
    }

    enum Answer: Sendable {
        case http(Int, String, headers: [String: String] = [:])
        case offline
    }

    fileprivate static let servers = Mutex<[String: StubServer]>([:])
    let host = "\(UUID().uuidString.lowercased()).test"
    private let answers: Mutex<[Answer]>
    private let requests = Mutex<[Seen]>([])

    var seen: [Seen] { requests.withLock { $0 } }

    /// Gives the answers in order, and repeats the last one.
    init(_ answers: Answer...) {
        self.answers = Mutex(answers)
        Self.servers.withLock { $0[host] = self }
    }

    var client: APIClient {
        let configuration = APIClient.privateConfiguration
        configuration.protocolClasses = [StubProtocol.self]
        return APIClient(baseURL: URL(string: "https://\(host)")!, configuration: configuration)
    }

    fileprivate func answer(_ request: Seen) -> Answer {
        requests.withLock { $0.append(request) }
        return answers.withLock { $0.count > 1 ? $0.removeFirst() : $0[0] }
    }
}

private final class StubProtocol: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        guard let url = request.url, let host = url.host(),
            let server = StubServer.servers.withLock({ $0[host] })
        else {
            client?.urlProtocol(self, didFailWithError: URLError(.cannotFindHost))
            return
        }
        let seen = StubServer.Seen(
            method: request.httpMethod ?? "", path: url.path(), query: url.query(),
            headers: request.allHTTPHeaderFields ?? [:], body: Self.body(of: request))
        switch server.answer(seen) {
        case .offline:
            client?.urlProtocol(self, didFailWithError: URLError(.notConnectedToInternet))
        case .http(let status, let body, let headers):
            let response = HTTPURLResponse(
                url: url, statusCode: status, httpVersion: nil, headerFields: headers)!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        }
    }

    // URLSession hands a protocol the body as a stream.
    private static func body(of request: URLRequest) -> Data {
        guard let stream = request.httpBodyStream else { return request.httpBody ?? Data() }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while case let count = stream.read(&buffer, maxLength: buffer.count), count > 0 {
            data.append(contentsOf: buffer[..<count])
        }
        return data
    }
}
