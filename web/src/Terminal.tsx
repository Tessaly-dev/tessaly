// SPDX-License-Identifier: Apache-2.0
import { useEffect, useRef, type MutableRefObject } from "react";
import { Terminal as XTerm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { connectTerminal, terminalProtocols, terminalUrl } from "./terminalSession";

const enterDelayMs = 50;

type Props = {
  workspaceId: number;
  // session changes when the agent starts or stops, so the view reconnects.
  session: string;
  onClose?: () => void;
  // input, when given, is set to a function that sends a message to the
  // agent as if you had typed it and pressed Enter.
  input?: MutableRefObject<((data: string) => void) | null>;
  // scripts shows the workspace's script output instead of its agent.
  scripts?: boolean;
};

// Terminal shows a workspace's agent terminal live, and sends keystrokes to it.
export function Terminal({ workspaceId, session, onClose, input, scripts }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const term = new XTerm({ convertEol: false, cursorBlink: true, fontSize: 13, scrollback: 5000 });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    fit.fit();

    const end = connectTerminal(term, new WebSocket(terminalUrl(workspaceId, window.location, scripts ? "scripts/terminal" : "terminal"), terminalProtocols()), () => onCloseRef.current?.());
    const observer = new ResizeObserver(() => fit.fit());
    observer.observe(el);
    let live = true;
    // paste keeps a multi-line message in one piece where the agent supports
    // it. Enter follows a moment later, so the agent sees it as a key press
    // and not as part of the pasted text.
    if (input)
      input.current = (text) => {
        term.paste(text);
        window.setTimeout(() => live && term.input("\r", true), enterDelayMs);
      };
    return () => {
      live = false;
      if (input) input.current = null;
      observer.disconnect();
      end();
      term.dispose();
    };
  }, [workspaceId, session, input, scripts]);

  return <div className="terminal" ref={ref} aria-label={scripts ? "Script output" : "Agent terminal"} />;
}
