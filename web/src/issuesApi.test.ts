// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it, vi } from "vitest";
import { issuesApi } from "./issuesApi";

function reply(status: number, body: unknown): typeof fetch {
  return vi.fn(async () => new Response(JSON.stringify(body), { status })) as unknown as typeof fetch;
}

describe("issuesApi", () => {
  it("lists a repo's issues with an encoded search", async () => {
    const fetcher = reply(200, [{ ref: "12", label: "#12", title: "Fix", url: "https://github.com/a/b/issues/12" }]);
    await expect(issuesApi(fetcher).list(3, " label:bug & x ")).resolves.toHaveLength(1);
    expect(fetcher).toHaveBeenCalledWith("/api/v1/repos/3/issues?q=label%3Abug%20%26%20x", { headers: { Accept: "application/json" } });
  });

  it("leaves out an empty search", async () => {
    const fetcher = reply(200, []);
    await issuesApi(fetcher).list(3, "  ");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/repos/3/issues", { headers: { Accept: "application/json" } });
  });

  it("encodes the issue key", async () => {
    const fetcher = reply(200, { ref: "12", label: "#12", title: "", url: "", prompt: "p" });
    await issuesApi(fetcher).get(3, "../12");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/repos/3/issues/..%2F12", { headers: { Accept: "application/json" } });
  });

  it("uses the daemon's error message", async () => {
    await expect(issuesApi(reply(409, { error: "only GitHub repos are supported for now" })).list(1, "")).rejects.toThrow(
      "only GitHub",
    );
  });
});
