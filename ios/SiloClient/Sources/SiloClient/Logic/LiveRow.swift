import Foundation

// What a running shell command or Python cell shows on its row while it runs, and how its
// finished output is read. Port of web/src/thread/liveRow.ts.

/// Progress a command reported; `total` 0 when only `done` is known.
public struct RunProgress: Equatable, Sendable {
    public var done: Double
    public var total: Double
    public var label: String

    public init(done: Double, total: Double, label: String) {
        self.done = done
        self.total = total
        self.label = label
    }
}

/// How long a command may print nothing before the row says so, in seconds.
public let quietAfter: TimeInterval = 45

/// Output as a terminal would be left showing it: a line redrawn with \r keeps what was drawn last.
public func terminalText(_ s: String) -> String {
    guard s.contains("\r") else { return s }
    return s.replacingOccurrences(of: "\r\n", with: "\n")
        .components(separatedBy: "\n")
        .map { line in
            guard line.contains("\r") else { return line }
            return line.components(separatedBy: "\r").last { !$0.isEmpty } ?? ""
        }
        .joined(separator: "\n")
}

/// The newest line of output worth a glance.
public func lastLine(_ stream: String?, max: Int = 140) -> String {
    guard let stream, !stream.isEmpty else { return "" }
    for raw in terminalText(stream).components(separatedBy: "\n").reversed() {
        let l = raw.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
        if l.isEmpty { continue }
        return l.count > max ? String(l.prefix(max - 1)) + "…" : l
    }
    return ""
}

/// A running time as a clock reads it: 12s, 1:04, 1:02:03.
public func elapsedClock(_ seconds: TimeInterval) -> String {
    let s = Swift.max(0, Int(seconds.rounded(.down)))
    if s < 60 { return "\(s)s" }
    let h = s / 3600, m = (s % 3600) / 60, ss = s % 60
    let pad = { (n: Int) in n < 10 ? "0\(n)" : "\(n)" }
    return h > 0 ? "\(h):\(pad(m)):\(pad(ss))" : "\(m):\(pad(ss))"
}

private func num(_ n: Double) -> String {
    n == n.rounded() ? String(Int(n)) : String(format: "%.1f", n)
}

/// Progress as numbers: 42%, 3/10, or 7 when only a count is known. The label is shown beside it.
public func progressWord(_ p: RunProgress?) -> String {
    guard let p else { return "" }
    if p.total == 100 { return "\(Int(p.done.rounded()))%" }
    if p.total > 0 { return "\(num(p.done))/\(num(p.total))" }
    return num(p.done)
}

/// How much of the bar is filled, or nil with no total.
public func progressShare(_ p: RunProgress?) -> Double? {
    guard let p, p.total > 0 else { return nil }
    return Swift.min(1, Swift.max(0, p.done / p.total))
}

/// How long a running command has printed nothing, once that is long enough to say; 0 otherwise.
public func quietFor(now: Date, startedAt: Date?, lastOutAt: Date?) -> TimeInterval {
    guard let since = lastOutAt ?? startedAt else { return 0 }
    let q = now.timeIntervalSince(since)
    return q >= quietAfter ? q : 0
}

private let digestPattern = try! NSRegularExpression(pattern: "Full output: (\\S+\\.log) ")

/// The log a digested result names (the Bot read a digest of a long output, and the whole of it
/// is in that file), or "".
public func digestLog(_ result: String?) -> String {
    guard let result, result.hasPrefix("[Output:") else { return "" }
    let first = String(result.split(separator: "\n", maxSplits: 1, omittingEmptySubsequences: false).first ?? "")
    guard let m = digestPattern.firstMatch(in: first, range: NSRange(first.startIndex..., in: first)),
          let r = Range(m.range(at: 1), in: first) else { return "" }
    return String(first[r])
}

/// A background job: running, or how it ended. Port of `jobLook` in statusLook.ts.
public func jobLook(state: String, exitCode: Int32) -> StatusLook {
    switch state {
    case "running": return StatusLook(lamp: .working, word: "Running", tone: .emerald)
    case "exited":
        return exitCode == 0 ? StatusLook(lamp: .none, word: "Done", tone: .emerald)
            : StatusLook(lamp: .none, word: "Exit \(exitCode)", tone: .vermilion)
    case "lost": return StatusLook(lamp: .stopped, word: "Lost", tone: .ink3)
    default: return StatusLook(lamp: .stopped, word: "Stopped", tone: .ink3)
    }
}

/// A background job that has not ended.
public func jobRunning(_ state: String) -> Bool { state == "running" }
