import Foundation

// What a room page works out with no view in it: who may join, how a message's mentions are drawn,
// what the composer's mention chips type, and a Bot's pass. The server decides mentions on its own
// (internal/app/room/text.go); this mirrors it only to draw them. Web: `room/roomText.ts`.

/// A Bot as the room page knows it.
public struct RoomBotRef: Equatable, Sendable {
    public var id: String
    public var name: String

    public init(id: String, name: String) {
        self.id = id
        self.name = name
    }
}

/// A Bot the caller is on, with who else is on it (empty when it is only theirs).
public struct BotPeople: Equatable, Sendable {
    public var id: String
    public var people: [String]

    public init(id: String, people: [String]) {
        self.id = id
        self.people = people
    }
}

/// Whether the person is on the Bot: a Bot that lists nobody is the caller's alone.
public func onBot(_ bot: BotPeople, userID: String, me: String) -> Bool {
    bot.people.isEmpty ? userID == me : bot.people.contains(userID)
}

/// One person who might join a room, and the first Bot they are not on ("" when they may).
public struct RoomCandidate: Equatable, Sendable {
    public var userID: String
    public var why: String

    public init(userID: String, why: String) {
        self.userID = userID
        self.why = why
    }
}

/// Who of `candidates` may be in a room with these Bots: everyone in a room is on every Bot in it.
/// The answer keeps the order given; `why` is the name of the first Bot each one is not on.
public func eligible(_ candidates: [String], bots: [BotPeople], me: String, names: [String: String]) -> [RoomCandidate] {
    candidates.map { userID in
        let off = bots.first { !onBot($0, userID: userID, me: me) }
        return RoomCandidate(userID: userID, why: off.map { names[$0.id] ?? "" } ?? "")
    }
}

/// A piece of a message: plain text, or a mention of a Bot (its id, or "all" for them all).
public struct RoomPart: Equatable, Sendable {
    public var text: String
    public var mention: String?

    public init(text: String, mention: String? = nil) {
        self.text = text
        self.mention = mention
    }
}

private let everyoneWords = ["all", "everyone", "bots"]

private func isWordCharacter(_ c: Character) -> Bool { c == "_" || c.isLetter || c.isNumber }

/// Whether `rest` starts with `name` (any case), the name whole.
private func startsWhole(_ rest: ArraySlice<Character>, _ name: [Character]) -> Bool {
    guard rest.count >= name.count else { return false }
    let head = String(rest.prefix(name.count))
    guard head.lowercased() == String(name).lowercased() else { return false }
    let nextIndex = rest.startIndex + name.count
    return nextIndex >= rest.endIndex || !isWordCharacter(rest[nextIndex])
}

/// Splits a message into plain text and mentions, for drawing: @Name (any case, the name whole,
/// the longest name first) and @all, @everyone, @bots. An address (ann@writer.com) names nobody.
public func roomParts(_ text: String, bots: [RoomBotRef]) -> [RoomPart] {
    let byLength = bots.enumerated()
        .sorted { $0.element.name.count != $1.element.name.count ? $0.element.name.count > $1.element.name.count : $0.offset < $1.offset }
        .map { (id: $0.element.id, name: Array($0.element.name)) }
    let chars = Array(text)
    var out: [RoomPart] = []
    var plain = ""
    var i = 0
    while i < chars.count {
        if chars[i] == "@", i == 0 || !isWordCharacter(chars[i - 1]) {
            let rest = chars[(i + 1)...]
            let hit = byLength.first { !$0.name.isEmpty && startsWhole(rest, $0.name) }
            let all = hit == nil ? everyoneWords.first { startsWhole(rest, Array($0)) } : nil
            let length = hit?.name.count ?? all?.count ?? 0
            if length > 0 {
                if !plain.isEmpty { out.append(RoomPart(text: plain)) }
                plain = ""
                out.append(RoomPart(text: String(chars[i...(i + length)]), mention: hit?.id ?? "all"))
                i += 1 + length
                continue
            }
        }
        plain.append(chars[i])
        i += 1
    }
    if !plain.isEmpty { out.append(RoomPart(text: plain)) }
    return out
}

/// Puts @Name into a draft: at the end, with a space before it when the draft does not end in one,
/// and one after it. A Bot already named stays named once.
public func mention(_ draft: String, name: String, bots: [RoomBotRef]) -> String {
    if let id = bots.first(where: { $0.name == name })?.id, roomParts(draft, bots: bots).contains(where: { $0.mention == id }) {
        return draft
    }
    let separator = draft.isEmpty || draft.last?.isWhitespace == true ? "" : " "
    return "\(draft)\(separator)@\(name) "
}

/// What a Bot writes in its seat when it has nothing to add (internal/app/room `Pass`).
public let roomPass = "<pass/>"

/// A Bot's reply in its room seat that says it has nothing to add.
public func isPass(_ text: String) -> Bool {
    let s = text.trimmingCharacters(in: .whitespacesAndNewlines)
    return !s.isEmpty && s.replacingOccurrences(of: roomPass, with: "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
}

/// A reply still being written that is, so far, a pass.
public func passSoFar(_ text: String) -> Bool {
    let s = text.trimmingCharacters(in: .whitespacesAndNewlines)
    return isPass(s) || (s.count >= 2 && roomPass.hasPrefix(s))
}

/// Whether any Bot in the room is at work.
public func anyWorking(_ bots: [Silo_V1_RoomBot]) -> Bool { bots.contains { $0.working } }

/// Whether a message goes on from the writer's previous one (the same person or Bot, within five
/// minutes), so it is not headed again. Notices always stand alone.
public func sameWriter(_ prev: Silo_V1_RoomMessage?, _ m: Silo_V1_RoomMessage) -> Bool {
    guard let prev, prev.kind == "message", m.kind == "message" else { return false }
    guard prev.userID == m.userID, prev.botID == m.botID else { return false }
    guard let a = roomDate(prev.createdAt), let b = roomDate(m.createdAt) else { return false }
    return b.timeIntervalSince(a) < 5 * 60
}

private func roomDate(_ iso: String) -> Date? {
    let fractional = ISO8601DateFormatter()
    fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    return fractional.date(from: iso) ?? ISO8601DateFormatter().date(from: iso)
}
