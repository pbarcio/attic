import SwiftUI

/// What can be done with a thing, wherever it stands.
struct ItemMenu: View {
    @Environment(AppModel.self) private var model
    @Environment(Kept.self) private var kept
    let item: Item
    let more: (ItemAction) -> Void
    var body: some View {
        Button("Share a link", systemImage: "link") { model.sharing = ShareDraft(items: [item]) }
        if !item.folder { Button("Send a copy", systemImage: "square.and.arrow.up") { more(.send(item)) } }
        Button(kept.has(item) ? "Remove from this device" : "Keep on this device", systemImage: kept.has(item) ? "xmark.circle" : "arrow.down.circle") { kept.flip(item) }
        Button(item.star ? "No favorite any more" : "Favorite", systemImage: item.star ? "star.slash" : "star") {
            model.act { struct Q: Encodable { var space: String, path: String, on: Bool }; try await model.server?.tell("POST", "/api/favorites", Q(space: item.space, path: item.path, on: !item.star)); model.changed() }
        }
        Divider()
        Button("Rename", systemImage: "pencil") { more(.rename(item)) }
        Button("Move", systemImage: "folder") { more(.move([item])) }
        if !item.folder { Button(item.versions > 0 ? "Earlier versions (\(item.versions))" : "Earlier versions", systemImage: "clock.arrow.circlepath") { model.go(.versions(item)) } }
        Button("Copy", systemImage: "doc.on.doc") { model.act { let _: Paths = try await model.server!.send("POST", "/api/copy", Things(items: [item.place], to: item.place.up)); model.changed() } }
        Divider()
        Button("Throw away", systemImage: "trash", role: .destructive) { model.trash([item]) }
    }
}
enum ItemAction: Identifiable {
    case rename(Item), move([Item]), send(Item)
    var id: String { switch self { case .rename(let i): "r\(i.id)"; case .move(let l): "m\(l.map(\.id))"; case .send(let i): "s\(i.id)" } }
}

extension AppModel {
    func trash(_ items: [Item]) {
        guard let server else { return }
        act {
            let gone: IDs = try await server.send("POST", "/api/trash", Things(items: items.map(\.place)))
            self.changed()
            self.toast(items.count == 1 ? "“\(Say.brief(items[0].title))” is in the trash" : "\(Say.many(items.count, "thing")) are in the trash", undo: {
                self.act { try await server.tell("POST", "/api/trash/restore", gone); self.changed() }
            })
        }
    }
}

/// The windows that belong to the menu: renaming, moving, sending.
struct Actions: ViewModifier {
    @Environment(AppModel.self) private var model
    @Binding var action: ItemAction?
    @State private var name = ""
    @State private var renaming: Item?
    @State private var moving: [Item]?
    @State private var sending: URL?
    func body(content: Content) -> some View {
        content
            .onChange(of: action?.id) {
                switch action {
                case .rename(let i): name = i.title; renaming = i
                case .move(let l): moving = l
                case .send(let i): model.act { model.toast("Getting “\(Say.brief(i.name))” …"); sending = try await model.kept.local(i) }
                case nil: return
                }
                action = nil
            }
            .alert("Rename", isPresented: Binding { renaming != nil } set: { if !$0 { renaming = nil } }, presenting: renaming) { i in
                TextField("Name", text: $name).autocorrectionDisabled()
                Button("Cancel", role: .cancel) {}
                Button("Rename") {
                    let new = i.isPage ? name + ".md" : name
                    if new != i.name, !name.isEmpty { model.act { let _: Paths = try await model.server!.send("POST", "/api/move", Things(items: [i.place], to: i.place.up, name: new)); model.changed() } }
                }
            }
            .sheet(isPresented: Binding { moving != nil } set: { if !$0 { moving = nil } }) {
                if let list = moving {
                    PickFolder(title: list.count == 1 ? "Move “\(Say.brief(list[0].title, 24))”" : "Move \(Say.many(list.count, "thing"))", yes: "Move here", from: list[0].place.up, not: Set(list.filter(\.folder).map(\.id))) { to in
                        model.act { let _: Paths = try await model.server!.send("POST", "/api/move", Things(items: list.map(\.place), to: to)); model.changed(); model.toast("Moved to \(Say.brief(to.name))") }
                    }
                }
            }
            .sheet(isPresented: Binding { sending != nil } set: { if !$0 { sending = nil } }) { if let u = sending { ShareSheet(items: [u]).presentationDetents([.medium, .large]) } }
    }
}

