import Foundation

/// What a Feed post is to the page: the fields `FeedView` reads.
public protocol FeedViewPost {
    var title: String { get }
    var body: String { get }
    var sourceKind: String { get }
    var sourceName: String { get }
    var createdAt: String { get }
}

extension Silo_V1_FeedPost: FeedViewPost {}

/// What the Feed page shows of a list of posts, as on the web (`web/src/feedView.ts`): which source a
/// chip narrows to, the one line a post reads as elsewhere, the days the list is cut into and which
/// long posts are cut. Pure, so it is tested without a page.
public enum FeedView {
    /// The source chips, in order.
    public enum Filter: String, CaseIterable, Hashable, Sendable {
        case all, automation, chat, channel

        public var label: String {
            switch self {
            case .all: return "All"
            case .automation: return "Automations"
            case .chat: return "Chats"
            case .channel: return "Channels"
            }
        }
    }

    public struct Chip: Equatable, Sendable {
        public let filter: Filter
        public let label: String
        public let count: Int
    }

    /// How many posts are drawn until the reader asks for older ones.
    public static let page = 30

    /// Whether a post is listed under a chip. The main chat is a chat; a source with no chip of its
    /// own (a room, another Bot) is under All alone.
    public static func shows(_ filter: Filter, sourceKind: String) -> Bool {
        if filter == .all { return true }
        let kind = sourceKind == "main" ? "chat" : sourceKind
        return kind == filter.rawValue
    }

    public static func shows(_ filter: Filter, _ post: some FeedViewPost) -> Bool {
        shows(filter, sourceKind: post.sourceKind)
    }

    /// The chips worth offering: All, and each source that has a post, only once there are two
    /// sources to tell apart.
    public static func chips(_ posts: [some FeedViewPost]) -> [Chip] {
        let rows = Filter.allCases.map { f in
            Chip(filter: f, label: f.label, count: posts.filter { shows(f, $0) }.count)
        }
        let kinds = rows.filter { $0.filter != .all && $0.count > 0 }
        return kinds.count < 2 ? [] : [rows[0]] + kinds
    }

