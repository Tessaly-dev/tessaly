// SPDX-License-Identifier: Apache-2.0
import { useCallback, useEffect, useState } from "react";
import type { PushApi, PushStatus, Support } from "./pushApi";

const why: Record<Exclude<Support, { ok: true }>["reason"], string> = {
  insecure:
    "Browsers only allow notifications on https or on localhost. Open Tessaly at an https address, such as one from a reverse proxy, or through an SSH tunnel to localhost.",
  "ios-home-screen":
    "On iPhone and iPad, add Tessaly to your Home Screen first: tap Share, then Add to Home Screen. Open it from there and come back to this page.",
  unsupported: "This browser cannot get push notifications.",
  blocked: "This browser blocks notifications for this site. Allow them in the site settings, then reload.",
};

// Notifications turns push notifications on or off for this browser and
// lists every browser that gets them.
export function Notifications({ api }: { api: PushApi }) {
  const [status, setStatus] = useState<PushStatus | null>(null);
  const [mine, setMine] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [note, setNote] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const support = api.support();

  const refresh = useCallback(async () => {
    try {
      const [s, id] = await Promise.all([api.status(), api.thisBrowser().catch(() => null)]);
      setStatus(s);
      setMine(id !== null && s.browsers.some((b) => b.id === id) ? id : null);
    } catch (err) {
      setError(errorText(err));
    }
  }, [api]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError(null);
    setNote(null);
    try {
      await action();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
      await refresh();
    }
  }

  return (
    <section aria-labelledby="notifications-title">
      <h2 id="notifications-title">Notifications</h2>
      <p>
        Get a notification when a workspace needs you: an agent waits for your reply or approval, work is ready to
        review, or something failed. Tessaly sends it straight to your browser&apos;s push service, encrypted so only
        your browser can read it. It never includes agent output.
      </p>
      {support.ok ? (
        <div className="actions">
          {mine === null ? (
            <button
              type="button"
              className="primary"
              disabled={busy || status === null}
              onClick={() =>
                void run(async () => {
                  if (status) setMine(await api.turnOn(status.publicKey));
                })
              }
            >
              Turn on for this browser
            </button>
          ) : (
            <button type="button" disabled={busy} onClick={() => void run(() => api.turnOff(mine))}>
              Turn off for this browser
            </button>
          )}
        </div>
      ) : (
        <p className="hint">{why[support.reason]}</p>
      )}
      {status === null && !error && <p>Loading...</p>}
      {status && status.browsers.length > 0 && (
        <>
          <h3>Browsers that get notifications</h3>
          <ul className="repos">
            {status.browsers.map((b) => (
              <li key={b.id}>
                <strong>{b.label}</strong>{" "}
                <span className="hint">
                  {b.id === mine ? "this browser, " : ""}added {new Date(b.createdAt).toLocaleDateString()}
                </span>{" "}
                <button
                  type="button"
                  disabled={busy}
                  aria-label={`Remove ${b.label}`}
                  onClick={() => void run(() => (b.id === mine ? api.turnOff(b.id) : api.remove(b.id)))}
                >
                  Remove
                </button>
              </li>
            ))}
          </ul>
          <div className="actions">
            <button
              type="button"
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  const sent = await api.test();
                  setNote(sent === 1 ? "Sent a test to 1 browser." : `Sent a test to ${sent} browsers.`);
                })
              }
            >
              Send a test notification
            </button>
          </div>
        </>
      )}
      {note && <p role="status">{note}</p>}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
