import SwiftUI

struct RemotesView: View { var body: some View { EmptyNote(symbol: "server.rack", title: "Servers").canvas().navigationTitle("Servers") } }
struct RemoteFolder: View { let id: UUID, path: String; var body: some View { Text(path) } }
