import SwiftUI

struct HomeView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.horizontalSizeClass) private var width
    @State private var opened: [Item] = []
    @State private var recent: [Item] = []
    @State private var stars: [Item] = []
    @State private var loaded = false
    @State private var wrong: String?
    @State private var words = ""
    @State private var action: ItemAction?
    var body: some View {
        Group {
            if words.trimmingCharacters(in: .whitespaces).isEmpty { start } else { SearchView(words: words) }
        }
        .navigationTitle("Home").navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarLeading) { Image("Logo").resizable().frame(width: 32, height: 32).clipShape(RoundedRectangle(cornerRadius: 9, style: .continuous)).accessibilityHidden(true) }.plain()
            ToolbarItem(placement: .primaryAction) { AddMenu(to: .mine) }
        }
        .searchable(text: $words, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search files, pages and what’s inside")
        .autocorrectionDisabled()
        .modifier(Actions(action: $action))
        .task(id: model.changes) { await load() }
    }
    private var start: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 26) {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 9) {
                        AddMenu(to: .mine) { Label("Upload", systemImage: "square.and.arrow.up").font(.jakarta(14, .bold)).foregroundStyle(Color.accentText).padding(.horizontal, 15).padding(.vertical, 10).background(Capsule().fill(Color.accent.opacity(0.12))).overlay(Capsule().strokeBorder(Color.accent.opacity(0.4))) }
                        Button { model.newPage() } label: { Label("New page", systemImage: "square.and.pencil") }.buttonStyle(ChipStyle())
                        Button { model.go(.web("todo", "To do")) } label: { Label("To do", systemImage: "checklist") }.buttonStyle(ChipStyle())
                        Button { model.go(.shares) } label: { Label("Shares", systemImage: "link") }.buttonStyle(ChipStyle())
                        Button { model.go(.kept) } label: { Label("On this device", systemImage: "arrow.down.circle") }.buttonStyle(ChipStyle())
                    }.padding(.horizontal, 16)
                }
                if let top = opened.first ?? recent.first { hero(top) } else if loaded {
                    EmptyNote(symbol: "house", title: "Your attic is empty", text: "What you put in here is on your own server and nowhere else.")
                } else if let wrong { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, text: Away.hint + (model.kept.chosen.isEmpty ? "" : " What you keep on this device is there all the same."), again: { Task { await load() } }) } else { ProgressView().frame(maxWidth: .infinity).padding(40) }
                row("Favorites", stars, .favorites)
                row("New here", recent, .recent)
            }
            .padding(.vertical, 14)
        }
        .canvas().refreshable { await load() }
    }
    private func hero(_ i: Item) -> some View {
        let last = !opened.isEmpty
        return HStack(alignment: .top, spacing: 16) {
            VStack(alignment: .leading, spacing: 6) {
                Text(last ? "GO ON WHERE YOU WERE" : "JUST ARRIVED").font(.jakarta(11.5, .heavy, relativeTo: .caption)).tracking(1.5).foregroundStyle(Color.accentText)
                Text(i.title).font(.jakarta(22, .heavy, relativeTo: .title2)).tracking(-0.5).foregroundStyle(Color.strong).lineLimit(3)
                Text("\(i.whereabouts) · \(last ? "opened" : "added") \(Say.when(i.at).lowercased())").font(.jakarta(13.5)).foregroundStyle(Color.muted).lineLimit(2)
                Button { model.open(i) } label: { Label("Open", systemImage: Kind(i) == .video || Kind(i) == .audio ? "play.fill" : "eye") }.buttonStyle(PrimaryPill(large: false)).padding(.top, 8)
            }
            Spacer(minLength: 0)
            Button { model.open(i) } label: { Tile(item: i, size: 96) }.buttonStyle(.plain)
        }
        .padding(20).frame(maxWidth: .infinity, alignment: .leading)
        .background(LinearGradient(colors: [Kind(i).colors[0].opacity(0.35), Color.panel], startPoint: .topLeading, endPoint: .bottomTrailing), in: .rect(cornerRadius: 20, style: .continuous))
        .background(Color.panel, in: .rect(cornerRadius: 20, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 20, style: .continuous).strokeBorder(Color.line))
        .padding(.horizontal, 16)
    }
    @ViewBuilder private func row(_ title: LocalizedStringKey, _ list: [Item], _ all: Route) -> some View {
        if !list.isEmpty {
            VStack(alignment: .leading, spacing: 12) {
                Button { model.go(all) } label: { RowHead(title: title, more: true) }.buttonStyle(.plain).padding(.horizontal, 16)
                ScrollView(.horizontal, showsIndicators: false) {
                    LazyHStack(alignment: .top, spacing: 14) {
                        ForEach(list.prefix(15)) { i in Button { model.open(i, in: list) } label: { GridCell(item: i).frame(width: width == .regular ? 220 : 158) }.buttonStyle(.plain).contextMenu { ItemMenu(item: i) { action = $0 } } }
                    }.padding(.horizontal, 16)
                }
            }
        }
    }
    private func load() async {
        let first = !loaded
        do {
            async let a: Void = model.look("/api/opened", fresh: first) { (l: Items<Item>) in opened = l.items }
            async let b: Void = model.look("/api/recent", fresh: first) { (l: Items<Item>) in recent = l.items }
            async let c: Void = model.look("/api/favorites", fresh: first) { (l: Items<Item>) in stars = l.items; loaded = true }
            _ = try await (a, b, c)
            loaded = true
            wrong = nil
        } catch { let t = Trouble.of(error); if t.code == "signin" { model.oops(error) } else if t.code != "cancelled" { wrong = t.localizedDescription } }
    }
}
extension ToolbarContent {
    /// Without the glass behind it that iOS 26 gives to everything in a bar
    @ToolbarContentBuilder func plain() -> some ToolbarContent { if #available(iOS 26, *) { sharedBackgroundVisibility(.hidden) } else { self } }
}

struct SearchView: View {
    @Environment(AppModel.self) private var model
    struct Found: Decodable, Identifiable, Sendable { var space: String, path: String, name: String, icon: String?, time: Int64, text: String, size: Int64?, page: Int?, by: String?, look: Bool?, root: Bool?; var id: String { space + "/" + path }
        var item: Item { var i = Item(space: space, path: path, name: name, size: size ?? 0, time: time); (i.icon, i.by, i.look, i.root) = (icon ?? "", by ?? "", look ?? false, root ?? false); return i } }
    struct Both: Decodable, Sendable { var items: [Found]; var files: [Found]? } // files: since the server reads those, too
    let words: String
    @State private var items: [Item] = []
    @State private var inside: [Found] = []
    @State private var within: [Found] = []
    @State private var done = ""
    @State private var action: ItemAction?
    var body: some View {
        List {
            if !inside.isEmpty {
                Section("In your pages") {
                    ForEach(inside) { f in Button { model.go(.page(Place(space: f.space, path: f.path))) } label: { passage(f) }.buttonStyle(.plain).listRowBackground(Color.panel).listRowSeparatorTint(Color.line) }
                }
            }
            if !within.isEmpty {
                Section("In your files") {
                    ForEach(within) { f in
                        Button { model.open(f.item, in: within.map(\.item)) } label: { passage(f) }.buttonStyle(.plain).contextMenu { ItemMenu(item: f.item) { action = $0 } }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
                    }
                }
            }
            if !items.isEmpty {
                Section("Files and folders") { ForEach(items) { i in Button { model.open(i, in: items) } label: { ItemRow(item: i, place: true) }.buttonStyle(.plain).contextMenu { ItemMenu(item: i) { action = $0 } }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line) } }
            }
            if done == words, items.isEmpty, inside.isEmpty, within.isEmpty { EmptyNote(symbol: "magnifyingglass", title: "Nothing found", text: "Try fewer or other words.").listRowBackground(Color.clear) }
        }
        .canvas().modifier(Actions(action: $action))
        .task(id: words) {
            guard (try? await Task.sleep(for: .milliseconds(220))) != nil, let s = model.server else { return }
            do {
                async let a: Items<Item> = s.get("/api/search", [("q", words)])
                async let b: Both = s.get("/api/inside", [("q", words)])
                (items, inside, within) = try await (a.items, b.items, b.files ?? [])
                done = words
            } catch { model.oops(error) }
        }
    }
    private func passage(_ f: Found) -> some View {
        HStack(alignment: .top, spacing: 13) {
            Tile(item: f.item)
            VStack(alignment: .leading, spacing: 3) {
                Text(f.item.title).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong).lineLimit(2).truncationMode(.middle)
                if let n = f.page { Text("Page \(n)").font(.jakarta(12.5, .semibold)).foregroundStyle(Color.accentText) }
                Text(marked(f.text)).font(.jakarta(13)).foregroundStyle(Color.muted).lineLimit(3)
            }
            Spacer(minLength: 0)
        }.contentShape(Rectangle())
    }
    /// What was found stands between two signs that never are in a text.
    private func marked(_ t: String) -> AttributedString {
        var out = AttributedString(), on = false
        for part in t.split(omittingEmptySubsequences: false, whereSeparator: { $0 == "\u{02}" || $0 == "\u{03}" }) {
            var a = AttributedString(String(part))
            if on { a.font = .jakarta(13, .bold); a.foregroundColor = .accentText }
            out += a
            on.toggle()
        }
        return out
    }
}
