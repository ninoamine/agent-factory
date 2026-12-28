/** Text that commands print. Used on both sides. */

const LEFT_OUT = "[some lines left out]";
const MAX_LINE = 500;
const TELLING = /error|fail|fatal|exception|traceback|panic|cannot|can't|could not|unable|no such|no match|not (found|ok|defined|running|set)|undefined|denied|refused|missing|unexpected|expected|assert|invalid|conflict|unhealthy|^E\s|[✖✗✘]/i;

/** Removes colors and other terminal codes, and keeps the last state of a line that was redrawn (R4 of run-checks). */
export function clean(text: string): string {
  return text
    .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, "")
    .replace(/\x1b(?:\[[0-?]*[ -/]*[@-~]|[ -/]*[0-~])/g, "")
    .replace(/\r+\n/g, "\n")
    .replace(/^.*\r(?=[^\n])/gm, "")
    .replace(/[\0-\x08\x0b-\x1f\x7f]/g, "");
}

const size = (lines: string[]): number => lines.reduce((n, l) => n + l.length + 1, 0);

/** Lines from one end of a list, as many as fit. */
function fitting(lines: string[], room: number, fromEnd = false): number {
  let used = 0;
  let n = 0;
  while (n < lines.length && (used += (fromEnd ? lines[lines.length - 1 - n]! : lines[n]!).length + 1) <= room) n++;
  return n;
}

/** Keeps the start and the end of a very long output (R4). */
export function capped(text: string, max: number): string {
  if (text.length <= max) return text;
  const head = text.slice(0, max * 0.2).replace(/[^\n]*$/, "");
  const tail = text.slice(text.length - max * 0.8 + 100).replace(/^[^\n]*\n/, "");
  return `${head}${LEFT_OUT}\n${tail}`;
}

/** The part of an output that explains a failure: its end, and the telling lines before it with their neighbors (R8). */
export function excerpt(text: string, max: number): string {
  if (text.length <= max) return text;
  // The end of a long line matters too: pip lists the newest versions there.
  const lines = text.split("\n").map((l) => (l.length > MAX_LINE ? `${l.slice(0, MAX_LINE / 2)} … ${l.slice(-MAX_LINE / 2)}` : l));
  if (size(lines) <= max) return lines.join("\n");
  const keep = new Set<number>();
  for (let i = lines.length - fitting(lines, max * 0.4, true); i < lines.length; i++) keep.add(i);
  for (let i = 0; i < fitting(lines, max * 0.05); i++) keep.add(i);
  let room = max * 0.5;
  const seen = new Set<string>(); // the same error over and over says it once
  for (const [i, line] of lines.entries()) {
    const same = line.replace(/\d+/g, "0").trim();
    if (keep.has(i) || !TELLING.test(line) || seen.has(same)) continue;
    seen.add(same);
    for (const k of [i, i - 1, i + 1, i - 2, i + 2]) {
      const near = lines[k];
      if (near === undefined || keep.has(k) || near.length + 1 > room) continue;
      keep.add(k);
      room -= near.length + 1;
    }
  }
  const result: string[] = [];
  let last = -1;
  for (const i of [...keep].sort((a, b) => a - b)) {
    if (i !== last + 1) result.push(LEFT_OUT);
    result.push(lines[i]!);
    last = i;
  }
  return result.join("\n");
}

/** The program a command names that is not on this computer, or null. One missing inside a container or a script is not meant. */
export function notInstalled(command: string, output: string): string | null {
  const said =
    /^(?:\S*\/)?(?:sh|bash|dash|zsh): (?:line )?(?:\d+: )?([^\s:]+): (?:command )?not found\s*$/m.exec(output) ??
    /^'?"?([^\s'"]+)'?"? is not recognized as an internal or external command/m.exec(output);
  const programs = command.split(/&&|\|\||[;|&()]/).map((part) => part.trim().split(/\s+/).find((word) => !/^\w+=/.test(word)));
  return said && programs.includes(said[1]) ? said[1]! : null;
}
