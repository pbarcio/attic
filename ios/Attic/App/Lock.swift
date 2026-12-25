import LocalAuthentication
import SwiftUI

/// Face ID (or Touch ID, or the code of the device) before anybody sees what is in here.
@MainActor @Observable final class Lock {
    private(set) var closed: Bool
    @ObservationIgnored private var left: Date?
    @ObservationIgnored private var asking = false
    static let after: TimeInterval = 60
    var on: Bool { didSet { UserDefaults.standard.set(on, forKey: "lock") } }

    init() { let on = UserDefaults.standard.bool(forKey: "lock"); self.on = on; closed = on }

    static var name: String {
        let c = LAContext()
        _ = c.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil)
        return switch c.biometryType { case .faceID: "Face ID"; case .touchID: "Touch ID"; case .opticID: "Optic ID"; default: "the code of this device" }
    }
    func went(_ phase: ScenePhase) {
        guard on else { return }
        switch phase {
        case .background: left = .now
        case .active: if let l = left, -l.timeIntervalSinceNow > Self.after { closed = true }; left = nil; if closed { Task { await open() } }
        default: break
        }
    }
    func open() async {
        if asking { return }
        asking = true
        defer { asking = false }
        if await Self.ask("Open Attic") { withAnimation { closed = false } }
    }
    static func ask(_ why: String) async -> Bool {
        let c = LAContext()
        guard c.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) else { return true } // a device without any code
        return (try? await c.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: why)) ?? false
    }
}

struct LockView: View {
    @Environment(Lock.self) private var lock
    var body: some View {
        VStack(spacing: 20) {
            Image("Logo").resizable().frame(width: 96, height: 96).clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
            Text("Attic is locked").font(.jakarta(22, .heavy)).foregroundStyle(Color.strong)
            Button("Unlock") { Task { await lock.open() } }.buttonStyle(PrimaryPill())
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.canvas.ignoresSafeArea())
        .task { await lock.open() }
    }
}