struct ShareSheet: UIViewControllerRepresentable {
    let items: [Any]
    func makeUIViewController(context: Context) -> UIActivityViewController { UIActivityViewController(activityItems: items, applicationActivities: nil) }
    func updateUIViewController(_: UIActivityViewController, context: Context) {}
}

enum Order: String, CaseIterable { case name = "Name", time = "Newest first", size = "Largest first" }

/// Things under each other or side by side, with everything one can do with them.
struct Listing: View {
    @Environment(AppModel.self) private var model
    let items: [Item]
    var place = false
    let reload: () async -> Void
    @AppStorage("grid") private var grid = false
    @State private var action: ItemAction?
    @State private var chosen: Set<String> = []
    @Environment(\.editMode) private var edit
    private var picked: [Item] { items.filter { chosen.contains($0.id) } }
    var body: some View {
        Group {
            if grid, edit?.wrappedValue.isEditing != true {
                ScrollView {
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 150, maximum: 230), spacing: 14, alignment: .top)], spacing: 18) {
                        ForEach(items) { i in
                            Button { model.open(i, in: items) } label: { GridCell(item: i) }.buttonStyle(.plain).contextMenu { ItemMenu(item: i) { action = $0 } }
                        }
                    }
                    .padding(16)
                }
            } else {
                List(selection: $chosen) {
                    ForEach(items) { i in
                        HStack(spacing: 4) {
                            Button { model.open(i, in: items) } label: { ItemRow(item: i, place: place) }.buttonStyle(.plain)
                            if edit?.wrappedValue.isEditing != true {
                                Menu { ItemMenu(item: i) { action = $0 } } label: { Image(systemName: "ellipsis").foregroundStyle(Color.muted).frame(width: 36, height: 40).contentShape(Rectangle()) }.accessibilityLabel("What to do with \(i.title)")
                            }
                        }
                        .listRowBackground(Color.panel).listRowSeparatorTint(Color.line).listRowInsets(EdgeInsets(top: 6, leading: 14, bottom: 6, trailing: 8))
                        .alignmentGuide(.listRowSeparatorLeading) { _ in 53 }
                        .contextMenu { ItemMenu(item: i) { action = $0 } }
                        .swipeActions(edge: .trailing) { Button("Throw away", systemImage: "trash", role: .destructive) { model.trash([i]) }; Button("Link", systemImage: "link") { model.sharing = ShareDraft(items: [i]) }.tint(Color.accentColor) }
                    }
                }
                .listStyle(.insetGrouped)
            }
        }
        .canvas()
        .refreshable { await reload() }
        .modifier(Actions(action: $action))
        .toolbar {
            if edit?.wrappedValue.isEditing == true {
                ToolbarItemGroup(placement: .bottomBar) {
                    Button("Link", systemImage: "link") { model.sharing = ShareDraft(items: picked); stop() }.disabled(chosen.isEmpty)
                    Spacer()
                    Button("Move", systemImage: "folder") { action = .move(picked); stop() }.disabled(chosen.isEmpty)
                    Spacer()
                    Text(chosen.isEmpty ? "Choose something" : "\(chosen.count) chosen").font(.jakarta(13, .semibold))
                    Spacer()
                    Button("Keep on this device", systemImage: "arrow.down.circle") { for i in picked where !model.kept.has(i) { model.kept.flip(i) }; stop() }.disabled(chosen.isEmpty)
                    Spacer()
                    Button("Throw away", systemImage: "trash", role: .destructive) { model.trash(picked); stop() }.disabled(chosen.isEmpty)
                }
            }
        }
    }
    private func stop() { chosen = []; edit?.wrappedValue = .inactive }
}

