import SwiftUI

struct RootView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.horizontalSizeClass) private var width

    var body: some View {
        @Bindable var model = model
        Group {
            if model.server == nil { SignInView() } else { tabs }
        }
        .sheet(item: $model.pairing) { PairView(pairing: $0) }
        .environment(\.server, model.server)
    }

    private var tabs: some View {
        @Bindable var model = model
        return TabView(selection: $model.tab) {
            page(.home, "Home", "house") { HomeView() }
            page(.files, "Files", "folder") { FilesHome() }
            page(.docs, "Documents", "doc.text") { DocsView() }
            page(.servers, "Servers", "server.rack") { RemotesView() }
            page(.more, "More", "ellipsis") { MoreView() }
        }
        .sidebar()
        .fullScreenCover(item: $model.viewing) { ViewerView(viewing: $0) }
        .sheet(item: $model.sharing) { ShareView(draft: $0) }
    }
    private func page(_ t: TabName, _ name: LocalizedStringKey, _ symbol: String, @ViewBuilder _ root: @escaping () -> some View) -> some View {
        Pages(tab: t) { root() }.tabItem { Label(name, systemImage: symbol) }.tag(t)
    }
}

private extension View {
    /// On an iPad the tabs become a sidebar, as on the website.
    @ViewBuilder func sidebar() -> some View { if #available(iOS 18, *) { tabViewStyle(.sidebarAdaptable) } else { self } }
}

/// One tab with its pages. The uploads lie over the bottom of each.
struct Pages<Root: View>: View {
    @Environment(AppModel.self) private var model
    let tab: TabName
    @ViewBuilder let root: () -> Root
    var body: some View {
        NavigationStack(path: model.path(tab)) {
            root().navigationDestination(for: Route.self) { r in
                switch r {
                case .folder(let p): FolderView(place: p)
                case .page(let p): PageView(place: p)
                case .shares: SharesView()
                case .trash: TrashView()
                case .favorites: ListView(title: "Favorites", address: "/api/favorites", symbol: "star", nothing: "No favorites yet", text: "Choose “Favorite” in the menu of a file or folder, and it is always close by.")
                case .recent: ListView(title: "Recent", address: "/api/recent", symbol: "clock", nothing: "Nothing new", text: "What is uploaded shows up here.")
                case .kept: KeptView()
                case .keptIn(let i): KeptView(inside: i)
                case .settings: SettingsView()
                case .versions(let i): VersionsView(item: i)
                case .web(let to, let title): WebPage(to: to, title: title)
                case .remote(let id, let path): RemoteFolder(id: id, path: path)
                }
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) { VStack(spacing: 0) { AwayBar(); UploadsBar() }.animation(.snappy, value: model.away) }
    }
}

/// Nothing here, or something went wrong.
struct EmptyNote: View {
    let symbol: String, title: String
    var text = ""
    var again: (() -> Void)?
    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: symbol).font(.system(size: 34, weight: .medium)).foregroundStyle(Color.accentText).frame(width: 76, height: 76).background(Circle().fill(Color.accent.opacity(0.12)))
            Text(title).font(.jakarta(19, .heavy)).foregroundStyle(Color.strong)
            if !text.isEmpty { Text(text).font(.jakarta(14.5)).foregroundStyle(Color.muted) }
            if let again { Button("Try again", action: again).buttonStyle(GlassPill(large: false)).padding(.top, 6) }
        }
        .multilineTextAlignment(.center).padding(28).frame(maxWidth: 420).frame(maxWidth: .infinity)
    }
}
