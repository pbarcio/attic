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
