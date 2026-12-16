import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const projectRoot = join(dirname(fileURLToPath(import.meta.url)), "..");
const viteBin = join(projectRoot, "node_modules", "vite", "bin", "vite.js");
if (!existsSync(viteBin)) {
  console.error("UI dependencies are not installed. Run `npm install` in the plugin project first.");
  process.exit(1);
}

const args = [viteBin, "build"];
if (process.argv.includes("--watch")) args.push("--watch");

const child = spawn(process.execPath, args, { cwd: projectRoot, stdio: "inherit" });
child.on("exit", (code, signal) => {
  if (signal) {
    process.kill(process.pid, signal);
    return;
  }
  process.exit(code ?? 1);
});
