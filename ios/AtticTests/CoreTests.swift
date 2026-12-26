import XCTest
@testable import Attic

final class CoreTests: XCTestCase {
    func testAddress() {
        XCTAssertEqual(Door.address(" attic.example.com "), URL(string: "https://attic.example.com"))
        XCTAssertEqual(Door.address("http://10.0.0.2:8080/#/files"), URL(string: "http://10.0.0.2:8080"))
        XCTAssertNil(Door.address("ftp://x"))
        XCTAssertNil(Door.address(""))
        func all(_ s: String) -> [String] { Door.addresses(s).map(\.absoluteString) }
        XCTAssertEqual(all("attic.example.com"), ["https://attic.example.com"])
        XCTAssertEqual(all("192.168.1.10"), ["http://192.168.1.10:8080", "http://192.168.1.10", "https://192.168.1.10"])
        XCTAssertEqual(all("tower.local:8085"), ["http://tower.local:8085", "https://tower.local:8085"])
        XCTAssertEqual(all("Tower").first, "http://Tower:8080")
        XCTAssertEqual(all("https://192.168.1.10"), ["https://192.168.1.10"])
        XCTAssertEqual(all("8.8.8.8"), ["https://8.8.8.8"])
        XCTAssertEqual(all("172.32.0.1"), ["https://172.32.0.1"])
        XCTAssertEqual(all(""), [])
    }
    func testQuery() {
        let u = Server.url(URL(string: "https://a.example")!, "/api/files", [("path", "Köln & Bonn/50% + x;y.txt")])
        XCTAssertEqual(u.absoluteString, "https://a.example/api/files?path=K%C3%B6ln%20%26%20Bonn%2F50%25%20%2B%20x%3By.txt")
    }
    func testItem() throws {
        let i = try JSONDecoder().decode(Item.self, from: Data(#"{"space":"mine","path":"Documents/Plan.md","name":"Plan.md","size":3,"time":1}"#.utf8))
        XCTAssertTrue(i.isPage)
        XCTAssertEqual(i.title, "Plan")
        XCTAssertEqual(i.whereabouts, "My files / Documents")
        XCTAssertEqual(Kind(i), .page)
    }
    func testWords() { XCTAssertEqual(Trouble(code: "gone").localizedDescription, "It isn’t there any more."); XCTAssertEqual(Trouble(code: "?").localizedDescription, "Something went wrong.") }
    func testSizes() { XCTAssertEqual(Say.size(999), "999 B"); XCTAssertEqual(Say.size(1_500), "1.5 KB"); XCTAssertEqual(Say.size(999_950), "1.0 MB"); XCTAssertEqual(Say.size(52_428_800), "52 MB") }
    func testLinksInPages() {
        let p = Place(space: "mine", path: "Documents/House/Garden.md")
        XCTAssertEqual(PageText.beside(p, "Garden/Watering%20%C3%BC.md")?.path, "Documents/House/Garden/Watering ü.md")
        XCTAssertEqual(PageText.beside(p, "../Plan.md")?.path, "Documents/Plan.md")
        XCTAssertNil(PageText.beside(p, "../../../x.md"))
    }
    func testPairing() {
        XCTAssertEqual(Pairing(URLComponents(string: "attic://pair?server=https%3A%2F%2Fa.example&code=x")!)?.address.host(), "a.example")
        XCTAssertNil(Pairing(URLComponents(string: "https://pair?server=https%3A%2F%2Fa.example&code=x")!))
        XCTAssertNil(Pairing(URLComponents(string: "attic://pair?server=javascript%3Aalert&code=x")!))
    }
}

/// What the Files app is told: it must never lose sight of a thing, and never hear of one twice under two names.
final class StoreTests: XCTestCase {
    private var file = URL.temporaryDirectory.appending(path: "store.db"), store: Store!
    override func setUpWithError() throws { file = URL.temporaryDirectory.appending(path: "store-\(UUID().uuidString).db"); store = try Store(file) }
    private let mine = Store.roots[0], shared = Store.roots[1]
    private func item(_ path: String, folder: Bool = false, size: Int64 = 1, time: Int64 = 1) -> Item { Item(space: "mine", path: path, name: (path as NSString).lastPathComponent, folder: folder, size: size, time: time) }
    private func sync(_ r: Store.Row, _ i: [Item]) throws { XCTAssertTrue(try store.sync(r, i, asked: store.writes)) }

    func testNothingNewIsNothingNew() throws {
        let list = [item("a.txt"), item("Reports", folder: true, time: 5), item("ünï ‘x’ 😀.pdf")]
        try sync(mine, list)
        XCTAssertEqual(Set(try store.children("mine").map(\.name)), ["a.txt", "Reports", "ünï ‘x’ 😀.pdf"])
        let n = try store.last()
        try sync(mine, [item("a.txt"), item("Reports", folder: true, time: 9), item("ünï ‘x’ 😀.pdf")]) // a folder's time says nothing
        XCTAssertEqual(try store.last(), n)
        XCTAssertEqual(try store.since(n, in: nil)?.now.count, 0)
    }
    func testChangesHaveOneName() throws {
        try sync(mine, [item("a.txt"), item("b.txt"), item("c.txt")])
        let a = try XCTUnwrap(store.row(Place(space: "mine", path: "a.txt"))), b = try XCTUnwrap(store.row(Place(space: "mine", path: "b.txt"))), n = try store.last()
        try sync(mine, [item("a.txt", size: 2, time: 3), item("c.txt"), item("d.txt")])
        let c = try XCTUnwrap(store.since(n, in: "mine"))
        XCTAssertEqual(Set(c.now.map(\.name)), ["a.txt", "d.txt"])
        XCTAssertEqual(c.now.first { $0.name == "a.txt" }?.id, a.id)
        XCTAssertEqual(c.gone, [b.id])
        XCTAssertEqual(c.last, try store.last())
    }
    func testMovingAFolderKeepsWhatIsInIt() throws {
        try sync(mine, [item("Reports", folder: true), item("Old", folder: true)])
        let r = try XCTUnwrap(store.row(Place(space: "mine", path: "Reports"))), old = try XCTUnwrap(store.row(Place(space: "mine", path: "Old")))
        try sync(r, [item("Reports/2026", folder: true), item("Reports/%_.txt")])
        let year = try XCTUnwrap(store.row(Place(space: "mine", path: "Reports/2026")))
        try sync(year, [item("Reports/2026/May.pdf")])
        let may = try XCTUnwrap(store.row(Place(space: "mine", path: "Reports/2026/May.pdf"))), n = try store.last()
        let now = try store.moved(r, to: old, path: "Old/Reports 2")
        XCTAssertEqual([now.id, now.parent, now.name], [r.id, old.id, "Reports 2"])
        XCTAssertEqual(try store.row(may.id)?.path, "Old/Reports 2/2026/May.pdf")
        XCTAssertEqual(try store.row(may.id)?.parent, year.id)
        let c = try XCTUnwrap(store.since(n, in: "mine"))
        XCTAssertTrue(c.gone.isEmpty) // moved, not gone
        XCTAssertEqual(c.now.first { $0.id == r.id }?.parent, old.id)
        // and into the other half of Attic
        _ = try store.moved(now, to: shared, path: "Reports")
        XCTAssertEqual(try store.row(may.id)?.place, Place(space: "shared", path: "Reports/2026/May.pdf"))
    }
    func testAFolderGoesWithAllThatIsInIt() throws {
        try sync(mine, [item("A", folder: true), item("AB", folder: true)])
        let a = try XCTUnwrap(store.row(Place(space: "mine", path: "A"))), ab = try XCTUnwrap(store.row(Place(space: "mine", path: "AB")))
        try sync(a, [item("A/x.txt")])
        try sync(ab, [item("AB/y.txt")])
        let n = try store.last()
        try store.removed(a)
        XCTAssertEqual(try store.since(n, in: nil)?.gone.count, 2)
        XCTAssertNotNil(try store.row(Place(space: "mine", path: "AB/y.txt")))
    }
    func testAListFromBeforeIsNotBelieved() throws {
        try sync(mine, [])
        let asked = store.writes
        let new = try store.added(.init(id: "n", parent: "mine", space: "mine", path: "new.txt", name: "new.txt", folder: false, size: 1, time: 1))
        XCTAssertFalse(try store.sync(mine, [], asked: asked)) // the server was asked before the file was there
        XCTAssertEqual(try store.row(new.id)?.name, "new.txt")
        // sent once more, as a newer version: still the same thing
        XCTAssertEqual(try store.added(.init(id: "other", parent: "mine", space: "mine", path: "new.txt", name: "new.txt", folder: false, size: 2, time: 2)).id, "n")
    }
    func testAFileInPlaceOfAFolder() throws {
        try sync(mine, [item("x", folder: true)])
        let was = try XCTUnwrap(store.row(Place(space: "mine", path: "x"))), n = try store.last()
        try sync(mine, [item("x")])
        XCTAssertEqual(try store.since(n, in: nil)?.gone, [was.id])
        XCTAssertNotEqual(try store.row(Place(space: "mine", path: "x"))?.id, was.id)
    }
    /// Among the shared things is what one other person shares: a space of its own, and perhaps the name of something that is there already.
    func testWhatOthersShare() throws {
        func of(_ by: String, _ space: String, _ path: String, folder: Bool = true, look: Bool = false) -> Item { var i = Item(space: space, path: path, name: (path as NSString).lastPathComponent, folder: folder, size: 1, time: 1); (i.by, i.look, i.root) = (by, look, true); return i }
        let ours = Item(space: "shared", path: "House", name: "House", folder: true, size: 0, time: 1)
        try sync(shared, [of("Kim", "with-7", "House"), ours, of("Kim", "with-9", "House"), of("Alex", "with-8", "plan.txt", folder: false, look: true)])
        XCTAssertEqual(Set(try store.children("shared").map(\.name)), ["House", "House (Kim)", "House (Kim) 9", "plan (Alex).txt"])
        let kims = try XCTUnwrap(store.row(Place(space: "with-7", path: "House"))), here = try XCTUnwrap(store.row(ours.place)), n = try store.last()
        XCTAssertNotEqual(kims.id, here.id)
        XCTAssertEqual(kims.place, Place(space: "with-7", path: "House"))
        XCTAssertEqual(try store.row(Place(space: "with-8", path: "plan.txt"))?.look, true)
        try sync(shared, [ours, of("Kim", "with-7", "House"), of("Kim", "with-9", "House"), of("Alex", "with-8", "plan.txt", folder: false, look: true)])
        XCTAssertEqual(try store.last(), n) // the same in another order is nothing new
        try sync(shared, [ours, of("Kim", "with-7", "House", look: true)]) // only to be looked at from now on, and the others are gone
        XCTAssertEqual(try store.since(n, in: "shared")?.now.map(\.id), [kims.id])
        XCTAssertEqual(try store.since(n, in: "shared")?.gone.count, 2)
        XCTAssertEqual(kims.place.up, .shared)
        XCTAssertEqual(Place(space: "with-7", path: "House/a/b.txt").up, Place(space: "with-7", path: "House/a"))
        XCTAssertEqual(Place(space: "with-7", path: "Documents/Plan.md").up, .shared)
    }
    func testItRemembers() throws {
        try sync(mine, [item("a.txt")])
        let id = try store.row(Place(space: "mine", path: "a.txt"))?.id, mark = store.mark, n = try store.last()
        store = nil
        store = try Store(file)
        XCTAssertEqual(try store.row(Place(space: "mine", path: "a.txt"))?.id, id)
        XCTAssertEqual(store.mark, mark)
        XCTAssertEqual(try store.last(), n)
        XCTAssertNil(try store.since(n + 5, in: nil)) // a number from another book
    }
}

/// Sharing with people on the same Attic, and changing a link.
final class SharingTests: XCTestCase {
    func testWhatIsInASharedThing() {
        for (thing, path, yes) in [("House", "House", true), ("House", "House/a/b.txt", true), ("House", "Houses/a.txt", false), ("House", "house", false), ("Documents/Plan.md", "Documents/Plan/Costs.md", true), ("Documents/Plan.md", "Documents/Plan", true),
                                   ("Documents/Plan.md", "Documents/Plan B.md", false), ("a.txt", "a", false), ("House/Garden", "House", false)] { XCTAssertEqual(Place.holds(thing, path), yes, "\(thing), \(path)") }
    }
    func testWhoSeesWhat() throws {
        let a = try JSONDecoder().decode(Around.self, from: Data(#"{"with":[{"space":"with-7","path":"House","name":"House","folder":true,"by":"Kim","look":true,"root":true}],"mine":[{"id":3,"space":"mine","path":"Documents/Plan.md","name":"Plan.md","folder":false,"gone":false,"people":[{"id":2,"name":"Kim","change":true}]}],"people":[{"id":2,"name":"Kim"}]}"#.utf8))
        XCTAssertEqual(a.mine[0].item.title, "Plan")
        XCTAssertEqual(a.mine[0].facts, "With Kim · can change it")
        XCTAssertTrue(a.with[0].root && a.with[0].look)
        var o = a.mine[0]
        o.people = [.init(id: 2, name: "Kim", change: false), .init(id: 3, name: "Alex", change: true), .init(id: 4, name: "Jo", change: false)]
        XCTAssertEqual(o.facts, "Alex can change it · Kim and Jo can look")
        XCTAssertEqual(Say.names(["Kim", "Alex", "Jo"]), "Kim, Alex and Jo")
        XCTAssertEqual(Say.names(["Kim", "Alex", "Jo", "Sam"]), "4 people")
        XCTAssertEqual(Say.names([]), "")
    }
}
