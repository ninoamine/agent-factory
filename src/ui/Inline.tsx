/** `code` and **bold**, the only marks models use inside a line. */
export function Inline({ text }: { text: string }) {
  return text.split(/(`[^`\n]+`|\*\*[^*\n]+\*\*)/).map((part, i) =>
    part.startsWith("`") && part.length > 2 ? <code key={i}>{part.slice(1, -1)}</code> : part.startsWith("**") && part.length > 4 ? <strong key={i}>{part.slice(2, -2)}</strong> : part,
  );
}
