import { afterEach, describe, expect, it, vi } from "vitest";

const good = () =>
  new Response(
    JSON.stringify({ accessToken: "test-token", mustChangePassword: false }),
    { status: 200, headers: { "Content-Type": "application/json" } },
  );
afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});
describe("student session", () => {
  it("publishes successful login and retains state when logout fails", async () => {
    vi.stubGlobal("BroadcastChannel", undefined);
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(good())
      .mockRejectedValueOnce(new Error("offline"));
    vi.stubGlobal("fetch", fetch);
    const api = await import("./api");
    const listener = vi.fn();
    api.onSessionChanged(listener);
    await api.login("student", "password");
    expect(api.hasSession()).toBe(true);
    expect(listener).toHaveBeenCalledOnce();
    await expect(api.logout()).rejects.toThrow("offline");
    expect(api.hasSession()).toBe(true);
  });
  it("does not silently treat a refresh failure as an empty session", async () => {
    vi.stubGlobal("BroadcastChannel", undefined);
    vi.stubGlobal("navigator", {
      locks: {
        request: async (_name: string, fn: () => Promise<void>) => fn(),
      },
    });
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ code: "SERVER_ERROR" }), {
          status: 500,
        }),
      ),
    );
    const api = await import("./api");
    await expect(api.refresh()).rejects.toMatchObject({ status: 500 });
  });
  it("fails safely if shared refresh locking is unavailable", async () => {
    vi.stubGlobal("BroadcastChannel", undefined);
    vi.stubGlobal("navigator", {});
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    const api = await import("./api");
    await expect(api.refresh()).rejects.toMatchObject({
      code: "REFRESH_UNAVAILABLE",
    });
    expect(fetch).not.toHaveBeenCalled();
  });
});

it("serializes fallback refreshes using only an IndexedDB lease", async () => {
  vi.stubGlobal("navigator", {});
  let stored: { owner: string; expiresAt: number } | undefined;
  let queue: Promise<void> = Promise.resolve();
  const database = {
    close: vi.fn(),
    transaction: () => {
      const transaction: {
        oncomplete: (() => void) | null;
        onerror: (() => void) | null;
        onabort: (() => void) | null;
        objectStore: () => unknown;
      } = {
        oncomplete: null,
        onerror: null,
        onabort: null,
        objectStore: () => ({
          get: () => {
            const request: {
              result: typeof stored;
              onsuccess: (() => void) | null;
            } = { result: undefined, onsuccess: null };
            queue = queue.then(() => {
              request.result = stored;
              request.onsuccess?.();
              transaction.oncomplete?.();
            });
            return request;
          },
          put: (value: typeof stored) => {
            stored = value;
          },
          delete: () => {
            stored = undefined;
          },
        }),
      };
      return transaction;
    },
  };
  vi.stubGlobal("indexedDB", {
    open: () => {
      const request: {
        result: typeof database;
        onsuccess: (() => void) | null;
      } = { result: database, onsuccess: null };
      queueMicrotask(() => request.onsuccess?.());
      return request;
    },
  });
  const { withRefreshLock } = await import("./refreshLock");
  const events: string[] = [];
  let release: () => void = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  const first = withRefreshLock(async () => {
    events.push("first-start");
    await held;
    events.push("first-end");
  });
  await vi.waitFor(() => expect(events).toEqual(["first-start"]));
  const second = withRefreshLock(async () => {
    events.push("second");
  });
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(events).toEqual(["first-start"]);
  release();
  await Promise.all([first, second]);
  expect(events).toEqual(["first-start", "first-end", "second"]);
  expect(stored).toBeUndefined();
});
