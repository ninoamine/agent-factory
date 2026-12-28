export interface DiffLine {
  kind: "same" | "added" | "removed";
  text: string;
  /** Line numbers, counted from 1. */
  old?: number;
  new?: number;
}

const lines = (text: string): string[] => (text === "" ? [] : text.replace(/\n$/, "").split("\n"));

/** Above this many comparisons the middle of the file is shown as replaced. */
const LIMIT = 4_000_000;

/** A line by line comparison: the longest common part, after cutting equal ends. */
export function diff(before: string, after: string): DiffLine[] {
  const a = lines(before);
  const b = lines(after);
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) start++;
  let end = 0;
  while (end < a.length - start && end < b.length - start && a[a.length - 1 - end] === b[b.length - 1 - end]) end++;
  const n = a.length - start - end;
  const m = b.length - start - end;

  const out: DiffLine[] = [];
  const same = (i: number, j: number) => out.push({ kind: "same", text: a[i]!, old: i + 1, new: j + 1 });
  const removed = (i: number) => out.push({ kind: "removed", text: a[i]!, old: i + 1 });
  const added = (j: number) => out.push({ kind: "added", text: b[j]!, new: j + 1 });

  for (let i = 0; i < start; i++) same(i, i);
  let i = 0;
  let j = 0;
  if (n * m <= LIMIT) {
    // common[i][j]: length of the longest common part of what follows i and j
    const common = new Uint32Array((n + 1) * (m + 1));
    const at = (x: number, y: number) => x * (m + 1) + y;
    for (let x = n - 1; x >= 0; x--) {
      for (let y = m - 1; y >= 0; y--) {
        common[at(x, y)] = a[start + x] === b[start + y] ? common[at(x + 1, y + 1)]! + 1 : Math.max(common[at(x + 1, y)]!, common[at(x, y + 1)]!);
      }
    }
    while (i < n && j < m) {
      if (a[start + i] === b[start + j]) same(start + i++, start + j++);
      else if (common[at(i + 1, j)]! >= common[at(i, j + 1)]!) removed(start + i++);
      else added(start + j++);
    }
  }
  while (i < n) removed(start + i++);
  while (j < m) added(start + j++);
  for (let k = end; k > 0; k--) same(a.length - k, b.length - k);
  // The last line may differ only by its line break, which no line above shows.
  if (before !== after && out.every((l) => l.kind === "same") && out.length > 0) {
    const last = out.pop()!;
    out.push({ kind: "removed", text: last.text, old: last.old! }, { kind: "added", text: last.text, new: last.new! });
  }
  return out;
}

/** The changed parts with a few lines around each. */
export function hunks(all: DiffLine[], around = 3): DiffLine[][] {
  const keep = new Set<number>();
  all.forEach((l, i) => {
    if (l.kind !== "same") for (let k = i - around; k <= i + around; k++) keep.add(k);
  });
  const out: DiffLine[][] = [];
  all.forEach((l, i) => {
    if (!keep.has(i)) return;
    if (!keep.has(i - 1) || out.length === 0) out.push([]);
    out.at(-1)!.push(l);
  });
  return out;
}
