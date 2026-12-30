import Foundation
import Observation

/// Whether someone is logged in, and their token.
@MainActor @Observable final class Session {
    private(set) var token: String?
    /// Why the last login failed.
    private(set) var message: String?
    private(set) var isWorking = false
    var isSignedIn: Bool { token != nil }

    let api: any KinjiAPI
    private let store: any TokenStoring

    init(api: any KinjiAPI, store: any TokenStoring) {
        self.api = api
        self.store = store
        restore()
    }

    /// Reads the saved token. iOS can start the app while the phone is locked, when the Keychain
    /// can't be read, so this runs again each time the app comes to the front.
    func restore() {
        if token == nil { token = store.read() }
    }

    func signIn(username: String, password: String) async {
        guard !isWorking else { return }
        isWorking = true
        message = nil
        defer { isWorking = false }
        do {
            let new = try await api.signIn(
                username: username.trimmingCharacters(in: .whitespacesAndNewlines),
                password: password)
            // If the Keychain refuses, the login still works until the app closes.
            try? store.save(new)
            token = new
        } catch {
            message =
                switch error as? APIError {
                case .badLogin: "Wrong username or password"
                case .tooManyAttempts: "Too many attempts. Try again in a minute."
                default: "Couldn’t reach kinji."
                }
        }
    }

    /// Logs out on the phone first, so it works without a connection.
    func signOut() async {
        guard let old = token else { return }
        forget()
        try? await api.signOut(token: old)
    }

    /// The server no longer accepts `old`. A late answer about an earlier login changes nothing.
    func expire(_ old: String) {
        if token == old { forget() }
    }

    private func forget() {
        token = nil
        store.delete()
    }
}
