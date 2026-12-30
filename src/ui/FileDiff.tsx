import { type ReactNode, useMemo } from "react";
import { diff, hunks } from "../shared/diff.ts";
import type { FileChange } from "../shared/types.ts";

/** One changed file, line by line. */
export function FileDiff({ change, closed, children }: { change: FileChange; closed?: boolean; children?: ReactNode }) {
  const { path, before, after } = change;
  const lines = useMemo(() => diff(before ?? "", after ?? ""), [before, after]);
  const added = lines.filter((l) => l.kind === "added").length;
  const removed = lines.filter((l) => l.kind === "removed").length;
  return (
    <details className="diff" open={!closed}>
      <summary>
        {children}
        <code>{path}</code>
        <span className="muted">{before === null ? "New file" : after === null ? "Deleted" : "Changed"}{added > 0 && `, ${added} added`}{removed > 0 && `, ${removed} removed`}</span>
      </summary>
      {lines.length === 0 ? (
        <p className="muted">Empty file</p>
      ) : (
        <div className="lines">
          <table>
            {hunks(lines).map((hunk, i) => (
              <tbody key={i}>
                {hunk.map((l, k) => (
                  <tr key={k} className={l.kind}>
                    <td className="at">{l.new ?? l.old}</td>
                    <td className="sign" aria-label={l.kind === "same" ? undefined : l.kind}>{l.kind === "added" ? "+" : l.kind === "removed" ? "−" : ""}</td>
                    <td className="code">{l.text}</td>
                  </tr>
                ))}
              </tbody>
            ))}
          </table>
        </div>
      )}
    </details>
  );
}
