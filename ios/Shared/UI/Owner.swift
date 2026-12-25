import LocalAuthentication

/// Whoever holds the device: are they its owner?
enum Owner {
    static var asked: Bool { Accounts.defaults.bool(forKey: "lock") }
    static func ask(_ why: String) async -> Bool {
        let c = LAContext()
        guard c.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) else { return true } // a device without any code
        return (try? await c.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: why)) ?? false
    }
}
