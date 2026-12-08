// SPDX-License-Identifier: Apache-2.0
import { AgentSettings } from "./AgentSettings";
import { Notifications } from "./Notifications";
import type { IssuesApi } from "./issuesApi";
import { LinearSettings } from "./LinearSettings";
import { Passkeys } from "./Passkeys";
import { PermissionSettings } from "./Permissions";
import { Prices } from "./Prices";
import type { PricesApi } from "./pricesApi";
import type { PushApi } from "./pushApi";
import { UpdateSettings } from "./Updates";
import type { AgentsApi } from "./agentsApi";
import { confirmFresh, type PasskeyApi } from "./passkey";
import type { UpdateStatus, UpdatesApi } from "./updatesApi";

export type Section = "agents" | "extensions" | "notifications" | "permissions" | "prices" | "signin" | "updates";

const sections: { key: Section; label: string }[] = [
  { key: "agents", label: "Agents" },
  { key: "extensions", label: "Extensions" },
  { key: "notifications", label: "Notifications" },
  { key: "permissions", label: "Permissions" },
  { key: "prices", label: "Model prices" },
  { key: "signin", label: "Sign-in and passkeys" },
  { key: "updates", label: "Updates" },
];

type Props = {
  section: Section;
  onSection: (s: Section) => void;
  agents: AgentsApi;
  issues: IssuesApi;
  prices: PricesApi;
  passkeys: PasskeyApi;
  push: PushApi;
  updates: UpdatesApi;
  update: UpdateStatus | null;
  onUpdate: (s: UpdateStatus) => void;
  onAgentsChange: () => void;
};

// Settings shows one section at a time, picked from the list beside it.
export function Settings({
  section,
  onSection,
  agents,
  issues,
  prices,
  passkeys,
  push,
  updates,
  update,
  onUpdate,
  onAgentsChange,
}: Props) {
  return (
    <div className="page">
      <header className="page-head">
        <div className="page-title">
          <h1>Settings</h1>
        </div>
      </header>
      <div className="settings">
        <nav className="subnav" aria-label="Settings sections">
          {sections.map((s) => (
            <button
              key={s.key}
              type="button"
              aria-current={section === s.key ? "page" : undefined}
              onClick={() => onSection(s.key)}
            >
              {s.label}
            </button>
          ))}
        </nav>
        <div className="settings-body">
          {section === "agents" && <AgentSettings api={agents} passkeys={passkeys} onChange={onAgentsChange} />}
          {section === "notifications" && <Notifications api={push} />}
          {section === "extensions" && <LinearSettings api={issues} passkeys={passkeys} />}
          {section === "permissions" && <PermissionSettings confirm={() => confirmFresh(passkeys)} />}
          {section === "prices" && <Prices api={prices} />}
          {section === "signin" && <Passkeys api={passkeys} />}
          {section === "updates" && <UpdateSettings api={updates} status={update} onChange={onUpdate} />}
        </div>
      </div>
    </div>
  );
}
