import XCTest
@testable import Attic

final class CoreTests: XCTestCase {
    func testAddress() {
        XCTAssertEqual(Door.address(" attic.example.com "), URL(string: "https://attic.example.com"))
        XCTAssertEqual(Door.address("http://10.0.0.2:8080/#/files"), URL(string: "http://10.0.0.2:8080"))
        XCTAssertNil(Door.address("ftp://x"))
        XCTAssertNil(Door.address(""))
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
    func testPairing() {
        XCTAssertEqual(Pairing(URLComponents(string: "attic://pair?server=https%3A%2F%2Fa.example&code=x")!)?.address.host(), "a.example")
        XCTAssertNil(Pairing(URLComponents(string: "https://pair?server=https%3A%2F%2Fa.example&code=x")!))
        XCTAssertNil(Pairing(URLComponents(string: "attic://pair?server=javascript%3Aalert&code=x")!))
    }
}
