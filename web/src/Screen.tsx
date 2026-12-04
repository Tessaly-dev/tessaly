// SPDX-License-Identifier: Apache-2.0
import { useEffect, useLayoutEffect, useRef, useState, type MutableRefObject } from "react";
import { Terminal as XTerm } from "@xterm/xterm";
import { connectTerminal, terminalProtocols, terminalUrl, type TermLike } from "./terminalSession";

const enterDelayMs = 50;
// The daemon starts each terminal at this size, so the screen view keeps it.
const rows = 30;
const cols = 120;

type Props = {
  workspaceId: number;
  session: string;
  onClose?: () => void;
  input?: MutableRefObject<((data: string) => void) | null>;
};

// Screen shows a terminal agent's screen as plain text, for agents that do
// not speak ACP. It reads the same terminal stream as the Terminal view
// into a terminal that is never drawn, and shows its text: colours and
// control codes are gone, and nothing in it can run.
export function Screen({ workspaceId, session, onClose, input }: Props) {
  const [text, setText] = useState("");
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const ref = useRef<HTMLPreElement>(null);

  useEffect(() => {
    const term = new XTerm({ rows, cols, scrollback: 500 });
    let frame = 0;
    let live = true;
    const show = () => {
      frame = 0;
      if (live) setText(screenText(term));
    };
    const like: TermLike = {
      write: (data) =>
        term.write(data, () => {
          if (!frame) frame = window.requestAnimationFrame(show);
        }),
      onData: (cb) => term.onData(cb),
      onResize: (cb) => term.onResize(cb),
      rows,
      cols,
    };
    const end = connectTerminal(like, new WebSocket(terminalUrl(workspaceId), terminalProtocols()), () => onCloseRef.current?.());
    if (input)
      // paste needs the textarea of an opened terminal, so this wraps the
      // text in bracketed paste marks itself, as paste does.
      input.current = (data) => {
        const text = data.replace(/\r?\n/g, "\r");
        term.input(term.modes.bracketedPasteMode ? `\x1b[200~${text}\x1b[201~` : text, true);
        window.setTimeout(() => live && term.input("\r", true), enterDelayMs);
      };
    return () => {
      live = false;
      window.cancelAnimationFrame(frame);
      if (input) input.current = null;
      end();
      term.dispose();
    };
  }, [workspaceId, session, input]);

  useLayoutEffect(() => {
    if (ref.current) ref.current.scrollTop = ref.current.scrollHeight;
  }, [text]);

  return (
    <pre className="screen" ref={ref} aria-label="Agent screen as text">
      {text || "Waiting for output..."}
    </pre>
  );
}

// screenText returns the terminal's lines as text, without trailing blank
// lines.
export function screenText(term: Pick<XTerm, "buffer">): string {
  const buf = term.buffer.active;
  const lines: string[] = [];
  for (let i = 0; i < buf.length; i++) lines.push(buf.getLine(i)?.translateToString(true) ?? "");
  while (lines.length > 0 && lines[lines.length - 1].trim() === "") lines.pop();
  return lines.join("\n");
}
