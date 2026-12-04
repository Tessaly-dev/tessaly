// SPDX-License-Identifier: Apache-2.0
import type { ReactNode } from "react";

// Markdown renders an agent's reply with a fixed subset of Markdown:
// paragraphs, headings, lists, code blocks, inline code, bold, italics and
// links. It builds React elements only, so HTML in the text shows as text.
// Links open in a new tab, only for http and https, and show their host so
// the text cannot pass for another address. Images show as links and are
// never loaded.
export function Markdown({ text }: { text: string }) {
  return <div className="md">{blocks(text)}</div>;
}

function blocks(text: string): ReactNode[] {
  const out: ReactNode[] = [];
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  let i = 0;
  let para: string[] = [];
  const flush = () => {
    if (para.length > 0) out.push(<p key={out.length}>{inlineLines(para)}</p>);
    para = [];
  };
  while (i < lines.length) {
    const line = lines[i];
    const fence = /^\s*(```|~~~)(.*)$/.exec(line);
    if (fence) {
      flush();
      const code: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trimStart().startsWith(fence[1])) code.push(lines[i++]);
      i++; // the closing fence
      out.push(
        <pre key={out.length} className="md-code">
          <code>{code.join("\n")}</code>
        </pre>,
      );
      continue;
    }
    const heading = /^(#{1,6})\s+(.*)$/.exec(line);
    if (heading) {
      flush();
      out.push(
        <p key={out.length} className="md-h">
          <strong>{inline(heading[2])}</strong>
        </p>,
      );
      i++;
      continue;
    }
    const item = /^\s*([-*+]|\d{1,9}[.)])\s+/;
    if (item.test(line)) {
      flush();
      const ordered = /^\s*\d/.test(line);
      const entries: string[] = [];
      while (i < lines.length && item.test(lines[i])) entries.push(lines[i++].replace(item, ""));
      const children = entries.map((e, j) => <li key={j}>{inline(e)}</li>);
      out.push(ordered ? <ol key={out.length}>{children}</ol> : <ul key={out.length}>{children}</ul>);
      continue;
    }
    if (line.trim() === "") flush();
    else para.push(line);
    i++;
  }
  flush();
  return out;
}

function inlineLines(lines: string[]): ReactNode[] {
  const out: ReactNode[] = [];
  lines.forEach((l, i) => {
    if (i > 0) out.push(<br key={`br${i}`} />);
    out.push(...inline(l, `l${i}`));
  });
  return out;
}

// One pattern finds the next inline token: code, image, link, bare address,
// bold or italics.
const token =
  /`([^`]+)`|!\[([^\]]*)\]\(([^)\s]+)\)|\[([^\]]+)\]\(([^)\s]+)\)|(https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"])|\*\*([^*]+)\*\*|__([^_]+)__|\*([^*\s][^*]*)\*|\b_([^_\s][^_]*)_\b/g;

function inline(text: string, prefix = ""): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  let n = 0;
  const key = () => `${prefix}k${n++}`;
  for (const m of text.matchAll(token)) {
    if (m.index > last) out.push(text.slice(last, m.index));
    last = m.index + m[0].length;
    if (m[1] !== undefined) out.push(<code key={key()}>{m[1]}</code>);
    else if (m[3] !== undefined) out.push(<Link key={key()} href={m[3]} text={`image: ${m[2] || "untitled"}`} />);
    else if (m[5] !== undefined) out.push(<Link key={key()} href={m[5]} text={m[4]} />);
    else if (m[6] !== undefined) out.push(<Link key={key()} href={m[6]} text={m[6]} />);
    else if (m[7] !== undefined || m[8] !== undefined) out.push(<strong key={key()}>{m[7] ?? m[8]}</strong>);
    else out.push(<em key={key()}>{m[9] ?? m[10]}</em>);
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

// safeUrl returns url if it is http or https, else null.
export function safeUrl(url: string): URL | null {
  try {
    const u = new URL(url);
    return u.protocol === "http:" || u.protocol === "https:" ? u : null;
  } catch {
    return null;
  }
}

function Link({ href, text }: { href: string; text: string }) {
  const url = safeUrl(href);
  if (!url) return <>{text}</>;
  const shown = text === href ? text : `${text} (${url.host})`;
  return (
    <a href={url.href} target="_blank" rel="noopener noreferrer" title={url.href}>
      {shown}
    </a>
  );
}