struct FilesHome: View {
    @Environment(AppModel.self) private var model
    var body: some View {
        List {
            Section {
                place(.mine, "My files", "folder", "Only you see these")
                place(.shared, "Shared", "person.2", "Everybody who lives here sees these")
            }
            Section {
                line("Favorites", "star", .favorites); line("Recent", "clock", .recent); line("On this device", "arrow.down.circle", .kept); line("Trash", "trash", .trash)
            }
            if let m = model.me {
                Section { VStack(alignment: .leading, spacing: 8) {
                    HStack { Text("\(Say.size(m.used)) used"); Spacer(); Text("\(Say.size(max(0, m.quota > 0 ? m.quota - m.used : m.free))) free") }.font(.jakarta(13, .medium)).foregroundStyle(Color.muted)
                    GradientBar(value: Double(m.used) / Double(max(1, m.quota > 0 ? m.quota : m.used + m.free)))
                }.padding(.vertical, 6).listRowBackground(Color.panel) }
            }
        }
        .listStyle(.insetGrouped).canvas().navigationTitle("Files").toolbar { ToolbarItem(placement: .primaryAction) { AddMenu(to: .mine) } }
    }
    private func place(_ p: Place, _ name: String, _ symbol: String, _ said: String) -> some View {
        NavigationLink(value: Route.folder(p)) {
            HStack(spacing: 13) {
                Image(systemName: symbol).font(.system(size: 18, weight: .medium)).foregroundStyle(.white).frame(width: 42, height: 42).background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(LinearGradient(colors: Kind.folder.colors, startPoint: .topLeading, endPoint: .bottomTrailing)))
                VStack(alignment: .leading, spacing: 2) { Text(name).font(.jakarta(16, .bold)).foregroundStyle(Color.strong); Text(said).font(.jakarta(12.5)).foregroundStyle(Color.muted) }
            }.padding(.vertical, 4)
        }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
    }
    private func line(_ name: String, _ symbol: String, _ r: Route) -> some View {
        NavigationLink(value: r) { Label { Text(name).font(.jakarta(15.5, .semibold)).foregroundStyle(Color.strong) } icon: { Image(systemName: symbol).foregroundStyle(Color.accentText) } }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
    }
}

struct FolderView: View {
    @Environment(AppModel.self) private var model
    let place: Place
    @State private var items: [Item]?
    @State private var wrong: String?
    @AppStorage("grid") private var grid = false
    @AppStorage("order") private var order = Order.name
    @State private var edit: EditMode = .inactive
    var body: some View {
        Group {
            if let items {
                if items.isEmpty {
                    ScrollView { EmptyNote(symbol: "folder", title: "Nothing in here yet", text: "The plus at the top puts something in.").padding(.top, 60) }.refreshable { await load() }.canvas()
                } else { Listing(items: sorted(items), reload: load) }
            } else if let wrong { ScrollView { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, text: "What you keep on this device is there without a connection, under More.", again: { Task { await load() } }).padding(.top, 60) }.canvas() } else { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.canvas) }
        }
        .environment(\.editMode, $edit)
        .navigationTitle(place.name).navigationBarTitleDisplayMode(place.path.isEmpty ? .large : .inline)
        .toolbar {
            ToolbarItem(placement: .primaryAction) { AddMenu(to: place) }
            ToolbarItem(placement: .primaryAction) {
                if edit.isEditing { Button("Done") { edit = .inactive }.font(.jakarta(15, .bold)) } else {
                    Menu {
                        Button("Choose several", systemImage: "checkmark.circle") { edit = .active }
                        Picker("Look", selection: $grid) { Label("List", systemImage: "list.bullet").tag(false); Label("Pictures", systemImage: "square.grid.2x2").tag(true) }
                        Picker("Order", selection: $order) { ForEach(Order.allCases, id: \.self) { Text($0.rawValue).tag($0) } }
                    } label: { Image(systemName: "ellipsis.circle") }.accessibilityLabel("Look and order")
                }
            }
        }
        .toolbar(edit.isEditing ? .hidden : .automatic, for: .tabBar)
        .task(id: model.changes) { await load() }
        .dropDestination(for: URL.self) { urls, _ in model.uploads.add(urls.filter(\.isFileURL).map { .init(file: $0, name: $0.lastPathComponent, ours: false) }, to: place); return true }
    }
    private func load() async {
        guard let s = model.server else { return }
        do { items = try await (s.get("/api/files", place.query) as Items<Item>).items; wrong = nil } catch {
            let t = Trouble.of(error)
            if t.code == "cancelled" { return }
            if t.code == "signin" { model.oops(error) } else if items == nil || t.code == "gone" { items = nil; wrong = t.localizedDescription } else { model.oops(error) }
        }
    }
    private func sorted(_ l: [Item]) -> [Item] {
        l.sorted { a, b in
            if a.folder != b.folder { return a.folder }
            return switch order { case .time where a.time != b.time: a.time > b.time; case .size where a.size != b.size && !a.folder: a.size > b.size; default: a.name.localizedStandardCompare(b.name) == .orderedAscending }
        }
    }
}

