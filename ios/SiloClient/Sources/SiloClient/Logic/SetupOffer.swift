import Foundation

/// What a Bot proposed for a connector of its own (kind `custom_connector`), read out of the
/// offer's values: where it connects or what it runs, and the names of the credentials it wants.
/// Lists arrive as JSON text. Port of `customProposal` in web/src/setup/prefill.ts.
public struct CustomProposal: Equatable, Sendable {
    public var transport: String
    public var url: String
    public var command: String
    public var args: [String]
    public var needs: [String]
    public var description: String

    public init(_ options: [String: String]) {
        transport = options["transport"] == "stdio" ? "stdio" : "http"
        url = options["url"] ?? ""
        command = options["command"] ?? ""
        args = Self.list(options["args"])
        needs = Self.list(options["needs"])
        description = options["description"] ?? ""
    }

    private static func list(_ json: String?) -> [String] {
        guard let data = json?.data(using: .utf8),
              let value = try? JSONSerialization.jsonObject(with: data) as? [Any] else { return [] }
        return value.compactMap { $0 as? String }
    }

    /// The proposal as the one line the owner reads before agreeing to it: the address, or the
    /// command with its arguments, quoted where an argument has a space so its edges show.
    public var commandLine: String {
        if transport == "http" { return url }
        return ([command] + args.map(Self.quoted)).joined(separator: " ")
    }

    private static func quoted(_ a: String) -> String {
        guard a.contains(where: { $0.isWhitespace || $0 == "\"" || $0 == "'" }) else { return a }
        let data = try? JSONSerialization.data(withJSONObject: [a], options: [.withoutEscapingSlashes])
        let text = data.flatMap { String(data: $0, encoding: .utf8) } ?? "[\"\(a)\"]"
        return String(text.dropFirst().dropLast())
    }
}

/// Offer values that are not shown in the card's list: a custom connector's are its command line.
public let proposalKeys: Set<String> = ["transport", "url", "command", "args", "needs", "description"]
