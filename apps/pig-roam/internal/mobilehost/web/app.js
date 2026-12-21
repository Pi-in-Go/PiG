"use strict";

const byId = (id) => document.getElementById(id);
const launcher = byId("launcher");
const workspace = byId("workspace");
const address = byId("address");
const messages = byId("messages");
const settings = byId("settings");
const provider = byId("provider");
const model = byId("model");
const key = byId("key");
const message = byId("message");
let visit = new AbortController();

async function request(path, data, signal) {
  // Default CORS mode preserves Origin on POST under the no-referrer policy.
  const options = { signal, cache: "no-store", redirect: "error" };
  if (data !== undefined) {
    options.method = "POST";
    options.headers = { "Content-Type": "application/json" };
    options.body = JSON.stringify(data);
  }
  const response = await fetch(path, options);
  if (response.status === 204) return;
  const result = await response.json();
  if (!response.ok || result.error) throw new Error(result.error || `Request failed (${response.status})`);
  return result;
}

function status(id, text, error = false) {
  const node = byId(id);
  node.classList.toggle("error", error);
  node.textContent = text;
}

async function launch(progress, action) {
  const { signal } = visit;
  const controls = launcher.querySelectorAll("button, input");
  for (const control of controls) control.disabled = true;
  status("notice", progress);
  try {
    await action(signal);
    status("notice", "");
  } catch (error) {
    if (!signal.aborted) {
      status("notice", error.message, true);
      byId("notice").scrollIntoView({ block: "nearest" });
    }
  } finally {
    for (const control of controls) control.disabled = false;
  }
}

function loadState() {
  launch("Loading…", async (signal) => {
    const { origin, mode } = await request("state", undefined, signal);
    byId("remembered").hidden = !origin;
    byId("origin").textContent = origin;
    byId("server-label").textContent = mode === "remote" ? "Last server" : "Saved server";
    byId("open").classList.toggle("secondary", Boolean(origin));
    byId("embedded").textContent = mode === "embedded" ? "Resume embedded mode" : "Open embedded mode";
  });
}

function connect(url) {
  launch("Connecting…", async (signal) => {
    const result = await request("connect", { url }, signal);
    const target = new URL(result.url);
    if (target.protocol !== "https:" || target.username || target.password) {
      throw new Error("Use an HTTPS server address without a username or password.");
    }
    address.value = "";
    location.assign(target.href);
  });
}

byId("connect").addEventListener("submit", (event) => {
  event.preventDefault();
  connect(address.value.trim());
});
byId("reconnect").addEventListener("click", () => connect(byId("origin").textContent));
byId("forget").addEventListener("click", () => {
  launch("Forgetting address…", async (signal) => {
    await request("forget", {}, signal);
    byId("remembered").hidden = true;
    byId("origin").textContent = "";
    byId("open").classList.remove("secondary");
  });
});

function showChat(chat) {
  byId("show-chat").setAttribute("aria-pressed", String(chat));
  byId("show-preview").setAttribute("aria-pressed", String(!chat));
  byId("chat").hidden = !chat;
  byId("preview").hidden = chat;
}
byId("show-chat").addEventListener("click", () => showChat(true));
byId("show-preview").addEventListener("click", () => showChat(false));

function addMessage({ role, text }) {
  const entry = document.createElement("article");
  const author = document.createElement("strong");
  const body = document.createElement("p");
  if (role === "user") entry.className = "user";
  author.textContent = role === "user" ? "You" : "Assistant";
  body.textContent = text;
  entry.append(author, body);
  messages.append(entry);
}

async function loadHistory(signal) {
  byId("send").disabled = true;
  status("chat-status", "Loading conversation…");
  try {
    const history = await request("history", undefined, signal);
    for (const item of history) addMessage(item);
    status("chat-status", "");
  } catch (error) {
    if (!signal.aborted) status("chat-status", error.message, true);
  } finally {
    if (!signal.aborted) byId("send").disabled = false;
  }
}

byId("embedded").addEventListener("click", () => {
  launch("Opening embedded mode…", async (signal) => {
    await request("embedded", {}, signal);
    address.value = "";
    launcher.hidden = true;
    workspace.hidden = false;
    showChat(true);
    byId("workspace-title").focus();
    window.scrollTo(0, 0);
    loadHistory(signal);
  });
});

function resetWorkspace() {
  visit.abort();
  visit = new AbortController();
  key.value = address.value = message.value = "";
  messages.replaceChildren();
  settings.open = true;
  byId("render").reset();
  byId("output").textContent = "";
  byId("output").hidden = true;
  status("render-status", "");
  workspace.hidden = true;
  launcher.hidden = false;
}
byId("back").addEventListener("click", () => {
  resetWorkspace();
  byId("title").focus();
  window.scrollTo(0, 0);
  loadState();
});
window.addEventListener("pagehide", resetWorkspace);
window.addEventListener("pageshow", loadState);

function selectProvider() {
  key.value = "";
  model.value = provider.value === "openai" ? "gpt-4.1-mini" : "claude-sonnet-4-6";
}
provider.addEventListener("change", selectProvider);
selectProvider();
for (const input of [model, key]) {
  input.addEventListener("invalid", () => {
    settings.open = true;
  });
}

byId("composer").addEventListener("submit", async (event) => {
  event.preventDefault();
  const text = message.value.trim();
  if (!text || !key.value.trim() || !model.value.trim()) {
    settings.open = true;
    status("chat-status", "Enter a model, API key and message.", true);
    return;
  }
  const { signal } = visit;
  const controls = event.currentTarget.elements;
  for (const control of controls) control.disabled = true;
  settings.open = false;
  status("chat-status", "Waiting for reply…");
  try {
    const reply = await request("chat", {
      provider: provider.value, model: model.value.trim(), key: key.value.trim(), text,
    }, signal);
    addMessage({ role: "user", text });
    addMessage(reply);
    message.value = "";
    status("chat-status", "");
    if (!byId("chat").hidden) messages.lastElementChild.scrollIntoView({ block: "start" });
  } catch (error) {
    if (!signal.aborted) status("chat-status", error.message, true);
  } finally {
    for (const control of controls) control.disabled = false;
  }
});

byId("render").addEventListener("submit", async (event) => {
  event.preventDefault();
  const { signal } = visit;
  const button = event.currentTarget.querySelector("button");
  const output = byId("output");
  button.disabled = true;
  output.hidden = true;
  status("render-status", "Rendering…");
  try {
    const text = byId("ansi").value.replaceAll("\\x1b", "\x1b");
    const result = await request("render", { text }, signal);
    output.textContent = result.text;
    output.hidden = false;
    status("render-status", `Rendered with ${result.engine}`);
  } catch (error) {
    if (!signal.aborted) status("render-status", error.message, true);
  } finally {
    button.disabled = false;
  }
});
