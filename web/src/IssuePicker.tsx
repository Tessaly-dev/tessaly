// SPDX-License-Identifier: Apache-2.0
import { useState } from "react";
import type { Issue, IssueDetail, IssuesApi, Source } from "./issuesApi";
import { SearchPicker } from "./SearchPicker";

type Props = {
  repoId: number;
  // linear shows a choice between the repo's GitHub issues and Linear.
  linear: boolean;
  api: IssuesApi;
  onPick: (issue: IssueDetail) => void;
  onClose: () => void;
};

// IssuePicker lists the repo's open issues, with a search, and reads the
// one you pick.
export function IssuePicker({ repoId, linear, api, onPick, onClose }: Props) {
  const [source, setSource] = useState<Source>("github");
  return (
    <SearchPicker<Issue>
      label="Open issues"
      what="issues"
      placeholder={source === "linear" ? "Search, or type an issue key such as ENG-12" : "Search, or type an issue number"}
      load={(q) => api.list(source, repoId, q)}
      reloadKey={`${repoId}:${source}`}
      row={(is) => ({ key: is.ref, label: is.label, title: is.title })}
      onPick={async (is) => onPick(await api.get(source, repoId, is.ref))}
      onClose={onClose}
    >
      {linear && (
        <div className="choices" role="radiogroup" aria-label="Issues from">
          {(["github", "linear"] as const).map((s) => (
            <label key={s} className={s === source ? "choice on" : "choice"}>
              <input type="radio" name="issue-source" value={s} checked={s === source} onChange={() => setSource(s)} />
              {s === "github" ? "GitHub" : "Linear"}
            </label>
          ))}
        </div>
      )}
    </SearchPicker>
  );
}
