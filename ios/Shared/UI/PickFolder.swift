import SwiftUI

private struct ServerKey: EnvironmentKey { static let defaultValue: Server? = nil }
extension EnvironmentValues { var server: Server? { get { self[ServerKey.self] } set { self[ServerKey.self] = newValue } } }

/// Choosing a folder: for moving something, for what comes from other apps, for what comes from a server.
struct PickFolder: View {
    @Environment(\.dismiss) private var dismiss
    let title: String, yes: String
    var from: Place = .mine
    var not: Set<String> = []
    let done: (Place) -> Void
    @Environment(\.server) private var server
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
                PickLevel(place: p, not: not, yes: yes, server: server) { done(p); dismiss() }.toolbar { ToolbarItem(placement: .primaryAction) { Button("Cancel") { dismiss() } } }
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
