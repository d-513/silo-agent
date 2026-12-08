import XCTest
@testable import SiloClient

// Mirrors web/src/room/roomText_test.ts.
final class RoomTextTests: XCTestCase {
    private let bots = [
        RoomBotRef(id: "r", name: "Research"),
        RoomBotRef(id: "rb", name: "Research Bot"),
        RoomBotRef(id: "w", name: "Writer"),
    ]

    /// A mention is the name whole, in any case, the longest name first.
    func testParts() {
        XCTAssertEqual(roomParts("ask @writer and @Research Bot", bots: bots), [
            RoomPart(text: "ask "),
            RoomPart(text: "@writer", mention: "w"),
            RoomPart(text: " and "),
            RoomPart(text: "@Research Bot", mention: "rb"),
        ])
        XCTAssertEqual(roomParts("@Writers is nobody", bots: bots), [RoomPart(text: "@Writers is nobody")])
        XCTAssertEqual(roomParts("mail me at ann@writer.com", bots: bots), [RoomPart(text: "mail me at ann@writer.com")])
        XCTAssertEqual(roomParts("@all, look", bots: bots), [RoomPart(text: "@all", mention: "all"), RoomPart(text: ", look")])
        XCTAssertEqual(roomParts("plain", bots: []), [RoomPart(text: "plain")])
        XCTAssertEqual(roomParts("@Research", bots: bots), [RoomPart(text: "@Research", mention: "r")])
        XCTAssertEqual(roomParts("trailing @", bots: bots), [RoomPart(text: "trailing @")])
    }

    /// The composer's chips add a name once.
    func testMention() {
        XCTAssertEqual(mention("", name: "Writer", bots: bots), "@Writer ")
        XCTAssertEqual(mention("hello", name: "Writer", bots: bots), "hello @Writer ")
        XCTAssertEqual(mention("hello @writer ", name: "Writer", bots: bots), "hello @writer ")
    }

    /// Everyone in a room is on every Bot in it; a Bot that lists nobody is mine alone.
    func testEligible() {
        XCTAssertTrue(onBot(BotPeople(id: "a", people: []), userID: "me", me: "me"))
        XCTAssertFalse(onBot(BotPeople(id: "a", people: []), userID: "bob", me: "me"))
        XCTAssertEqual(
            eligible(["bob", "ann"],
                     bots: [BotPeople(id: "a", people: ["me", "bob", "ann"]), BotPeople(id: "b", people: ["me", "ann"])],
                     me: "me", names: ["a": "Alpha", "b": "Beta"]),
            [RoomCandidate(userID: "bob", why: "Beta"), RoomCandidate(userID: "ann", why: "")]
        )
    }

    func testWorking() {
        var idle = Silo_V1_RoomBot()
        idle.working = false
        var busy = Silo_V1_RoomBot()
        busy.working = true
        XCTAssertFalse(anyWorking([]))
        XCTAssertTrue(anyWorking([idle, busy]))
    }

    /// A pass is the whole reply; while it streams, its start already is one.
    func testPass() {
        XCTAssertEqual([isPass("<pass/>"), isPass(" <pass/>\n"), isPass("<pass/> but 4"), isPass("")], [true, true, false, false])
        XCTAssertEqual([passSoFar("<pa"), passSoFar("<"), passSoFar("<pre>"), passSoFar("<pass/>")], [true, false, false, true])
    }

    /// A writer going on within five minutes is not headed again; a notice always stands alone.
    func testSameWriter() {
        func message(_ user: String, _ at: String, kind: String = "message") -> Silo_V1_RoomMessage {
            .with {
                $0.kind = kind
                $0.userID = user
                $0.createdAt = at
            }
        }
        let first = message("ann", "2026-12-08T10:00:00Z")
        XCTAssertFalse(sameWriter(nil, first))
        XCTAssertTrue(sameWriter(first, message("ann", "2026-12-08T10:04:59.5Z")))
        XCTAssertFalse(sameWriter(first, message("ann", "2026-12-08T10:06:00Z")))
        XCTAssertFalse(sameWriter(first, message("bob", "2026-12-08T10:01:00Z")))
        XCTAssertFalse(sameWriter(first, message("ann", "2026-12-08T10:01:00Z", kind: "notice")))
    }
}
