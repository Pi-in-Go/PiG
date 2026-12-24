// SPDX-License-Identifier: MIT
// Signs a browser test in to its own PiG Roam, with the link `pig-roam owner-link` prints.
import { spawnSync } from "node:child_process";

/** `api(path, init)` asks as the owner; `pageScript`, run before each page, signs the browser in. */
export async function signIn(roamBin, isolatedRoot, baseUrl) {
  const made = spawnSync(roamBin, ["owner-link", "--isolated-root", isolatedRoot], { encoding: "utf8" });
  if (made.status !== 0) throw new Error(`owner-link: ${made.stderr || made.error}`);
  const link = new URL(made.stdout.trim());
  if (link.origin !== baseUrl) throw new Error(`The owner link leads to ${link.origin}, not to ${baseUrl}`);
  const answer = await fetch(`${baseUrl}${link.pathname}`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Origin: baseUrl },
    body: JSON.stringify({ token: link.hash.slice(1) }),
  });
  const { token } = answer.ok ? await answer.json() : {};
  if (!token) throw new Error(`Signing in: ${answer.status}`);
  return {
    api: (path, init = {}) => fetch(baseUrl + path, { ...init, headers: { ...init.headers, Authorization: `Bearer ${token}` } }),
    pageScript: `if (location.origin === ${JSON.stringify(baseUrl)}) localStorage.setItem("p4.sign-in", ${JSON.stringify(token)});`,
  };
}