/// Favorites, and what is new.
struct ListView: View {
    @Environment(AppModel.self) private var model
    let title: LocalizedStringKey, address: String, symbol: String, nothing: String, text: String
    @State private var items: [Item]?
    @State private var wrong: String?
    var body: some View {
        Group {
            if let items, !items.isEmpty { Listing(items: items, place: true, reload: load) } else {
                ScrollView { Group { if items != nil { EmptyNote(symbol: symbol, title: nothing, text: text) } else if let wrong { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, again: { Task { await load() } }) } else { ProgressView() } }.padding(.top, 60).frame(maxWidth: .infinity) }.canvas()
            }
        }
        .navigationTitle(title).navigationBarTitleDisplayMode(.inline).task(id: model.changes) { await load() }
    }
    private func load() async {
        guard let s = model.server else { return }
        do { items = try await (s.get(address) as Items<Item>).items } catch { let t = Trouble.of(error); if t.code == "signin" { model.oops(error) } else if t.code != "cancelled" { wrong = t.localizedDescription } }
    }
}

/// Choosing a folder: for moving something, for what comes from other apps, for what comes from a server.
struct PickFolder: View {
    @Environment(\.dismiss) private var dismiss
    let title: String, yes: String
    var from: Place = .mine
    var not: Set<String> = []
    var server: Server?
    let done: (Place) -> Void
    @Environment(AppModel.self) private var model: AppModel?
    @State private var path: [Place] = []
    var body: some View {
        NavigationStack(path: $path) {
            List {
                NavigationLink(value: Place.mine) { Label("My files", systemImage: "folder") }.listRowBackground(Color.panel)
                NavigationLink(value: Place.shared) { Label("Shared", systemImage: "person.2") }.listRowBackground(Color.panel)
            }
            .font(.jakarta(15.5, .semibold)).canvas().navigationTitle(title).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
            .navigationDestination(for: Place.self) { p in
                PickLevel(place: p, not: not, yes: yes, server: server ?? model?.server) { done(p); dismiss() }.toolbar { ToolbarItem(placement: .primaryAction) { Button("Cancel") { dismiss() } } }
            }
        }
        .onAppear { if path.isEmpty { var p = from, all = [p]; while !p.path.isEmpty { p = p.up; all.insert(p, at: 0) }; path = all } }
    }
}
private struct PickLevel: View {
    let place: Place, not: Set<String>, yes: String, server: Server?
    let choose: () -> Void
    @State private var folders: [Item]?
    @State private var wrong: String?
    @State private var naming = false
    @State private var name = ""
    var body: some View {
        List {
            if let folders {
                if folders.isEmpty { Text("No folders in here").foregroundStyle(Color.muted).listRowBackground(Color.panel) }
                ForEach(folders) { f in NavigationLink(value: f.place) { HStack(spacing: 12) { FolderTile(); Text(f.name).font(.jakarta(15, .semibold)) } }.disabled(not.contains(f.id)).listRowBackground(Color.panel) }
            } else if let wrong { Text(wrong).foregroundStyle(Color.bad).listRowBackground(Color.panel) } else { ProgressView().listRowBackground(Color.panel) }
        }
        .canvas().navigationTitle(place.name).navigationBarTitleDisplayMode(.inline)
        .safeAreaInset(edge: .bottom) {
            HStack { Button { name = ""; naming = true } label: { Label("New folder", systemImage: "folder.badge.plus") }.buttonStyle(GlassPill()); Button { choose() } label: { Text(yes).frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()) }.padding(16).background(.bar)
        }
        .task { await load() }
        .alert("New folder", isPresented: $naming) {
            TextField("Name", text: $name)
            Button("Cancel", role: .cancel) {}
            Button("Make it") { Task { do { let _: OnePath = try await server!.send("POST", "/api/folders", NewFolder(space: place.space, path: place.path, name: name)); await load() } catch { wrong = Trouble.of(error).localizedDescription } } }
        }
    }
    private func load() async {
        guard let server else { return }
        do { folders = try await (server.get("/api/files", place.query) as Items<Item>).items.filter(\.folder).sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending } } catch { wrong = Trouble.of(error).localizedDescription }
    }
}
struct FolderTile: View { var body: some View { Image(systemName: "folder").font(.system(size: 14, weight: .medium)).foregroundStyle(.white).frame(width: 32, height: 32).background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(LinearGradient(colors: Kind.folder.colors, startPoint: .topLeading, endPoint: .bottomTrailing))) } }
struct NewFolder: Encodable { var space: String, path: String, name: String }

