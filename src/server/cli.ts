#!/usr/bin/env node
import { spawn } from "node:child_process";
import { readFileSync, statSync } from "node:fs";
import type { AddressInfo } from "node:net";
import { join, resolve } from "node:path";
import { parseArgs } from "node:util";
import { createApp } from "./app.ts";
import { Settings, settingsDir } from "./settings.ts";

const USAGE = `Usage: agent-factory [folder] [options]

Opens agent-factory in your browser for the project in [folder] (default: the current folder).

Options:
  --port <number>  port to listen on (default 4870; 0 picks a free one)
  --no-open        do not open the browser
  --version        print the version
  --help           print this help`;

function fail(message: string): never {
  console.error(`agent-factory: ${message}`);
  process.exit(1);
}

function options() {
  try {
    return parseArgs({
      allowPositionals: true,
      options: {
        port: { type: "string", default: "4870" },
        "no-open": { type: "boolean", default: false },
        version: { type: "boolean", default: false },
        help: { type: "boolean", default: false },
      },
    });
  } catch (err) {
    fail(`${(err as Error).message}\n\n${USAGE}`);
  }
}

function openBrowser(url: string): void {
  const [command, ...args] =
    process.platform === "darwin" ? ["open", url] : process.platform === "win32" ? ["cmd", "/c", "start", "", url] : ["xdg-open", url];
  const child = spawn(command!, args, { stdio: "ignore", detached: true });
  child.on("error", () => {}); // the address is printed, so it can be opened by hand
  child.unref();
}

const { values, positionals } = options();
const root = join(import.meta.dirname, "..", "..");
const { version } = JSON.parse(readFileSync(join(root, "package.json"), "utf8")) as { version: string };

if (values.help) {
  console.log(USAGE);
  process.exit(0);
}
if (values.version) {
  console.log(version);
  process.exit(0);
}
if (positionals.length > 1) fail(`one folder at a time.\n\n${USAGE}`);
const port = Number(values.port);
if (!/^\d+$/.test(values.port) || port > 65535) fail(`"${values.port}" is not a port number.`);
const project = resolve(positionals[0] ?? ".");
if (!statSync(project, { throwIfNoEntry: false })?.isDirectory()) fail(`${project} is not a folder.`);

const server = createApp({ project, version, settings: new Settings(settingsDir()), ui: join(root, "dist", "ui") });
server.on("error", (err: NodeJS.ErrnoException) => {
  fail(err.code === "EADDRINUSE" ? `port ${port} is already in use. Is agent-factory already open? Otherwise choose another with --port.` : err.message);
});
server.listen(port, "127.0.0.1", () => {
  const url = `http://127.0.0.1:${(server.address() as AddressInfo).port}/`;
  console.log(`agent-factory ${version}\n  Project: ${project}\n  Open:    ${url}\n  Stop:    Ctrl+C`);
  if (!values["no-open"]) openBrowser(url);
});

let closing = false;
for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => {
    if (closing) process.exit(1); // asked twice: do not wait
    closing = true;
    server.close(() => void server.checksEnded().then(() => process.exit(0)));
    server.closeAllConnections(); // also stops an answer at the model server, and commands of the project
  });
}
