import SwiftUI

/// iOS saves a picture of the app when it leaves the screen. This keeps payments out of it, with a
/// window above everything: a cover inside the main view would sit below the sheets.
@MainActor final class PrivacyCover: NSObject {
    private var window: UIWindow?

    override init() {
        super.init()
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(left), name: UIScene.didEnterBackgroundNotification, object: nil)
        center.addObserver(self, selector: #selector(hide), name: UIScene.willEnterForegroundNotification, object: nil)
    }

    @objc private func left(_ note: Notification) {
        if let scene = note.object as? UIWindowScene { show(over: scene) }
    }

    private func show(over scene: UIWindowScene) {
        let cover = UIWindow(windowScene: scene)
        cover.windowLevel = .alert + 1
        cover.rootViewController = UIHostingController(
            rootView: Color.mist.overlay { KinjiMark(width: 58) }.ignoresSafeArea())
        cover.isHidden = false
        cover.layoutIfNeeded()
        window = cover
    }

    @objc private func hide() {
        window?.isHidden = true
        window = nil
    }
}
