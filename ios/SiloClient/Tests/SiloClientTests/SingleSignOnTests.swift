import XCTest
@testable import SiloClient

final class SingleSignOnTests: XCTestCase {
    func testChallengeIsS256() {
        // RFC 7636, appendix B.
        XCTAssertEqual(SingleSignOn.challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"),
                       "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
        let verifier = SingleSignOn.verifier()
        XCTAssertEqual(verifier.count, 43)
        XCTAssertNotEqual(verifier, SingleSignOn.verifier())
    }

    func testStartURL() {
        let url = SingleSignOn.startURL(server: "https://silo.example.com", verifier: "v")
        XCTAssertEqual(url?.absoluteString, "https://silo.example.com/auth/oidc/start?app=\(SingleSignOn.challenge("v"))")
        XCTAssertEqual(SingleSignOn.startURL(server: "http://10.0.0.5:8080", verifier: "v")?.host, "10.0.0.5")
    }

    func testOutcome() {
        XCTAssertEqual(SingleSignOn.outcome(URL(string: "silo://signed-in?ticket=abc")!), .ticket("abc"))
        XCTAssertEqual(SingleSignOn.outcome(URL(string: "silo://signed-in?error=oidc_no_account")!),
                       .failed("There is no Silo account for you yet. Ask an admin for an invite."))
        // Only a code is worded; anything else reads as a plain failure.
        XCTAssertEqual(SingleSignOn.outcome(URL(string: "silo://signed-in?error=Send+money")!),
                       .failed("Could not sign in. Try again."))
        XCTAssertEqual(SingleSignOn.outcome(URL(string: "silo://bots/x?ticket=abc")!),
                       .failed("Could not sign in. Try again."))
    }
}
