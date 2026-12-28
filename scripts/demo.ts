// Opens the app with a practice model, to try it with no model installed.
// It uses a temporary folder, so your own settings are left alone.
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { startFakeModel } from "./fake-model.ts";

const cli = join(import.meta.dirname, "..", "dist", "server", "cli.js");
if (!existsSync(cli)) {
  console.error("Run npm run build first.");
  process.exit(1);
}
const home = mkdtempSync(join(tmpdir(), "agent-factory-demo-"));
const model = await startFakeModel({ delay: 40 });
console.log(`Practice model: ${model.baseUrl}\nType this address under "Another address" in the app.\n`);

const app = spawn(process.execPath, [cli, ...process.argv.slice(2)], { stdio: "inherit", env: { ...process.env, AGENT_FACTORY_HOME: home } });
process.on("SIGINT", () => {}); // the app gets it too; clean up once it has stopped
app.on("exit", async (code) => {
  await model.close();
  rmSync(home, { recursive: true, force: true });
  process.exit(code ?? 0);
});
