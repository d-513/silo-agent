import assert from "node:assert/strict";
import { commandLine, customProposal, splitPrefill } from "./prefill.ts";

const pkg = customProposal({ transport: "stdio", command: "npx", args: '["-y","@acme/files-mcp","--root","/my data"]', needs: '["ACME_TOKEN"]', default_mode: "ask" });
assert.deepEqual(pkg.args, ["-y", "@acme/files-mcp", "--root", "/my data"]);
assert.deepEqual(pkg.needs, ["ACME_TOKEN"]);
assert.equal(pkg.defaultMode, "ask");
// An argument with a space shows its edges.
assert.equal(commandLine(pkg), 'npx -y @acme/files-mcp --root "/my data"');

const web = customProposal({ transport: "http", url: "https://mcp.example/mcp?mode=x", expose_completion: "true" });
assert.equal(commandLine(web), "https://mcp.example/mcp?mode=x");
assert.equal(web.exposeCompletion, true);

// Lists that are not lists read as none, never throw.
assert.deepEqual(customProposal({ transport: "stdio", command: "uvx", args: "not json", needs: '{"a":1}' }).args, []);
assert.deepEqual(customProposal(undefined).needs, []);

const { own, fields } = splitPrefill("connector", { name: "Mail", address: "me@example.com" });
assert.deepEqual(own, { name: "Mail" });
assert.deepEqual(fields, { address: "me@example.com" });

console.log("prefill ok");
