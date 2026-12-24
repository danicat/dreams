// Copyright 2026 Daniela Petruzalek
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { connectAndBindTheme } from "@danicat/mcp-app-kit-ui";

function createMockRoot() {
  const attrs = new Map();
  const props = new Map();
  return {
    attrs,
    props,
    setAttribute(name, value) {
      attrs.set(name, String(value));
    },
    getAttribute(name) {
      return attrs.has(name) ? attrs.get(name) : null;
    },
    removeAttribute(name) {
      attrs.delete(name);
    },
    style: {
      colorScheme: "",
      get length() {
        return props.size;
      },
      item(index) {
        return Array.from(props.keys())[index] ?? "";
      },
      setProperty(name, value) {
        props.set(name, String(value));
      },
      getPropertyValue(name) {
        return props.get(name) ?? "";
      },
      removeProperty(name) {
        const prev = props.get(name) ?? "";
        props.delete(name);
        return prev;
      },
    },
  };
}

function createMockHostApp(initialContext) {
  let currentContext = initialContext;
  const listeners = new Set();
  return {
    async connect() {},
    getHostContext() {
      return currentContext;
    },
    addEventListener(event, handler) {
      if (event === "hostcontextchanged") {
        listeners.add(handler);
      }
    },
    removeEventListener(event, handler) {
      if (event === "hostcontextchanged") {
        listeners.delete(handler);
      }
    },
    emitHostContextChanged(nextContext) {
      currentContext = nextContext;
      for (const handler of listeners) {
        handler(nextContext);
      }
    },
  };
}

describe("Dreams theme override isolation", () => {
  it("Host Dark -> Explicit Light -> hostcontextchanged -> Back to System clears and restores :root inline CSS vars", async () => {
    const root = createMockRoot();
    const darkHostCtx = {
      theme: "dark",
      styles: {
        variables: {
          "--color-background-primary": "#181a20",
          "--color-text-primary": "#f1f5f9",
          "--color-border-primary": "#334155",
        },
      },
    };
    const app = createMockHostApp(darkHostCtx);
    let pref = "system";

    const binding = await connectAndBindTheme(app, {
      root,
      getThemePreference: () => pref,
    });

    // 1. System mode follows Dark host and applies host CSS variables.
    assert.equal(root.getAttribute("data-theme"), "dark");
    assert.equal(root.style.getPropertyValue("--color-background-primary"), "#181a20");
    assert.equal(root.style.getPropertyValue("--color-text-primary"), "#f1f5f9");

    // 2. Explicit Light override strips all host inline --color-* variables on :root.
    pref = "light";
    binding.setPreference("light");
    assert.equal(root.getAttribute("data-theme"), "light");
    assert.equal(root.style.colorScheme, "light");
    assert.equal(root.style.getPropertyValue("--color-background-primary"), "");
    assert.equal(root.style.getPropertyValue("--color-text-primary"), "");
    assert.equal(root.style.getPropertyValue("--color-border-primary"), "");

    // 3. Subsequent hostcontextchanged events must NOT clobber explicit Light override.
    const updatedDarkHostCtx = {
      theme: "dark",
      styles: {
        variables: {
          "--color-background-primary": "#111318",
          "--color-text-primary": "#ffffff",
        },
      },
    };
    app.emitHostContextChanged(updatedDarkHostCtx);
    assert.equal(root.getAttribute("data-theme"), "light");
    assert.equal(root.style.getPropertyValue("--color-background-primary"), "");
    assert.equal(root.style.getPropertyValue("--color-text-primary"), "");

    // 4. Returning to System mode replays the latest cached host context cleanly.
    pref = "system";
    binding.setPreference("system");
    assert.equal(root.getAttribute("data-theme"), "dark");
    assert.equal(root.style.getPropertyValue("--color-background-primary"), "#111318");
    assert.equal(root.style.getPropertyValue("--color-text-primary"), "#ffffff");

    binding();
  });

  it("Host Light -> Explicit Dark -> hostcontextchanged -> Back to System isolates host tokens", async () => {
    const root = createMockRoot();
    const lightHostCtx = {
      theme: "light",
      styles: {
        variables: {
          "--color-background-primary": "#ffffff",
          "--color-text-primary": "#111827",
        },
      },
    };
    const app = createMockHostApp(lightHostCtx);
    let pref = "system";

    const binding = await connectAndBindTheme(app, {
      root,
      getThemePreference: () => pref,
    });

    assert.equal(root.getAttribute("data-theme"), "light");
    assert.equal(root.style.getPropertyValue("--color-background-primary"), "#ffffff");

    pref = "dark";
    binding.setPreference("dark");
    assert.equal(root.getAttribute("data-theme"), "dark");
    assert.equal(root.style.colorScheme, "dark");
    assert.equal(root.style.getPropertyValue("--color-background-primary"), "");
    assert.equal(root.style.getPropertyValue("--color-text-primary"), "");

    app.emitHostContextChanged(lightHostCtx);
    assert.equal(root.getAttribute("data-theme"), "dark");
    assert.equal(root.style.getPropertyValue("--color-background-primary"), "");

    pref = "system";
    binding.setPreference("system");
    assert.equal(root.getAttribute("data-theme"), "light");
    assert.equal(root.style.getPropertyValue("--color-background-primary"), "#ffffff");

    binding();
  });
});
