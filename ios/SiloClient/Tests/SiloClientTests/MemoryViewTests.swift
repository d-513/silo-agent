import XCTest
@testable import SiloClient

final class MemoryViewTests: XCTestCase {
    private let rows: [(id: String, kind: String, status: String)] = [
        ("f", "fact", "active"),
        ("old", "", "active"),
        ("p", "preference", "active"),
        ("l", "lesson", "active"),
        ("w", "work", "active"),
        ("guess", "preference", "tentative"),
        ("gone", "fact", "retired"),
    ]

    private func under(_ f: MemoryView.Filter) -> [String] {
        rows.filter { MemoryView.shows(f, kind: $0.kind, status: $0.status) }.map(\.id)
    }

    func testFilters() {
        XCTAssertEqual(under(.all), ["f", "old", "p", "l", "w", "guess"], "All leaves out what was retired")
        XCTAssertEqual(under(.fact), ["f", "old"], "a memory with no kind is a fact")
        XCTAssertEqual(under(.preference), ["p"], "a noticed preference is not yet a preference")
        XCTAssertEqual(under(.lesson), ["l"], "lessons")
        XCTAssertEqual(under(.work), ["w"], "work")
        XCTAssertEqual(under(.noticed), ["guess"], "noticed")
        XCTAssertEqual(under(.retired), ["gone"], "retired")
        XCTAssertEqual(MemoryView.Filter.allCases.map(\.rawValue),
                       ["all", "preference", "lesson", "fact", "work", "noticed", "retired"], "chip order")
    }

    func testChips() {
        XCTAssertEqual(MemoryView.chips(rows.map { (kind: $0.kind, status: $0.status) }), MemoryView.Filter.allCases)
        XCTAssertEqual(MemoryView.chips([(kind: "lesson", status: "active")]), [.all, .lesson], "a chip only while something is under it")
        XCTAssertEqual(MemoryView.chips([(kind: String, status: String)]()), [.all], "All always")
    }

    func testKindWords() {
        XCTAssertEqual(["fact", "preference", "lesson", "work", ""].map(MemoryView.kindWord),
                       ["", "preference", "lesson", "work", ""], "kind words")
    }

    func testMemoryMessage() {
        let noticed = Silo_V1_Memory.with { $0.kind = "lesson"; $0.status = "tentative" }
        XCTAssertTrue(MemoryView.shows(.noticed, noticed))
        XCTAssertFalse(MemoryView.shows(.lesson, noticed))
    }
}