struct VersionsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    struct Version: Decodable, Identifiable, Sendable { var id: String, size: Int64, time: Int64, at: Int64, by: String }
    let item: Item
    @State private var list: [Version]?
    @State private var asked: Version?
    var body: some View {
        List {
            if let list {
                if list.isEmpty { Text("There are none. One is kept whenever this file is replaced.").foregroundStyle(Color.muted).listRowBackground(Color.panel) }
                ForEach(list) { v in
                    HStack { VStack(alignment: .leading, spacing: 2) { Text(Say.exact(v.time)).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong); Text("\(Say.size(v.size)) · replaced \(Say.when(v.at).lowercased())\(v.by.isEmpty ? "" : " by \(v.by)")").font(.jakarta(12.5)).foregroundStyle(Color.muted) }; Spacer(); Button("Bring back") { asked = v }.buttonStyle(GlassPill(large: false)) }.listRowBackground(Color.panel)
                }
            } else { ProgressView().listRowBackground(Color.panel) }
        }
        .canvas().navigationTitle("Earlier versions").navigationBarTitleDisplayMode(.inline)
        .task { do { list = try await (model.server!.get("/api/versions", item.place.query) as Items<Version>).items } catch { model.oops(error) } }
        .confirmationDialog("Bring this version back?", isPresented: Binding { asked != nil } set: { if !$0 { asked = nil } }, titleVisibility: .visible, presenting: asked) { v in
            Button("Bring it back") { model.act { try await model.server!.tell("POST", "/api/versions/\(v.id)/restore"); model.changed(); model.toast("It is back. What was there is an earlier version now."); dismiss() } }
        } message: { _ in Text("What is there now becomes an earlier version. Nothing is lost.") }
    }
}

struct TrashView: View {
    @Environment(AppModel.self) private var model
    struct Gone: Decodable, Identifiable, Sendable { var id: String, space: String, path: String, name: String, folder: Bool, size: Int64, at: Int64, by: String, until: Int64 }
    @State private var list: [Gone]?
    var body: some View {
        List {
            if let list, !list.isEmpty {
                Section {
                    ForEach(list) { g in
                        HStack(spacing: 4) {
                            ItemRow(item: Item(space: g.space, path: g.path, name: g.name, folder: g.folder, size: g.size), said: "\(Say.size(g.size)) · \(Say.many(max(0, Int((Double(g.until) - Date.now.timeIntervalSince1970) / 86400) + 1), "day")) left\(g.space == "shared" ? " · \(g.by)" : "")", far: true)
                            Button("Bring back") { model.act { try await model.server!.tell("POST", "/api/trash/restore", IDs(ids: [g.id])); model.changed(); model.toast("“\(Say.brief(g.name))” is back") } }.buttonStyle(GlassPill(large: false))
                        }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
                    }
                } footer: { Text("Everything is deleted for good after 30 days. The trash is emptied on the website, where Attic asks for your passkey first.").font(.jakarta(12.5)) }
            } else if list != nil { EmptyNote(symbol: "trash", title: "The trash is empty", text: "What you delete stays here for 30 days.").listRowBackground(Color.clear) } else { ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear) }
        }
        .canvas().navigationTitle("Trash").navigationBarTitleDisplayMode(.inline).refreshable { await load() }.task(id: model.changes) { await load() }
    }
    private func load() async { do { list = try await (model.server!.get("/api/trash") as Items<Gone>).items } catch { model.oops(error) } }
}
