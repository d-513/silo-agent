import { orderOf, setOrder, storedOrders } from "./orderStore.ts";
import { eq } from "../testing.ts";

eq([storedOrders(null), storedOrders("{"), storedOrders("[]"), storedOrders('{"bots:s":["b","a"],"rooms:s":"x","bots:t":[1]}')], [{}, {}, {}, { "bots:s": ["b", "a"] }], "what is stored is read with care");

// Each Workspace's Bots and rooms have an order of their own.
setOrder("s", "bots", ["b", "a"]);
setOrder("s", "rooms", ["r"]);
eq([orderOf("s", "bots"), orderOf("s", "rooms"), orderOf("t", "bots")], [["b", "a"], ["r"], []], "kept apart");
setOrder("s", "bots", []);
eq([orderOf("s", "bots"), orderOf("s", "rooms")], [[], ["r"]], "back to the newest first");

console.log("ok");
