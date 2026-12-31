// SPDX-License-Identifier: MIT
import { execFileSync } from "node:child_process";
import { accessSync, constants } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

// A suite passes one binary per build configuration. Standalone scenarios build their own.
export function roamBinary(dir, { pureGo = false } = {}) {
  if (process.env.PIG_ROAM_BIN) {
    const bin = path.resolve(process.env.PIG_ROAM_BIN);
    accessSync(bin, constants.X_OK);
    return bin;
  }
  const bin = path.join(dir, "pig-roam");
  const env = { ...process.env, GOWORK: "off" };
  if (pureGo) env.CGO_ENABLED = "0";
  execFileSync("go", ["build", "-p=2", "-o", bin, "./cmd/pig-roam"], {
    cwd: fileURLToPath(new URL("../../../", import.meta.url)), env, stdio: "inherit",
  });
  return bin;
}
