import SwiftUI

@main struct KinjiApp: App {
    @State private var session = Session(
        api: APIClient(baseURL: Self.server), store: KeychainTokenStore())
    @Environment(\.scenePhase) private var phase

    private static var server: URL {
        #if DEBUG
            serverAddress(ProcessInfo.processInfo.environment["KINJI_SERVER"])
        #else
            serverAddress(nil)
        #endif
    }

    var body: some Scene {
        WindowGroup {
            Group {
                if session.isSignedIn {
                    ReviewView(session: session)
                } else {
                    LoginView(session: session)
                }
            }
            // iOS saves a picture of the app when it leaves the screen. This keeps payments out of it.
            .overlay {
                if phase == .background {
                    Color.mist.overlay { KinjiMark(width: 58) }.ignoresSafeArea()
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
