import CryptoKit
import SwiftUI

/// What the server said the last time. It is shown until the new answer is there, and stays when there is no connection.
/// iOS may throw it away when it needs the room; it goes when somebody signs out.
enum Last {
    static let root = URL.cachesDirectory.appending(path: "last", directoryHint: .isDirectory)
    private static func file(_ s: Server, _ path: String, _ query: [(String, String)]) -> URL {
        root.appending(path: s.account.id, directoryHint: .isDirectory).appending(path: SHA256.hash(data: Data((path + "?" + query.map { "\($0.0)=\($0.1)" }.joined(separator: "&")).utf8)).prefix(16).map { String(format: "%02x", $0) }.joined())
    }
    static func data(_ s: Server, _ path: String, _ query: [(String, String)] = []) -> Data? { try? Data(contentsOf: file(s, path, query)) }
    static func keep(_ d: Data, _ s: Server, _ path: String, _ query: [(String, String)] = []) {
        let f = file(s, path, query)
        try? FileManager.default.createDirectory(at: f.deletingLastPathComponent(), withIntermediateDirectories: true)
        try? d.write(to: f, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }
    /// Everything on this device that was only looked at. Files somebody chose to keep are elsewhere.
    static func forget() { for f in ["seen", "pictures", "last"] { try? FileManager.default.removeItem(at: URL.cachesDirectory.appending(path: f)) } }
}

extension AppModel {
    /// Asks for a list. show gets what it was the last time at once if nothing is on the screen yet, and then what it is now.
    /// Without a connection it throws only when there is nothing to show.
    func look<T: Decodable>(_ path: String, _ query: [(String, String)] = [], fresh: Bool, _ show: (T) -> Void) async throws {
        guard let s = server else { return }
        var shown = !fresh
        if fresh, let d = Last.data(s, path, query), let v = try? JSONDecoder().decode(T.self, from: d) { show(v); shown = true }
        do {
            var r = s.request("GET", path, query)
            r.timeoutInterval = 12 // with the VPN off nothing says no, it just takes forever
            let (d, answer) = try await Server.session.data(for: r)
            try Server.check(d, answer)
            let v = try JSONDecoder().decode(T.self, from: d)
            guard s == server else { throw CancellationError() }
            away = false
            Last.keep(d, s, path, query)
            show(v)
        } catch {
            guard Trouble.of(error).code == "offline" else { throw error }
            away = true
            if !shown { throw error }
        }
    }
}

@MainActor enum Away { static let hint = "If it can only be reached at home or over a VPN, this \(Door.device) needs that, too." }

/// Over the menu at the bottom of every page, as long as the server can't be reached.
struct AwayBar: View {
    @Environment(AppModel.self) private var model
    @State private var asking = false
    var body: some View {
        if model.away {
            HStack(spacing: 12) {
                Image(systemName: "wifi.exclamationmark").foregroundStyle(Color.warn)
                VStack(alignment: .leading, spacing: 2) { Text("The server can’t be reached").font(.jakarta(13.5, .bold)).foregroundStyle(Color.strong); Text("You see how it was the last time.").font(.jakarta(12)).foregroundStyle(Color.muted) }
                Spacer(minLength: 0)
                if asking { ProgressView() } else { Button("Try again") { asking = true; Task { await model.reach(); asking = false } }.font(.jakarta(13, .bold)).foregroundStyle(Color.accentText) }
            }
            .padding(.horizontal, 15).padding(.vertical, 11).card(16).padding(.horizontal, 12).padding(.bottom, 8)
            .transition(.move(edge: .bottom).combined(with: .opacity))
        }
    }
}
extension AppModel {
    /// Is it there again? Then everything on the screen is asked for anew.
    func reach() async {
        guard let s = server else { return }
        var r = s.request("GET", "/api/status")
        r.timeoutInterval = 8
        guard let (d, a) = try? await Server.session.data(for: r), (try? Server.check(d, a)) != nil else { return }
        away = false
        back()
    }
}

/// A page without a connection: its text, to read.
struct PageText: View {
    @Environment(AppModel.self) private var model
    let text: String, place: Place
    private struct Line: Identifiable { let id: Int, kind: Kind, text: String, deep: Int; enum Kind { case title(Int), item(String), done(Bool), quote, code, row, plain, rule } }
    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 9) {
                Text("Without a connection a page can only be read.").font(.jakarta(12.5, .semibold)).foregroundStyle(Color.warn).padding(.bottom, 4)
                ForEach(lines) { l in line(l).padding(.leading, CGFloat(l.deep) * 20) }
            }
            .frame(maxWidth: 720, alignment: .leading).padding(20).frame(maxWidth: .infinity)
        }.background(Color.canvas).textSelection(.enabled)
        .environment(\.openURL, OpenURLAction { u in
            if u.scheme != nil { return .systemAction }
            if let p = Self.beside(place, u.relativePath), p.path.lowercased().hasSuffix(".md") { model.go(.page(p)) }
            return .handled
        })
    }
    /// Where a link in a page leads, seen from the folder the page is in. Never out of Attic.
    nonisolated static func beside(_ p: Place, _ to: String) -> Place? {
        var parts = to.hasPrefix("/") ? [] : p.up.path.split(separator: "/").map(String.init)
        for x in (to.removingPercentEncoding ?? to).split(separator: "/") { if x == ".." { if parts.popLast() == nil { return nil } } else if x != "." { parts.append(String(x)) } }
        return parts.isEmpty ? nil : Place(space: p.space, path: parts.joined(separator: "/"))
    }
    @ViewBuilder private func line(_ l: Line) -> some View {
        switch l.kind {
        case .title(let n): Text(inside(l.text)).font(.jakarta(n == 1 ? 24 : n == 2 ? 20 : 17, .heavy)).foregroundStyle(Color.strong).padding(.top, 10)
        case .item(let sign): HStack(alignment: .firstTextBaseline, spacing: 9) { Text(sign).foregroundStyle(Color.muted); Text(inside(l.text)) }.font(.jakarta(16))
        case .done(let yes): HStack(alignment: .firstTextBaseline, spacing: 9) { Image(systemName: yes ? "checkmark.square.fill" : "square").foregroundStyle(yes ? Color.accentText : Color.muted); Text(inside(l.text)).strikethrough(yes).foregroundStyle(yes ? Color.muted : Color.ink) }.font(.jakarta(16)).accessibilityElement(children: .combine).accessibilityValue(yes ? "Done" : "Not done")
        case .quote: Text(inside(l.text)).font(.jakarta(16)).foregroundStyle(Color.soft).padding(.leading, 12).overlay(alignment: .leading) { Capsule().fill(Color.accent.opacity(0.4)).frame(width: 3) }
        case .code, .row: ScrollView(.horizontal, showsIndicators: false) { Text(l.text).font(.system(size: 13.5, design: .monospaced)) }
        case .rule: Divider()
        case .plain: Text(inside(l.text)).font(.jakarta(16))
        }
    }
    private func inside(_ s: String) -> AttributedString { (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(s) }
    private var lines: [Line] {
        var out: [Line] = [], code = false, head = false
        func add(_ k: Line.Kind, _ t: some StringProtocol, _ deep: Int = 0) { out.append(Line(id: out.count, kind: k, text: String(t), deep: min(deep, 6))) }
        for (n, raw) in text.components(separatedBy: "\n").enumerated() {
            if n == 0, raw == "---" { head = true; continue } // what stands above a page: its icon and the like
            if head { if raw == "---" { head = false }; continue }
            let t = raw.trimmingCharacters(in: .whitespaces), deep = raw.prefix { $0 == " " || $0 == "\t" }.reduce(0) { $0 + ($1 == "\t" ? 2 : 1) } / 2
            if t.hasPrefix("```") || t.hasPrefix("~~~") { code.toggle(); continue }
            if code { add(.code, raw.isEmpty ? " " : raw); continue }
            if t.isEmpty { continue }
            let sharp = t.prefix { $0 == "#" }.count
            if (1...6).contains(sharp), t.dropFirst(sharp).hasPrefix(" ") { add(.title(sharp), t.dropFirst(sharp + 1)) } else if ["---", "***", "___"].contains(t) { add(.rule, "") } else if t.hasPrefix(">") {
                let q = t.drop { $0 == ">" || $0 == " " }
                if !q.isEmpty { add(.quote, q.hasPrefix("[!") ? q.dropFirst(2).prefix { $0 != "]" }.capitalized[...] : q) }
            } else if t.hasPrefix("|") { if !t.allSatisfy({ "|-: ".contains($0) }) { add(.row, t.trimmingCharacters(in: CharacterSet(charactersIn: "|")).replacingOccurrences(of: "|", with: "·")) } } else if ["- ", "* ", "+ "].contains(where: t.hasPrefix) {
                let i = t.dropFirst(2)
                if i.lowercased().hasPrefix("[x] ") { add(.done(true), i.dropFirst(4), deep) } else if i.hasPrefix("[ ] ") { add(.done(false), i.dropFirst(4), deep) } else { add(.item("•"), i, deep) }
            } else if let dot = t.firstIndex(of: "."), t[..<dot].allSatisfy(\.isNumber), dot != t.startIndex, t[dot...].hasPrefix(". ") { add(.item(String(t[...dot])), t[t.index(dot, offsetBy: 2)...], deep) } else { add(.plain, t.hasPrefix("![") ? "(a picture)" : t) }
        }
        return out
    }
}
