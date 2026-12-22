package subprocess

import "testing"

// Cell members can read different parts of the same publication in different
// orders. A second publication of the same bytes is a fresh replica, too.
func TestNodeRegistryReplicaOwnership(t *testing.T) {
	nodeModelTypesScript(t, `
const a = new Runtime("/ext/a.mjs"), b = new Runtime("/ext/b.mjs");
const first = a.ctx.modelRegistry, second = b.ctx.modelRegistry;
const publication = {
  models: [{ provider: "fixture", id: "chat", cost: { input: 3 } }],
  typedModels: [{ provider: "fixture", id: "picture", type: "image", output: ["image"] }],
  providers: { fixture: { configured: true, authStatus: { configured: true, source: "stored" } } },
  registered: [{ name: "fixture", config: { headers: { label: "original" } } }],
};
a.applyModelRegistryState(publication);
b.applyModelRegistryState(publication);
const picture = first.findOfType("image", "fixture", "picture");
const config = first.getRegisteredProviderConfig("fixture");
const chat = first.find("fixture", "chat");
picture.output[0] = "changed";
config.headers.label = "changed";
chat.cost.input = 9;
assert.equal(first.getModelsOfType("image")[0], picture);
assert.equal(first.getRegisteredProviderConfig("fixture"), config);
assert.equal(first.getAvailable()[0], chat);
assert.equal(second.getRegisteredProviderConfig("fixture").headers.label, "original");
assert.equal(second.getAvailable()[0].cost.input, 3);
assert.equal(second.findOfType("image", "fixture", "picture").output[0], "image");
a.applyModelRegistryState(publication);
assert.equal(first.getRegisteredProviderConfig("fixture").headers.label, "original");
assert.equal(first.getAvailable()[0].cost.input, 3);
assert.equal(first.getModelsOfType("image")[0].output[0], "image");
assert.equal(picture.output[0], "changed");
`)
}

// One member keeps its old models while its sibling receives a second snapshot before reading any metadata. A shared chat catalog does not imply shared auth, typed models or registrations.
func TestNodeRegistryReplicaReplacesUnreadMetadata(t *testing.T) {
	nodeModelTypesScript(t, `
const a = new Runtime("/ext/a.mjs"), b = new Runtime("/ext/b.mjs");
const models = [{ provider: "fixture", id: "chat" }];
const publication = (name, configured) => ({
  models, providers: { fixture: { configured, name } },
  typedModels: [{ provider: "fixture", type: "image", id: name }],
  registered: [{ name: "fixture", config: { headers: { source: name } } }],
});
const old = publication("old", false);
a.applyModelRegistryState(old);
b.applyModelRegistryState(old);
const previous = a.ctx.modelRegistry.getRegisteredProviderConfig("fixture");
b.applyModelRegistryState(publication("new", true));
previous.headers.source = "mutated";
const registry = b.ctx.modelRegistry;
assert.equal(registry.getProviderDisplayName("fixture"), "new");
assert.equal(registry.getAvailable()[0].id, "chat");
assert.deepEqual(registry.getModelsOfType("image").map(model => model.id), ["new"]);
assert.equal(registry.getRegisteredProviderConfig("fixture").headers.source, "new");
assert.equal(a.ctx.modelRegistry.getProviderDisplayName("fixture"), "old");
assert.deepEqual(a.ctx.modelRegistry.getAvailable(), []);
assert.equal(a.ctx.modelRegistry.getModelsOfType("image")[0].id, "old");
b.applyModelRegistryState({ models });
assert.deepEqual(registry.getModelsOfType("image"), []);
assert.deepEqual(registry.getAvailable(), []);
assert.equal(registry.getRegisteredProviderConfig("fixture"), undefined);
`)
}

func TestNodeRegistryReplicaVirtualAuth(t *testing.T) {
	nodeModelTypesScript(t, `
const runtime = new Runtime("/ext/virtual.mjs");
const registry = runtime.ctx.modelRegistry;
const models = [
  { provider: "plain", id: "chat", api: "pi-virtual" },
  { provider: "plain", id: "chat", api: "openai-responses" },
  { provider: "virtual-only", id: "alias", api: "pi-virtual" },
];
runtime.applyModelRegistryState({ models });
assert.deepEqual(registry.getAll().map(m => m.id), ["chat", "alias"]);
assert.deepEqual(registry.getAvailable().map(m => m.id), ["alias"]);
assert.equal(registry.getProviderAuthStatus("virtual-only").label, "virtual");
// Same catalog, but a different provider state: the keyless overlay must not survive.
runtime.applyModelRegistryState({ models, providers: {
  "virtual-only": { configured: true, authStatus: { configured: true, source: "stored" }, availableModelIds: [] },
} });
assert.equal(registry.getProviderAuthStatus("virtual-only").source, "stored");
assert.deepEqual(registry.getAvailable(), []);
`)
}
