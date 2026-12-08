import XCTest
@testable import SiloClient

/// The pure parts of the Automations, Artifacts, Containers and Settings pages.
final class BotPagesTests: XCTestCase {
    private func automation(_ kind: String = "", schedule: String = "", enabled: Bool = true, running: Bool = false,
                            next: String = "", onItsOwn: Bool = false) -> Silo_V1_Automation {
        .with {
            $0.kind = kind
            $0.schedule = schedule
            $0.enabled = enabled
            $0.running = running
            $0.nextRunAt = next
            $0.onItsOwn = onItsOwn
        }
    }

    func testCadenceOfAnOrdinaryAutomation() {
        let daily = automation(schedule: "0 9 * * *", next: "2026-12-09T09:00:00Z")
        XCTAssertEqual(automationCadence(daily, doing: "Working", nextWhen: "tomorrow 09:00"), "Every day at 09:00 · Next tomorrow 09:00")
        XCTAssertEqual(automationCadence(automation(schedule: "0 9 * * *", enabled: false), doing: "", nextWhen: ""), "Every day at 09:00 · Paused")
        XCTAssertEqual(automationCadence(automation(schedule: "0 9 * * *", running: true), doing: "Working", nextWhen: ""), "Every day at 09:00 · Working")
        // No schedule says so once.
        XCTAssertEqual(automationCadence(automation("heartbeat"), doing: "", nextWhen: ""), "No schedule — never runs on its own")
        XCTAssertEqual(automationCadence(automation("heartbeat", enabled: false), doing: "", nextWhen: ""), "No schedule · Paused")
    }

    func testTheKeeperSaysItWorksOnItsOwn() {
        let keeper = automation("memory", onItsOwn: true)
        let line = automationCadence(keeper, doing: "", nextWhen: "")
        XCTAssertEqual(line, "Reads chats once they go quiet · tidies when memories pile up")
        XCTAssertFalse(line.contains("No schedule"))
        XCTAssertEqual(automationCadence(automation("memory"), doing: "", nextWhen: ""), "Reads a chat only when asked · no tidying schedule")
        let scheduled = automation("memory", schedule: "0 3 * * *", next: "x", onItsOwn: true)
        XCTAssertEqual(automationCadence(scheduled, doing: "", nextWhen: "at 03:00"),
                       "Reads chats once they go quiet · tidies: Every day at 03:00 · Next at 03:00")
        XCTAssertEqual(automationCadence(automation("memory", running: true, onItsOwn: true), doing: "Thinking", nextWhen: ""),
                       "Reads chats once they go quiet · Thinking")
        XCTAssertEqual(automationSwitchWords(keeper: true, enabled: false), "Paused — no scheduled tidying; chats are still read")
        XCTAssertEqual(automationSwitchWords(keeper: false, enabled: true), "Active — runs on its schedule")
        XCTAssertTrue(automationPinned("memory") && automationPinned("heartbeat") && automationPinned("dashboard"))
        XCTAssertFalse(automationPinned(""))
    }

    func testPromptCount() {
        XCTAssertEqual(PromptCount("abc").text, "3/8000")
        XCTAssertFalse(PromptCount(String(repeating: "a", count: 8000)).over)
        XCTAssertTrue(PromptCount(String(repeating: "a", count: 8001)).over)
        // UTF-16 units, as the web counts.
        XCTAssertEqual(PromptCount("😀").count, 2)
    }

    func testArtifactActions() {
        let file = Silo_V1_ArtifactItem.with { $0.id = "a1"; $0.type = "file" }
        XCTAssertTrue(artifactCanShare(file))
        XCTAssertEqual(artifactSkillSave(file, version: 1), .none)
        XCTAssertFalse(artifactCanShare(.with { $0.id = "path:x"; $0.type = "file" }))
        var skill = Silo_V1_ArtifactItem.with { $0.id = "a2"; $0.type = "skill" }
        XCTAssertFalse(artifactCanShare(skill))
        XCTAssertEqual(artifactSkillSave(skill, version: 2), .unsaved)
        skill.saved = 1
        XCTAssertEqual(artifactSkillSave(skill, version: 1), .saved)
        XCTAssertEqual(artifactSkillSave(skill, version: 2), .unsaved)
        XCTAssertTrue(artifactCanShare(.with { $0.id = "a3"; $0.type = "app" }))
    }

    func testContainers() {
        XCTAssertTrue(containerUp("running"))
        XCTAssertFalse(containerUp("stopped"))
        XCTAssertTrue(containerMade("stopped"))
        XCTAssertFalse(containerMade("absent"))
        XCTAssertFalse(containerMade(""))
        XCTAssertTrue(containerUpdateNote(kind: "bot").contains("Stop, then Start"))
        XCTAssertEqual(containerUpdateNote(kind: "mcp"), containerUpdateNote(kind: "something new"))
        XCTAssertTrue(finishedFailed("error"))
        XCTAssertFalse(finishedFailed("done"))
    }
}
