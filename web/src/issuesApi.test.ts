// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it, vi } from "vitest";
import { issuesApi } from "./issuesApi";

function reply(status: number, body: unknown): typeof fetch {
  return vi.fn(async () => new Response(JSON.stringify(body), { status })) as unknown as typeof fetch;
}

const json = { headers: { Accept: "application/json" } };

describe("issuesApi", () => {
  it("lists a repo's GitHub issues with an encoded search", async () => {
    const fetcher = reply(200, [{ ref: "12", label: "#12", title: "Fix", url: "https://github.com/a/b/issues/12" }]);
    await expect(issuesApi(fetcher).list("github", 3, " label:bug & x ")).resolves.toHaveLength(1);
    expect(fetcher).toHaveBeenCalledWith("/api/v1/repos/3/issues?q=label%3Abug%20%26%20x", json);
  });

  it("lists Linear issues without a repo, and leaves out an empty search", async () => {
    const fetcher = reply(200, []);
    await issuesApi(fetcher).list("linear", 3, "  ");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/linear/issues", json);
  });

  it("encodes the issue key", async () => {
    const fetcher = reply(200, { ref: "12", label: "#12", title: "", url: "", prompt: "p" });
    await issuesApi(fetcher).get("github", 3, "../12");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/repos/3/issues/..%2F12", json);
    await issuesApi(fetcher).get("linear", 3, "ENG-12");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/linear/issues/ENG-12", json);
  });

  it("saves Linear settings and the key", async () => {
    const fetcher = reply(200, { enabled: true, team: "ENG", hasKey: true });
    const api = issuesApi(fetcher);
    await api.setLinear(true, "ENG");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/extensions/linear", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ enabled: true, team: "ENG" }),
    });
    await api.setLinearKey("lin_api_x");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/extensions/linear/key", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ key: "lin_api_x" }),
    });
    await api.removeLinearKey();
    expect(fetcher).toHaveBeenCalledWith("/api/v1/extensions/linear/key", { method: "DELETE" });
  });

  it("uses the daemon's error message", async () => {
    await expect(issuesApi(reply(409, { error: "only GitHub repos are supported for now" })).list("github", 1, "")).rejects.toThrow(
      "only GitHub",
    );
  });
});
