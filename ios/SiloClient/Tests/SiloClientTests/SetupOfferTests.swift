import XCTest
@testable import SiloClient

final class SetupOfferTests: XCTestCase {
    func testHTTPProposalIsItsAddress() {
        let p = CustomProposal(["url": "https://mcp.example.com/mcp", "needs": "[\"API_KEY\"]"])
        XCTAssertEqual(p.transport, "http")
        XCTAssertEqual(p.commandLine, "https://mcp.example.com/mcp")
        XCTAssertEqual(p.needs, ["API_KEY"])
    }

    func testCommandQuotesArgumentsWithSpaces() {
        let p = CustomProposal(["transport": "stdio", "command": "npx", "args": "[\"-y\",\"@acme/mcp\",\"a b\",\"it's\"]"])
        XCTAssertEqual(p.commandLine, "npx -y @acme/mcp \"a b\" \"it's\"")
    }

    func testBadListsReadAsEmpty() {
        XCTAssertEqual(CustomProposal(["transport": "stdio", "command": "uvx", "args": "nope"]).commandLine, "uvx")
    }
}
