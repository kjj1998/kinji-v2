import Foundation
import Synchronization
import Testing

@testable import Kinji

final class MemoryTokenStore: TokenStoring {
    private let token: Mutex<String?>
    private let readable: Mutex<Bool>
    init(_ token: String? = nil, readable: Bool = true) {
        self.token = Mutex(token)
        self.readable = Mutex(readable)
    }
    func unlock() { readable.withLock { $0 = true } }
    func read() -> String? { readable.withLock { $0 } ? token.withLock { $0 } : nil }
    func save(_ new: String) throws { token.withLock { $0 = new } }
    func delete() { token.withLock { $0 = nil } }
}

@MainActor struct SessionTests {
    @Test func aSavedTokenMeansSignedInAtLaunch() {
        let api = StubServer(.offline).client
        #expect(Session(api: api, store: MemoryTokenStore("abc")).isSignedIn)
        #expect(!Session(api: api, store: MemoryTokenStore()).isSignedIn)
    }

    // iOS can start the app while the phone is locked, when the Keychain can't be read.
    @Test func aTokenThatWasLockedAtLaunchIsReadLater() {
        let store = MemoryTokenStore("abc", readable: false)
        let session = Session(api: StubServer(.offline).client, store: store)
        #expect(!session.isSignedIn)
        store.unlock()
        session.restore()
        #expect(session.token == "abc")
    }

    @Test func signInSavesTheToken() async {
        let server = StubServer(.http(200, "{}", headers: ["set-auth-token": "abc"]))
        let store = MemoryTokenStore()
        let session = Session(api: server.client, store: store)
        await session.signIn(username: " sam ", password: " pw ")
        #expect(session.isSignedIn)
        #expect(session.message == nil)
        #expect(store.read() == "abc")
        #expect(server.seen.first?.json["username"] as? String == "sam")
        #expect(server.seen.first?.json["password"] as? String == " pw ")
    }

    @Test(arguments: [
        (StubServer.Answer.http(401, "{}"), "Wrong username or password"),
        (.http(429, "{}"), "Too many attempts. Try again in a minute."),
        (.offline, "Couldn’t reach kinji."),
    ])
    func aFailedSignInSaysWhy(answer: StubServer.Answer, message: String) async {
        let store = MemoryTokenStore()
        let session = Session(api: StubServer(answer).client, store: store)
        await session.signIn(username: "sam", password: "x")
        #expect(!session.isSignedIn)
        #expect(!session.isWorking)
        #expect(session.message == message)
        #expect(store.read() == nil)
    }

    @Test(arguments: [StubServer.Answer.http(200, "{}"), .http(503, "{}"), .offline])
    func signOutDeletesTheTokenWhateverTheServerSays(answer: StubServer.Answer) async {
        let server = StubServer(answer)
        let store = MemoryTokenStore("abc")
        let session = Session(api: server.client, store: store)
        await session.signOut()
        #expect(!session.isSignedIn)
        #expect(store.read() == nil)
        #expect(server.seen.first?.headers["Authorization"] == "Bearer abc")
    }

    @Test func expireDeletesTheToken() {
        let store = MemoryTokenStore("abc")
        let session = Session(api: StubServer(.offline).client, store: store)
        session.expire("abc")
        #expect(!session.isSignedIn)
        #expect(store.read() == nil)
    }

    @Test func aLateAnswerForAnOldTokenDoesNotEndANewLogin() {
        let store = MemoryTokenStore("new")
        let session = Session(api: StubServer(.offline).client, store: store)
        session.expire("old")
        #expect(session.isSignedIn)
        #expect(store.read() == "new")
    }
}

struct KeychainTokenStoreTests {
    @Test func savesReplacesAndDeletes() throws {
        let store = KeychainTokenStore(service: "dev.kinji.app.tests.\(UUID().uuidString)")
        defer { store.delete() }
        #expect(store.read() == nil)
        try store.save("one")
        #expect(store.read() == "one")
        try store.save("two")
        #expect(store.read() == "two")
        #expect(store.accessibility() == kSecAttrAccessibleWhenUnlockedThisDeviceOnly as String)
        store.delete()
        #expect(store.read() == nil)
    }
}

struct ServerAddressTests {
    @Test func onlyALocalTestServerCanReplaceKinji() {
        let live = URL(string: "https://kinji.dev")!
        #expect(serverAddress(nil) == live)
        #expect(serverAddress("http://localhost:3999") == URL(string: "http://localhost:3999"))
        #expect(serverAddress("http://example.com") == live)
        #expect(serverAddress("http://localhost.example.com") == live)
    }
}
