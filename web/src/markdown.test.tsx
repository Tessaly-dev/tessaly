// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render } from "@testing-library/react";
import { Markdown, safeUrl } from "./markdown";

afterEach(cleanup);

function html(text: string): HTMLElement {
  return render(<Markdown text={text} />).container;
}

describe("Markdown", () => {
  it("renders the subset", () => {
    const el = html("# Title\n\nSome **bold**, *italic* and `code`.\nNext line\n\n- one\n- two\n\n1. first\n\n```go\nfmt.Println(1)\n```");
    expect(el.querySelector(".md-h strong")?.textContent).toBe("Title");
    expect(el.querySelector("p:not(.md-h) strong")?.textContent).toBe("bold");
    expect(el.querySelector("em")?.textContent).toBe("italic");
    expect(el.querySelector("p code")?.textContent).toBe("code");
    expect(el.querySelector("br")).toBeTruthy();
    expect(el.querySelectorAll("ul li").length).toBe(2);
    expect(el.querySelectorAll("ol li").length).toBe(1);
    expect(el.querySelector("pre code")?.textContent).toBe("fmt.Println(1)");
  });

  it("shows HTML as text and never makes elements from it", () => {
    const el = html('<img src=x onerror="alert(1)"><script>alert(2)</script> <a href="javascript:alert(3)">x</a>');
    expect(el.querySelector("img")).toBeNull();
    expect(el.querySelector("script")).toBeNull();
    expect(el.querySelector("a")).toBeNull();
    expect(el.textContent).toContain("<script>alert(2)</script>");
  });

  it("links only http and https, opens them safely and shows the host", () => {
    const el = html("[docs](https://tessaly.dev/docs) [bad](javascript:alert(1)) [data](data:text/html,hi) https://example.com/a.");
    const links = Array.from(el.querySelectorAll("a"));
    expect(links.map((a) => a.getAttribute("href"))).toEqual(["https://tessaly.dev/docs", "https://example.com/a"]);
    expect(links[0].textContent).toBe("docs (tessaly.dev)");
    for (const a of links) {
      expect(a.getAttribute("target")).toBe("_blank");
      expect(a.getAttribute("rel")).toBe("noopener noreferrer");
    }
    expect(el.textContent).toContain("bad");
  });

  it("never loads images", () => {
    const el = html("![logo](https://evil.example/track.png)");
    expect(el.querySelector("img")).toBeNull();
    expect(el.querySelector("a")?.textContent).toBe("image: logo (evil.example)");
  });
});

describe("safeUrl", () => {
  it("accepts only http and https", () => {
    expect(safeUrl("https://a.b/")).toBeTruthy();
    expect(safeUrl("http://a.b/")).toBeTruthy();
    for (const bad of ["javascript:alert(1)", "data:text/html,x", "file:///etc/passwd", "vbscript:x", "/relative", "nonsense"]) {
      expect(safeUrl(bad)).toBeNull();
    }
  });
});
