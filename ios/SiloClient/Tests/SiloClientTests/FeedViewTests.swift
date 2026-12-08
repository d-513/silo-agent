import XCTest
@testable import SiloClient

final class FeedViewTests: XCTestCase {
    private struct Post: FeedViewPost {
        var id: String
        var sourceKind: String
        var createdAt = ""
        var title = ""
        var body = "x"
        var sourceName = ""
    }

    func testChips() {
        let mixed = [Post(id: "a", sourceKind: "automation"), Post(id: "b", sourceKind: "main"),
                     Post(id: "c", sourceKind: "chat"), Post(id: "d", sourceKind: "room")]
        XCTAssertEqual(mixed.filter { FeedView.shows(.chat, $0) }.map(\.id), ["b", "c"], "the main chat is a chat")
        XCTAssertEqual(mixed.filter { FeedView.shows(.all, $0) }.count, 4, "All shows a source with no chip")
        XCTAssertEqual(FeedView.chips(mixed).map(\.filter), [.all, .automation, .chat], "a chip per source that has a post")
        XCTAssertEqual(FeedView.chips(mixed).map(\.count), [4, 1, 2])
        XCTAssertEqual(FeedView.chips([Post(id: "a", sourceKind: "automation"), Post(id: "b", sourceKind: "automation")]), [],
                       "one source needs no chips")
        XCTAssertEqual(FeedView.chips([Post]()), [], "no posts, no chips")
    }

    func testPlain() {
        XCTAssertEqual(FeedView.plain("## Done\n\n- **Papyrus Lab** dropped `A5` by 6%.\n- See [the sheet](https://x.test/a)."),
                       "Done Papyrus Lab dropped A5 by 6%. See the sheet.", "marks go, words stay")
        XCTAssertEqual(FeedView.plain("| a | b |\n|---|---|\n| 1 | 2 |"), "a b 1 2", "a table reads as its cells")
        XCTAssertEqual(FeedView.plain("snake_case_name and 2 * 3 * 4"), "snake_case_name and 2 * 3 * 4",
                       "an underscore or star inside words is not emphasis")
        XCTAssertEqual(FeedView.plain("It was *really* slow."), "It was really slow.", "emphasis is its word")
    }

    func testSummary() {
        var s = FeedView.summary(title: "Digest", body: "**Three** things happened.")
        XCTAssertEqual([s.head, s.rest], ["Digest", "Three things happened."], "a title heads the row, the body follows")
        s = FeedView.summary(title: "", body: "\n# Nightly check\n\nNothing found.")
        XCTAssertEqual([s.head, s.rest], ["Nightly check", "Nothing found."], "with no title the first line heads the row")
        s = FeedView.summary(title: "", body: "Booked The Quay.")
        XCTAssertEqual([s.head, s.rest], ["Booked The Quay.", ""], "one line is said once")
        s = FeedView.summary(title: "", body: "   ")
        XCTAssertEqual([s.head, s.rest], ["", ""], "an empty body heads nothing")
        let long = FeedView.summary(title: "", body: String(repeating: "w", count: 400))
        XCTAssertEqual(long.head.count, 110, "a long line is cut")
        XCTAssertTrue(long.head.hasSuffix("…"))
    }

    func testIsLong() {
        XCTAssertFalse(FeedView.isLong("Two lines.\nThat is all."))
        XCTAssertTrue(FeedView.isLong(String(repeating: "w", count: 901)), "past 900 characters")
        XCTAssertTrue(FeedView.isLong(Array(repeating: "- x", count: 13).joined(separator: "\n")), "past 12 lines")
    }

    func testMatches() {
        let p = Post(id: "a", sourceKind: "automation", title: "Morning brief", body: "Two **price** changes", sourceName: "Competitors")
        XCTAssertEqual(["price brief", "PRICE", "competitors", "price nothing", "  "].map { FeedView.matches(p, query: $0) },
                       [true, true, true, false, true], "every word, anywhere, in any case")
    }

    func testByDay() {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/Warsaw")!
        func local(_ d: Int, _ h: Int) -> Date {
            calendar.date(from: DateComponents(year: 2026, month: 11, day: d, hour: h))!
        }
        let now = local(27, 15)
        func at(_ d: Int, _ h: Int) -> String { ISO8601DateFormatter().string(from: local(d, h)) }
        let posts = [Post(id: "1", sourceKind: "chat", createdAt: at(27, 16)), Post(id: "2", sourceKind: "chat", createdAt: at(27, 9)),
                     Post(id: "3", sourceKind: "chat", createdAt: at(26, 23)), Post(id: "4", sourceKind: "chat", createdAt: at(20, 8)),
                     Post(id: "5", sourceKind: "chat", createdAt: "nonsense")]
        let days = FeedView.byDay(posts, now: now, calendar: calendar)
        XCTAssertEqual(days.map(\.key), ["d0", "d1", "d7", "undated"], "one group per calendar day, newest first")
        XCTAssertEqual(days.map(\.days), [0, 1, 7, -1])
        XCTAssertEqual(days.map { $0.posts.map(\.id) }, [["1", "2"], ["3"], ["4"], ["5"]])
        XCTAssertEqual(FeedView.dayLabel(days[0], now: now, calendar: calendar), "Today")
        XCTAssertEqual(FeedView.dayLabel(days[1], now: now, calendar: calendar), "Yesterday")
        XCTAssertEqual(FeedView.dayLabel(days[3], now: now, calendar: calendar), "Earlier")
        XCTAssertFalse(FeedView.dayLabel(days[2], now: now, calendar: calendar).isEmpty, "an older day is its weekday and date")
    }

    func testOpensWith() {
        XCTAssertEqual(FeedView.opensWith(["a", "b", "c"]), ["a", "b", "c"], "a few new posts all open")
        XCTAssertEqual(FeedView.opensWith(["a", "b", "c", "d"]), ["a"], "a backlog opens its newest")
        XCTAssertEqual(FeedView.opensWith([]), [], "nothing new, nothing open")
    }

    func testSource() {
        XCTAssertEqual(FeedView.source(kind: "main", name: ""), "Main chat")
        XCTAssertEqual(FeedView.source(kind: "automation", name: "Brief"), "Automation “Brief”")
        XCTAssertEqual(FeedView.source(kind: "chat", name: ""), "Chat")
        XCTAssertEqual(FeedView.source(kind: "room", name: "x"), "", "a source with no name of its own")
    }

    func testFeedPostIsAPost() {
        let post = Silo_V1_FeedPost.with { $0.sourceKind = "main"; $0.body = "Hi" }
        XCTAssertTrue(FeedView.shows(.chat, post))
    }
}
