import SwiftUI

@main struct KinjiApp: App {
    @State private var session = Session(
        api: APIClient(baseURL: Self.server), store: KeychainTokenStore())
    @State private var cover = PrivacyCover()
    @Environment(\.scenePhase) private var phase

    private static var server: URL {
        #if DEBUG
            serverAddress(ProcessInfo.processInfo.environment["KINJI_SERVER"])
        #else
            serverAddress(nil)
        #endif
    }

    /// Unit tests start the app too. It must not call the live server then.
    private static var isUnitTesting: Bool {
        #if DEBUG
            NSClassFromString("XCTestCase") != nil
        #else
            false
        #endif
    }

    var body: some Scene {
        WindowGroup {
            Group {
                if Self.isUnitTesting {
                    Color.mist
                } else if session.isSignedIn {
                    MainTabs(session: session)
                } else {
                    LoginView(session: session)
                }
            }
            .preferredColorScheme(.light)
            .tint(.goldInk)
            .onChange(of: phase) { _, phase in
                if phase == .active { session.restore() }
            }
        }
    }
}