    /// Markdown as the plain words it reads as, on one line.
    public static func plain(_ md: String) -> String {
        var s = md
        s = replace(s, #"```[^\n]*\n?"#, " ")
        s = replace(s, #"!\[([^\]]*)\]\([^)]*\)"#, "$1")
        s = replace(s, #"\[([^\]]+)\]\([^)]*\)"#, "$1")
        s = replace(s, #"^\s{0,3}(#{1,6}|>+|[-*+]|\d+[.)])\s+"#, "", lines: true)
        s = replace(s, #"^\s*\|?[\s:|-]{3,}\|?\s*$"#, " ", lines: true)
        s = replace(s, #"\|"#, " ")
        s = replace(s, #"(\*\*|__|~~|`)"#, "")
        s = replace(s, #"(^|\s)[*_](\S[^*_\n]*\S|\S)[*_](?=\s|[.,;:!?)]|$)"#, "$1$2")
        s = replace(s, #"\s+"#, " ")
        return s.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// A closed row: the post's title, or its first line when the Bot gave none, and under it the
    /// words that follow.
    public static func summary(title: String, body: String) -> (head: String, rest: String) {
        let lines = body.components(separatedBy: "\n").map { $0.trimmingCharacters(in: .whitespaces) }
        var head = title.trimmingCharacters(in: .whitespacesAndNewlines)
        var from = 0
        if head.isEmpty {
            if let first = lines.firstIndex(where: { !plain($0).isEmpty }) {
                head = plain(lines[first])
                from = first + 1
            } else {
                head = ""
                from = lines.count
            }
        }
        let rest = from < lines.count ? lines[from...].joined(separator: "\n") : ""
        return (clip(head, 110), clip(plain(rest), 220))
    }

    /// Whether a post is too long to stand whole in the list: it is then cut until the reader asks
    /// for the rest.
    public static func isLong(_ body: String) -> Bool {
        body.count > 900 || body.components(separatedBy: "\n").count > 12
    }

    /// Whether every word of a search is somewhere in the post.
    public static func matches(_ post: some FeedViewPost, query: String) -> Bool {
        let words = query.lowercased().split(whereSeparator: \.isWhitespace)
        if words.isEmpty { return true }
        let hay = "\(post.title)\n\(post.body)\n\(post.sourceName)".lowercased()
        return words.allSatisfy { hay.contains($0) }
    }

    /// One calendar day of posts. `days` is how many days back (0 today, 1 yesterday), -1 for posts
    /// with no readable time.
    public struct Day<Post>: Identifiable {
        public let key: String
        public let days: Int
        public let date: Date?
        public var posts: [Post]
        public var id: String { key }
    }

    /// Posts (newest first) cut into calendar days of the reader's own zone, newest day first.
    public static func byDay<Post: FeedViewPost>(_ posts: [Post], now: Date = Date(), calendar: Calendar = .current) -> [Day<Post>] {
        var out: [Day<Post>] = []
        let today = calendar.startOfDay(for: now)
        for post in posts {
            let date = isoDate(post.createdAt)
            // A clock a little ahead of the server's is still today.
            let days = date.map { max(0, calendar.dateComponents([.day], from: calendar.startOfDay(for: $0), to: today).day ?? 0) } ?? -1
            let key = date == nil ? "undated" : "d\(days)"
            if let index = out.firstIndex(where: { $0.key == key }) {
                out[index].posts.append(post)
            } else {
                out.append(Day(key: key, days: days, date: date, posts: [post]))
            }
        }
        return out
    }

    /// A day's heading: Today, Yesterday, then the weekday and date (the year only when it is not
    /// this one); Earlier for posts with no time.
    public static func dayLabel<Post>(_ day: Day<Post>, now: Date = Date(), calendar: Calendar = .current) -> String {
        if day.days == 0 { return "Today" }
        if day.days == 1 { return "Yesterday" }
        guard let date = day.date else { return "Earlier" }
        let format = DateFormatter()
        format.calendar = calendar
        format.timeZone = calendar.timeZone
        let thisYear = calendar.component(.year, from: date) == calendar.component(.year, from: now)
        format.setLocalizedDateFormatFromTemplate(thisYear ? "EEEEMMMd" : "EEEEMMMdyyyy")
        return format.string(from: date)
    }

    /// The long posts shown whole when the page opens: what is new, while that is a few posts; a
    /// longer backlog stays cut, its newest whole.
    public static func opensWith(_ unread: [String]) -> [String] {
        unread.count <= 3 ? unread : Array(unread.prefix(1))
    }

    /// Where the Bot made a post, as one phrase: "Automation “Morning brief”", the chat's title,
    /// "Main chat". An unknown kind has no name ("").
    public static func source(kind: String, name: String) -> String {
        switch kind {
        case "main": return "Main chat"
        case "automation": return "Automation “\(name)”"
        case "channel": return "Channel “\(name)”"
        case "chat": return name.isEmpty ? "Chat" : name
        case "job": return "Job “\(name)”"
        case "hidden": return "Someone else's chat"
        default: return ""
        }
    }

    private static func clip(_ s: String, _ n: Int) -> String {
        guard s.count > n else { return s }
        let cut = String(s.prefix(n - 1))
        let trimmed = cut.replacingOccurrences(of: #"\s+$"#, with: "", options: .regularExpression)
        return trimmed + "…"
    }

    private static func replace(_ s: String, _ pattern: String, _ template: String, lines: Bool = false) -> String {
        guard let re = try? NSRegularExpression(pattern: pattern, options: lines ? [.anchorsMatchLines] : []) else { return s }
        return re.stringByReplacingMatches(in: s, range: NSRange(s.startIndex..., in: s), withTemplate: template)
    }
}
