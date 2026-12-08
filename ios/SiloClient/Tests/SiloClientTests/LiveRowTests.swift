import Foundation
import XCTest
@testable import SiloClient

final class LiveRowTests: XCTestCase {
    func testTerminalTextKeepsTheLastRedraw() {
        XCTAssertEqual(terminalText("a\rb\rc\nnext"), "c\nnext")
        XCTAssertEqual(terminalText("10%\r50%\r\n"), "50%\n")
        XCTAssertEqual(terminalText("plain"), "plain")
        XCTAssertEqual(terminalText("x\r"), "x")
    }

    func testLastLine() {
        XCTAssertEqual(lastLine("one\ntwo  three \n\n"), "two three")
        XCTAssertEqual(lastLine("1%\r99%"), "99%")
        XCTAssertEqual(lastLine(nil), "")
        XCTAssertEqual(lastLine(String(repeating: "a", count: 10), max: 5), "aaaa…")
    }

    func testElapsedClock() {
        XCTAssertEqual(elapsedClock(12.9), "12s")
        XCTAssertEqual(elapsedClock(64), "1:04")
        XCTAssertEqual(elapsedClock(3723), "1:02:03")
        XCTAssertEqual(elapsedClock(-5), "0s")
    }

    func testProgress() {
        XCTAssertEqual(progressWord(RunProgress(done: 41.6, total: 100, label: "")), "42%")
        XCTAssertEqual(progressWord(RunProgress(done: 3, total: 10, label: "x")), "3/10")
        XCTAssertEqual(progressWord(RunProgress(done: 2.5, total: 0, label: "")), "2.5")
        XCTAssertEqual(progressWord(nil), "")
        XCTAssertEqual(progressShare(RunProgress(done: 3, total: 10, label: "")), 0.3)
        XCTAssertEqual(progressShare(RunProgress(done: 30, total: 10, label: "")), 1)
        XCTAssertNil(progressShare(RunProgress(done: 3, total: 0, label: "")))
    }

    func testQuietFor() {
        let t0 = Date(timeIntervalSince1970: 1000)
        XCTAssertEqual(quietFor(now: t0.addingTimeInterval(10), startedAt: t0, lastOutAt: nil), 0)
        XCTAssertEqual(quietFor(now: t0.addingTimeInterval(50), startedAt: t0, lastOutAt: nil), 50)
        XCTAssertEqual(quietFor(now: t0.addingTimeInterval(50), startedAt: t0, lastOutAt: t0.addingTimeInterval(40)), 0)
        XCTAssertEqual(quietFor(now: t0, startedAt: nil, lastOutAt: nil), 0)
    }

    func testDigestLog() {
        XCTAssertEqual(digestLog("[Output: 2,000 lines. Full output: bot/output/ab12.log (read or grep it)]\nfirst"), "bot/output/ab12.log")
        XCTAssertEqual(digestLog("plain output"), "")
        XCTAssertEqual(digestLog(nil), "")
    }

    func testJobLook() {
        XCTAssertEqual(jobLook(state: "running", exitCode: 0).word, "Running")
        XCTAssertEqual(jobLook(state: "exited", exitCode: 0).word, "Done")
        XCTAssertEqual(jobLook(state: "exited", exitCode: 2).word, "Exit 2")
        XCTAssertEqual(jobLook(state: "lost", exitCode: 0).word, "Lost")
        XCTAssertEqual(jobLook(state: "stopped", exitCode: 0).word, "Stopped")
    }

    private func ev(_ kind: String, _ body: String = "", run: String = "r", tool: String = "", at: String = "") -> Silo_V1_RunEvent {
        Silo_V1_RunEvent.with {
            $0.kind = kind
            $0.body = body
            $0.runID = run
            $0.tool = tool
            $0.createdAt = at
        }
    }

    func testFoldKeepsStreamAndProgress() {
        let blocks = foldEvents([
            ev("user", "go"),
            ev("tool", "{\"command\":\"make\"}", tool: "terminal", at: "2026-12-08T10:00:00Z"),
            ev("tool_chunk", "building 1\r", at: "2026-12-08T10:00:05Z"),
            ev("tool_progress", "{\"done\":3,\"total\":10,\"label\":\"files\"}"),
        ])
        let tool = blocks.first { $0.kind == .tool }!
        XCTAssertEqual(tool.stream, "building 1\r")
        XCTAssertEqual(tool.progress, RunProgress(done: 3, total: 10, label: "files"))
        XCTAssertEqual(tool.startedAt, try? Date("2026-12-08T10:00:00Z", strategy: .iso8601))
        XCTAssertEqual(tool.lastOutAt, try? Date("2026-12-08T10:00:05Z", strategy: .iso8601))
    }

    func testLastReplyFailed() {
        XCTAssertTrue(lastReplyFailed([ev("user", "hi"), ev("done", "error")]))
        XCTAssertTrue(lastReplyFailed([ev("user", "hi"), ev("done", "interrupted")]))
        XCTAssertFalse(lastReplyFailed([ev("user", "hi"), ev("done", "done")]))
        XCTAssertFalse(lastReplyFailed([ev("done", "error"), ev("context_cleared")]))
        // A manual compaction after the failure is no reply.
        XCTAssertTrue(lastReplyFailed([ev("done", "error", run: "a"), ev("compacting", run: "b", tool: "manual"), ev("done", "done", run: "b")]))
        XCTAssertFalse(lastReplyFailed([]))
    }

    func testReportTitle() {
        XCTAssertEqual(reportTitle(reportAgents("a:done")), "Subagent finished")
        XCTAssertEqual(reportTitle(reportAgents("a:done,b:error")), "Subagents finished")
        XCTAssertEqual(reportTitle(reportAgents("@Ada:done")), "Bot replied")
        XCTAssertEqual(reportTitle(reportAgents("@Ada:done,@Bo:done")), "Bots replied")
        XCTAssertEqual(reportTitle(reportAgents("a:done,@Ada:done")), "Handed-off work came back")
    }
}
