import Foundation

// What an automation's row and log say about when it runs. Port of `nextLine` and `cadence` in
// `web/src/Automations.tsx`.

/// One of the automations every Bot has exactly one of (the Heartbeat, the memory keeper, the
/// Dashboard's curator): its name is fixed and it cannot be deleted.
public func automationPinned(_ kind: String) -> Bool {
    kind == "heartbeat" || kind == "dashboard" || kind == "memory"
}

/// The memory keeper: its schedule and its switch are only about tidying.
public func automationIsKeeper(_ a: Silo_V1_Automation) -> Bool { a.kind == "memory" }

/// What stands after the schedule: what it is on while it runs (`doing`, the run's status word),
/// Paused, no schedule at all, or when it next runs (`nextWhen`, the formatted `next_run_at`).
public func automationNext(_ a: Silo_V1_Automation, doing: String, nextWhen: String) -> String {
    if a.running { return doing }
    if !a.enabled { return "Paused" }
    if a.schedule.isEmpty { return "No schedule — never runs on its own" }
    return a.nextRunAt.isEmpty || nextWhen.isEmpty ? "" : "Next \(nextWhen)"
}

/// When an automation runs, in one line. The memory keeper, which the server also starts by itself
/// (it reads chats as they go quiet), says that first: "No schedule" alone would read as if it
/// never saved anything.
public func automationCadence(_ a: Silo_V1_Automation, doing: String, nextWhen: String) -> String {
    let next = automationNext(a, doing: doing, nextWhen: nextWhen)
    func line(_ parts: String...) -> String { parts.filter { !$0.isEmpty }.joined(separator: " · ") }
    guard automationIsKeeper(a) else {
        // With no schedule, the line about it says it once.
        if a.schedule.isEmpty, a.enabled, !a.running { return next }
        return line(describeSchedule(a.schedule), next)
    }
    let reads = a.onItsOwn ? "Reads chats once they go quiet" : "Reads a chat only when asked"
    if a.running { return line(reads, next) }
    if !a.enabled || a.schedule.isEmpty {
        return line(reads, a.onItsOwn ? "tidies when memories pile up" : "no tidying schedule")
    }
    return line(reads, "tidies: \(describeSchedule(a.schedule))", next)
}

/// The editor's words for the Active switch.
public func automationSwitchWords(keeper: Bool, enabled: Bool) -> String {
    if keeper {
        return enabled ? "Active — tidies on its schedule" : "Paused — no scheduled tidying; chats are still read"
    }
    return enabled ? "Active — runs on its schedule" : "Paused — keeps its schedule, does not run"
}

/// The note under the memory keeper's schedule: what the schedule is for.
public func keeperScheduleNote(onItsOwn: Bool) -> String {
    onItsOwn
        ? "This schedule is only for tidying. Chats are read on their own once they go quiet, and memories are tidied when they pile up, with or without it."
        : "This schedule is only for tidying. Automatic reading is off on this server, so a chat is read when you ask: the brain button or /remember."
}
