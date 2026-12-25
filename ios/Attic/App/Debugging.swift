#if DEBUG
import Foundation

/// For tests on a Mac: -server http://localhost:8080 -key atticapp_… signs in without a hand on it.
enum Debugging {
    static func start() {
        let d = UserDefaults.standard
        guard let s = d.string(forKey: "server").flatMap(URL.init), let key = d.string(forKey: "key") else { return }
        for a in Accounts.all { Accounts.remove(a) }
        do { try Accounts.add(Account(address: s, person: "Sam Example"), key: key) } catch { print("debugging: \(error)") }
    }
}
#endif
