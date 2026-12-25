import SwiftUI

@main struct AtticApp: App {
    @State private var model = AppModel()
    @State private var lock = Lock()
    @Environment(\.scenePhase) private var phase

    init() { Look.setUp() }
    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(model).environment(model.uploads).environment(model.kept).environment(lock)
                .font(.jakarta(15)).foregroundStyle(Color.ink).tint(Color.accentText)
                .overlay { if lock.closed { LockView().environment(lock) } }
                .preferredColorScheme(model.appearance.scheme)
                .onOpenURL { model.opened($0) }
                .onChange(of: phase) { _, now in
                    lock.went(now)
                    if now == .active { model.back() }
                    if now == .background { Remotes.shared.shutAll() } // it is asked for again
                }
        }
    }
}

/// What SwiftUI leaves to UIKit: the letters of the bars.
enum Look {
    @MainActor static func setUp() {
        let bar = UINavigationBar.appearance()
        bar.titleTextAttributes = [.font: UIFontMetrics(forTextStyle: .headline).scaledFont(for: UIFont(name: "PlusJakartaSans-Bold", size: 16) ?? .boldSystemFont(ofSize: 16)), .foregroundColor: UIColor(named: "Strong") ?? .label]
        bar.largeTitleTextAttributes = [.font: UIFontMetrics(forTextStyle: .largeTitle).scaledFont(for: UIFont(name: "PlusJakartaSans-ExtraBold", size: 30) ?? .boldSystemFont(ofSize: 30)), .foregroundColor: UIColor(named: "Strong") ?? .label, .kern: -0.9]
        UITabBarItem.appearance().setTitleTextAttributes([.font: UIFont(name: "PlusJakartaSans-SemiBold", size: 10.5) ?? .systemFont(ofSize: 10.5)], for: .normal)
    }
}
