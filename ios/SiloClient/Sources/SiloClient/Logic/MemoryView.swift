import Foundation

/// What the Memories page narrows its list to, as on the web (`web/src/memoryView.ts`). `all` is what
/// the Bot can be told or may come to be told: the active memories and the noticed ones.
public enum MemoryView {
    /// The chips, in order. One that is not `always` shows only while some memory would be under it.
    public enum Filter: String, CaseIterable, Hashable, Sendable {
        case all, preference, lesson, fact, work, noticed, retired

        public var label: String {
            switch self {
            case .all: return "All"
            case .preference: return "Preferences"
            case .lesson: return "Lessons"
            case .fact: return "Facts"
            case .work: return "Work"
            case .noticed: return "Noticed"
            case .retired: return "Retired"
            }
        }

        public var always: Bool { self == .all }
    }

    /// Whether a memory is listed under a filter. A retired one is listed only under Retired, a
    /// noticed one under All and Noticed.
    public static func shows(_ filter: Filter, kind: String, status: String) -> Bool {
        let retired = status == "retired"
        switch filter {
        case .all: return !retired
        case .noticed: return status == "tentative"
        case .retired: return retired
        default: return status == "active" && (kind.isEmpty ? "fact" : kind) == filter.rawValue
        }
    }

    public static func shows(_ filter: Filter, _ memory: Silo_V1_Memory) -> Bool {
        shows(filter, kind: memory.kind, status: memory.status)
    }

    /// The chips worth offering for a list: All, and each other one some memory is under.
    public static func chips(_ rows: [(kind: String, status: String)]) -> [Filter] {
        Filter.allCases.filter { f in f.always || rows.contains { shows(f, kind: $0.kind, status: $0.status) } }
    }

    public static func chips(_ memories: [Silo_V1_Memory]) -> [Filter] {
        chips(memories.map { (kind: $0.kind, status: $0.status) })
    }

    /// The word a row carries for its kind; a fact carries none.
    public static func kindWord(_ kind: String) -> String {
        switch kind {
        case "preference", "lesson", "work": return kind
        default: return ""
        }
    }
}
