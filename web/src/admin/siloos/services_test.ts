import assert from "node:assert/strict";
import { needsSecondPress, wordsOf } from "./services.ts";

assert.equal(wordsOf("embedder").name, "Silo Embedder");
assert.ok(wordsOf("embedder").hint && wordsOf("embedder").loses);
assert.deepEqual([wordsOf("mystery").name, wordsOf("mystery").hint], ["mystery", ""], "a service with no words is listed under its id");

assert.equal(needsSecondPress({ enabled: true, inUse: true }, false), true, "switching off what Silo uses asks again");
assert.equal(needsSecondPress({ enabled: true, inUse: false }, false), false, "switching off what nothing uses does not");
assert.equal(needsSecondPress({ enabled: false, inUse: true }, true), false, "switching on never asks");
assert.equal(needsSecondPress({ enabled: false, inUse: true }, false), false, "already off");
console.log("services ok");
