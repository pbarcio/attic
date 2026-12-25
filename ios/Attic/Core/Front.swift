import SwiftUI
import UIKit

/// What has to be seen whatever is open. A sheet and an open file cover everything the root view draws, so a short message
/// drawn there would say nothing to somebody who just tapped something in a sheet.
@MainActor enum Front {
    static var scene: UIWindowScene? {
        let all = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.filter { $0.session.role == .windowApplication }
        return all.first { $0.activationState == .foregroundActive } ?? all.first
    }
    static var window: UIWindow? { scene.flatMap { s in s.keyWindow ?? s.windows.first { !($0 is ToastWindow) } } }

    /// An alert on top of everything; a view that already shows a sheet can't show one of its own.
    static func alert(_ title: String, _ message: String? = nil, then: @escaping () -> Void = {}) {
        let a = UIAlertController(title: title, message: message, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: String(localized: "OK"), style: .default) { _ in then() })
        Task {
            // while something is coming or going nothing else can come
            for _ in 0..<20 {
                guard var top = window?.rootViewController else { break }
                while let next = top.presentedViewController { top = next }
                if !top.isBeingPresented, !top.isBeingDismissed { top.present(a, animated: true); return }
                try? await Task.sleep(for: .milliseconds(200))
            }
            then()
        }
    }
}

final class ToastWindow: UIWindow { override var canBecomeKey: Bool { false } }

/// The short message at the bottom, in a small window of its own (only as large as the message: beside it everything can be tapped).
@MainActor final class Toaster {
    private var shown: ToastWindow?
    private var keyboard = CGRect.zero

    init() {
        NotificationCenter.default.addObserver(forName: UIResponder.keyboardWillChangeFrameNotification, object: nil, queue: .main) { [weak self] n in
            let f = n.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect ?? .zero
            MainActor.assumeIsolated { self?.keyboard = f }
        }
    }

    /// above: how far over the bottom edge when nothing covers the pages (the menu is there).
    func show(_ view: some View, said: String, above: CGFloat) {
        guard let main = Front.window, let scene = main.windowScene else { return }
        let host = UIHostingController(rootView: view)
        host.safeAreaRegions = []
        host.view.backgroundColor = .clear
        let whole = main.bounds, size = host.sizeThatFits(in: CGSize(width: whole.width, height: 300))
        let covered = main.rootViewController?.presentedViewController != nil
        let keys = keyboard.isEmpty ? 0 : max(0, whole.maxY - main.convert(keyboard, from: main.screen.coordinateSpace).minY)
        let bottom = max(main.safeAreaInsets.bottom + (covered ? 24 : above), keys + 12)
        let w = ToastWindow(windowScene: scene)
        w.frame = CGRect(x: (whole.width - size.width) / 2, y: whole.height - bottom - size.height, width: size.width, height: size.height)
        w.windowLevel = .normal + 1
        w.backgroundColor = .clear
        w.rootViewController = host
        w.isHidden = false
        shown?.isHidden = true
        shown = w
        w.alpha = 0; w.transform = CGAffineTransform(translationX: 0, y: 40)
        UIView.animate(withDuration: 0.35, delay: 0, usingSpringWithDamping: 0.85, initialSpringVelocity: 0, options: .allowUserInteraction) { w.alpha = 1; w.transform = .identity }
        UIAccessibility.post(notification: .announcement, argument: said)
    }
    func hide() {
        guard let w = shown else { return }
        shown = nil
        UIView.animate(withDuration: 0.25) { w.alpha = 0; w.transform = CGAffineTransform(translationX: 0, y: 30) } completion: { _ in w.isHidden = true }
    }
}
