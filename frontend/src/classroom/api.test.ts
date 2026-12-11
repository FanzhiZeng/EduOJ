import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, explain, login, logout } from "./api";

function makeResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: vi.fn().mockResolvedValue(body),
  } as unknown as Response;
}

describe("classroom api client", () => {
  const originalFetch = globalThis.fetch;
  let fetchMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(async () => {
    // Reset module-level token state cleanly after each test.
    fetchMock.mockResolvedValueOnce(makeResponse({ code: 0, message: "ok", data: null }, 200));
    await logout().catch(() => {});
    vi.unstubAllGlobals();
    globalThis.fetch = originalFetch;
  });

  it("refreshes access token once on 401 and retries with new bearer token", async () => {
    fetchMock
      .mockResolvedValueOnce(makeResponse({ code: 1, message: "登录已过期", data: null }, 401))
      .mockResolvedValueOnce(makeResponse({ code: 0, message: "ok", data: { access_token: "fresh-jwt" } }, 200))
      .mockResolvedValueOnce(makeResponse({ code: 0, message: "ok", data: [{ id: 1 }] }, 200));

    const courses = await api<{ id: number }[]>("/courses");
    expect(courses).toEqual([{ id: 1 }]);
    expect(fetchMock).toHaveBeenCalledTimes(3);

    const retryInit = fetchMock.mock.calls[2][1] as RequestInit;
    expect((retryInit.headers as Record<string, string>).Authorization).toBe("Bearer fresh-jwt");
  });

  it("prevents in-flight refresh from restoring token after logout", async () => {
    let resolveRefresh!: (resp: Response) => void;
    let refreshStarted!: () => void;
    const onRefreshStarted = new Promise<void>((res) => {
      refreshStarted = res;
    });
    const refreshPromise = new Promise<Response>((res) => {
      resolveRefresh = res;
    });

    let coursesCalls = 0;
    let lastCoursesAuth: string | undefined;
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      if (url === "/api/v1/auth/login") {
        return Promise.resolve(makeResponse({ code: 0, message: "ok", data: { access_token: "tok-1" } }, 200));
      }
      if (url === "/api/v1/me") {
        return Promise.resolve(makeResponse({ code: 0, message: "ok", data: { id: 1, username: "s", display_name: "S", global_role: "user" } }, 200));
      }
      if (url === "/api/v1/courses") {
        coursesCalls += 1;
        lastCoursesAuth = (init?.headers as Record<string, string>)?.Authorization;
        return Promise.resolve(makeResponse({ code: 1, message: "请登录", data: null }, 401));
      }
      if (url === "/api/v1/auth/refresh") {
        refreshStarted();
        return refreshPromise;
      }
      if (url === "/api/v1/auth/logout") {
        return Promise.resolve(makeResponse({ code: 0, message: "ok", data: null }, 200));
      }
      return Promise.resolve(makeResponse({ code: 1, message: "unexpected", data: null }, 404));
    });

    await login("s", "password123");
    const pendingCall = api("/courses").catch((e) => e);
    await onRefreshStarted;

    await logout();
    resolveRefresh(makeResponse({ code: 0, message: "ok", data: { access_token: "stale-tok" } }, 200));
    await pendingCall;

    expect(coursesCalls).toBe(2);
    // Retry call after logout must NOT carry stale-tok.
    expect(lastCoursesAuth).toBeUndefined();
  });

  it("surfaces HTTP status cleanly for non-JSON error pages (e.g. Nginx 502 HTML)", async () => {
    fetchMock.mockResolvedValueOnce({
      ok: false,
      status: 502,
      json: vi.fn().mockRejectedValue(new SyntaxError("Unexpected token <")),
    } as unknown as Response);

    await expect(api("/courses")).rejects.toThrow(ApiError);
    fetchMock.mockResolvedValueOnce({
      ok: false,
      status: 502,
      json: vi.fn().mockRejectedValue(new SyntaxError("Unexpected token <")),
    } as unknown as Response);
    try {
      await api("/courses");
    } catch (e) {
      expect(e).toBeInstanceOf(ApiError);
      expect((e as ApiError).status).toBe(502);
      expect(explain(e)).toContain("502");
    }
  });

  it("explains timeout and generic network errors safely", () => {
    expect(explain(new DOMException("aborted", "TimeoutError"))).toBe("请求超时，请重试。");
    expect(explain(new TypeError("Failed to fetch"))).toBe("暂时无法连接教学服务，请重试。");
  });
});
