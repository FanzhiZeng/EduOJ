import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { StatusPage } from "./StatusPage";

interface Deferred<T> {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
}

function createDeferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function jsonResponse(body: unknown, ok = true, status = ok ? 200 : 503): Response {
  return {
    ok,
    status,
    json: vi.fn().mockResolvedValue(body),
  } as unknown as Response;
}

function validHealthBody(node = "  vm2  ") {
  return {
    code: 0,
    message: "ok",
    data: { service: "eduoj-api", node },
  };
}

async function flushMicrotasks(rounds = 6) {
  for (let i = 0; i < rounds; i += 1) {
    await Promise.resolve();
  }
}

describe("StatusPage", () => {
  const originalFetch = globalThis.fetch;
  let fetchMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    vi.useFakeTimers();
    fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllTimers();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    globalThis.fetch = originalFetch;
  });

  it("requests /api/v1/healthz with no-store and renders trimmed node name", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody("  vm2  ")));

    render(<StatusPage />);

    expect(screen.getByText("正在连接…")).toBeTruthy();
    const button = screen.getByRole("button", { name: "重新检查" }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);

    await act(async () => {
      await flushMicrotasks();
    });

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe("/api/v1/healthz");
    expect(init.cache).toBe("no-store");
    expect(init.signal).toBeInstanceOf(AbortSignal);
    expect(screen.getByText("vm2")).toBeTruthy();
    expect(screen.getByText(/已连接 · 响应节点/)).toBeTruthy();
    expect(button.disabled).toBe(false);
  });

  it("times out at 5,000ms when request hangs before headers and recovers on retry", async () => {
    let signalA: AbortSignal | undefined;
    fetchMock.mockImplementationOnce((_url: string, init?: RequestInit) => {
      signalA = init?.signal ?? undefined;
      return new Promise<Response>(() => {});
    });
    fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody("vm3")));

    render(<StatusPage />);
    const button = screen.getByRole("button", { name: "重新检查" }) as HTMLButtonElement;

    await act(async () => {
      vi.advanceTimersByTime(4_999);
      await flushMicrotasks();
    });
    expect(screen.getByText("正在连接…")).toBeTruthy();
    expect(button.disabled).toBe(true);
    expect(signalA?.aborted).toBe(false);

    await act(async () => {
      vi.advanceTimersByTime(1);
      await flushMicrotasks();
    });
    expect(screen.getByText("连接超时，请重新检查。")).toBeTruthy();
    expect(button.disabled).toBe(false);
    expect(signalA?.aborted).toBe(true);

    await act(async () => {
      fireEvent.click(button);
      await flushMicrotasks();
    });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(screen.getByText("vm3")).toBeTruthy();
    expect(button.disabled).toBe(false);
  });

  it("times out at 5,000ms when response headers arrive but JSON body reading stalls", async () => {
    let signalA: AbortSignal | undefined;
    const stalledJson = createDeferred<unknown>();

    fetchMock.mockImplementationOnce((_url: string, init?: RequestInit) => {
      signalA = init?.signal ?? undefined;
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => stalledJson.promise,
      } as unknown as Response);
    });
    fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody("vm2")));

    render(<StatusPage />);
    const button = screen.getByRole("button", { name: "重新检查" }) as HTMLButtonElement;

    await act(async () => {
      await flushMicrotasks();
      vi.advanceTimersByTime(4_999);
      await flushMicrotasks();
    });
    expect(screen.getByText("正在连接…")).toBeTruthy();
    expect(button.disabled).toBe(true);
    expect(signalA?.aborted).toBe(false);

    await act(async () => {
      vi.advanceTimersByTime(1);
      await flushMicrotasks();
    });
    expect(screen.getByText("连接超时，请重新检查。")).toBeTruthy();
    expect(button.disabled).toBe(false);
    expect(signalA?.aborted).toBe(true);

    await act(async () => {
      fireEvent.click(button);
      await flushMicrotasks();
    });
    expect(screen.getByText("vm2")).toBeTruthy();
  });

  it("ignores stale response that resolves after timeout and newer successful retry", async () => {
    const staleJson = createDeferred<unknown>();
    let signalA: AbortSignal | undefined;

    fetchMock.mockImplementationOnce((_url: string, init?: RequestInit) => {
      signalA = init?.signal ?? undefined;
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => staleJson.promise,
      } as unknown as Response);
    });
    fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody("new-node")));

    render(<StatusPage />);
    const button = screen.getByRole("button", { name: "重新检查" }) as HTMLButtonElement;

    await act(async () => {
      await flushMicrotasks();
      vi.advanceTimersByTime(5_000);
      await flushMicrotasks();
    });
    expect(signalA?.aborted).toBe(true);
    expect(screen.getByText("连接超时，请重新检查。")).toBeTruthy();

    await act(async () => {
      fireEvent.click(button);
      await flushMicrotasks();
    });
    expect(screen.getByText("new-node")).toBeTruthy();

    // Late resolution from request A ignoring AbortSignal must not overwrite new-node
    await act(async () => {
      staleJson.resolve(validHealthBody("old-node"));
      await flushMicrotasks();
    });
    expect(screen.getByText("new-node")).toBeTruthy();
    expect(screen.queryByText("old-node")).toBeNull();
  });

  it("ignores stale rejection after timeout and newer successful retry", async () => {
    const staleJson = createDeferred<unknown>();

    fetchMock.mockImplementationOnce(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => staleJson.promise,
      } as unknown as Response),
    );
    fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody("new-node")));

    render(<StatusPage />);
    const button = screen.getByRole("button", { name: "重新检查" }) as HTMLButtonElement;

    await act(async () => {
      await flushMicrotasks();
      vi.advanceTimersByTime(5_000);
      await flushMicrotasks();
    });

    await act(async () => {
      fireEvent.click(button);
      await flushMicrotasks();
    });
    expect(screen.getByText("new-node")).toBeTruthy();

    await act(async () => {
      staleJson.reject(new Error("late network failure"));
      await flushMicrotasks();
    });
    expect(screen.getByText("new-node")).toBeTruthy();
    expect(screen.queryByText("连接失败，请确认 API 已启动。")).toBeNull();
  });

  it("aborts in-flight fetch and clears timer on unmount", async () => {
    let signalA: AbortSignal | undefined;
    fetchMock.mockImplementationOnce((_url: string, init?: RequestInit) => {
      signalA = init?.signal ?? undefined;
      return new Promise<Response>(() => {});
    });

    const { unmount } = render(<StatusPage />);
    expect(signalA?.aborted).toBe(false);
    expect(vi.getTimerCount()).toBe(1);

    unmount();
    expect(signalA?.aborted).toBe(true);
    expect(vi.getTimerCount()).toBe(0);

    await act(async () => {
      vi.advanceTimersByTime(10_000);
      await flushMicrotasks();
    });
  });

  const invalidCases: Array<{ name: string; setup: () => void }> = [
    {
      name: "empty node string",
      setup: () => fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody(""))),
    },
    {
      name: "whitespace-only node string",
      setup: () => fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody("   \t\n  "))),
    },
    {
      name: "missing node field",
      setup: () =>
        fetchMock.mockResolvedValueOnce(
          jsonResponse({ code: 0, message: "ok", data: { service: "eduoj-api" } }),
        ),
    },
    {
      name: "non-string node field",
      setup: () =>
        fetchMock.mockResolvedValueOnce(
          jsonResponse({ code: 0, message: "ok", data: { service: "eduoj-api", node: 123 } }),
        ),
    },
    {
      name: "wrong message field",
      setup: () =>
        fetchMock.mockResolvedValueOnce(
          jsonResponse({ code: 0, message: "degraded", data: { service: "eduoj-api", node: "vm2" } }),
        ),
    },
    {
      name: "missing message field",
      setup: () =>
        fetchMock.mockResolvedValueOnce(
          jsonResponse({ code: 0, data: { service: "eduoj-api", node: "vm2" } }),
        ),
    },
    {
      name: "non-zero code",
      setup: () =>
        fetchMock.mockResolvedValueOnce(
          jsonResponse({ code: 1, message: "ok", data: { service: "eduoj-api", node: "vm2" } }),
        ),
    },
    {
      name: "wrong service name",
      setup: () =>
        fetchMock.mockResolvedValueOnce(
          jsonResponse({ code: 0, message: "ok", data: { service: "eduoj-worker", node: "vm2" } }),
        ),
    },
    {
      name: "null JSON body",
      setup: () => fetchMock.mockResolvedValueOnce(jsonResponse(null)),
    },
    {
      name: "invalid JSON body",
      setup: () =>
        fetchMock.mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: vi.fn().mockRejectedValue(new SyntaxError("Unexpected token")),
        } as unknown as Response),
    },
    {
      name: "non-2xx HTTP status (503)",
      setup: () => fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody("vm2"), false, 503)),
    },
    {
      name: "network error",
      setup: () => fetchMock.mockRejectedValueOnce(new TypeError("Failed to fetch")),
    },
  ];

  it.each(invalidCases)(
    "shows error state and recovers to trimmed vm2 on retry when response has $name",
    async ({ setup }) => {
      setup();
      fetchMock.mockResolvedValueOnce(jsonResponse(validHealthBody("  vm2  ")));

      render(<StatusPage />);
      const button = screen.getByRole("button", { name: "重新检查" }) as HTMLButtonElement;

      await act(async () => {
        await flushMicrotasks();
      });

      expect(screen.getByText("连接失败，请确认 API 已启动。")).toBeTruthy();
      expect(button.disabled).toBe(false);

      await act(async () => {
        fireEvent.click(button);
        await flushMicrotasks();
      });

      expect(screen.getByText("vm2")).toBeTruthy();
      expect(screen.queryByText("连接失败，请确认 API 已启动。")).toBeNull();
      expect(button.disabled).toBe(false);
    },
  );
});
