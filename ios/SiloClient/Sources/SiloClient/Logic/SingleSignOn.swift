import CryptoKit
import Foundation

/// Single sign-on from the app (internal/app/account/oidc_app.go). The app opens
/// `/auth/oidc/start?app=<challenge>` in a browser sheet; the round trip ends at `silo://signed-in`
/// with a ticket, which the app redeems with the verifier behind the challenge (PKCE's S256), or
/// with an error code, worded here as the web words it (web/src/signinFlow.ts).
public enum SingleSignOn {
    /// The scheme the browser sheet watches for.
    public static let callbackScheme = "silo"

    /// A fresh PKCE verifier: 32 random bytes, base64url without padding.
    public static func verifier() -> String {
        var bytes = [UInt8](repeating: 0, count: 32)
        for i in bytes.indices { bytes[i] = UInt8.random(in: 0...255) }
        return base64url(Data(bytes))
    }

    /// The S256 challenge of a verifier.
    public static func challenge(_ verifier: String) -> String {
        base64url(Data(SHA256.hash(data: Data(verifier.utf8))))
    }

    /// Where the sheet starts, on the server the app is connected to.
    public static func startURL(server: String, verifier: String) -> URL? {
        guard var parts = URLComponents(string: server) else { return nil }
        parts.path = "/auth/oidc/start"
        parts.queryItems = [URLQueryItem(name: "app", value: challenge(verifier))]
        return parts.url
    }

    public enum Outcome: Equatable {
        case ticket(String)
        case failed(String)
    }

    /// What the sheet came back with.
    public static func outcome(_ url: URL) -> Outcome {
        let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
        let value = { (name: String) in items.first { $0.name == name }?.value ?? "" }
        guard url.scheme == callbackScheme, url.host == "signed-in" else { return .failed(problem("")) }
        let ticket = value("ticket")
        if !ticket.isEmpty { return .ticket(ticket) }
        return .failed(problem(value("error")))
    }

    /// The words for a failure code. Only codes are ever sent, so nothing in a link puts its own
    /// words on the screen.
    public static func problem(_ code: String) -> String {
        switch code {
        case "oidc_off": "Single sign-on is not set up on this server."
        case "oidc_unavailable": "The sign-in provider could not be reached. Try again in a moment."
        case "oidc_expired": "That sign-in took too long or was started somewhere else. Try again."
        case "oidc_denied": "The sign-in was cancelled or refused by the provider."
        case "oidc_failed": "The provider's answer could not be verified. Try again, or tell an admin."
        case "oidc_unverified": "The provider did not confirm your email address, so Silo cannot tell whose account this is."
        case "oidc_no_account": "There is no Silo account for you yet. Ask an admin for an invite."
        case "oidc_conflict": "That email belongs to an account signed in a different way. Ask an admin."
        case "oidc_disabled": "This account is disabled. Ask an admin."
        default: "Could not sign in. Try again."
        }
    }

    private static func base64url(_ data: Data) -> String {
        data.base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }
}
