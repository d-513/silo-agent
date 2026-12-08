import Foundation

/// The counter over a long prompt the server caps (SOUL, an automation's prompt): `1234/8000`,
/// vermilion once over. Counted in UTF-16 units, as the web's `value.length` is. Web: `PromptWell`
/// and the SOUL row in `web/src/Settings.tsx`.
public struct PromptCount: Equatable, Sendable {
    public static let limit = 8000

    public let count: Int
    public let limit: Int

    public init(_ text: String, limit: Int = PromptCount.limit) {
        count = text.utf16.count
        self.limit = limit
    }

    public var over: Bool { count > limit }
    public var text: String { "\(count)/\(limit)" }
}
