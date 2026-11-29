// SPDX-License-Identifier: Apache-2.0

// recall and remember keep small choices, such as the last agent used, in
// this browser. Storage can be blocked, so a failure just forgets.
const prefix = "tessaly.last.";

export function recall(key: string): string | null {
  try {
    return localStorage.getItem(prefix + key);
  } catch {
    return null;
  }
}

export function remember(key: string, value: string): void {
  try {
    localStorage.setItem(prefix + key, value);
  } catch {
    // Nothing to do: the choice is not remembered.
  }
}

// pick returns the remembered name when it is still offered, else the first.
export function pick<T extends { name: string }>(items: T[], key: string): T | undefined {
  const last = recall(key);
  return items.find((i) => i.name === last) ?? items[0];
}
