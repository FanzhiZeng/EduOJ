import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Review } from "./Review";
import { watchSubmission } from "./watchSubmission";
import { forgetSession, type Detail } from "./api";

function jsonResponse(data: unknown, status = 200) {
  return new Response(JSON.stringify({ code: status >= 400 ? 1 : 0, message: "ok", data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("Review archived read-only, scope notice, and SSE disconnect fallback", () => {
  const fetchMock = vi.fn();

  beforeEach(() => {
    forgetSession();
    fetchMock.mockReset();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("falls back to normal polling when SSE disconnects mid-stream after Judging", async () => {
    const partial = new TextEncoder().encode('data: {"id":7,"run_id":11,"status":"Judging"}\n\n');
    const brokenStream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(partial);
        controller.close();
      },
    });

    fetchMock.mockImplementation((url: string) => {
      if (url === "/api/v1/submissions/stream?id=7") {
        return Promise.resolve(new Response(brokenStream, { headers: { "content-type": "text/event-stream" } }));
      }
      if (url === "/api/v1/submissions/7") {
        return Promise.resolve(jsonResponse({ id: 7, status: "AC", score: 100, judge_node: "vm2", cases: [] }));
      }
      throw new Error(`unexpected fetch: ${url}`);
    });

    const statuses: string[] = [];
    const onFail = vi.fn();
    const stop = watchSubmission(7, (r) => statuses.push(r.status), onFail);

    await waitFor(() => expect(statuses).toEqual(["Judging", "AC"]));
    stop();
    expect(onFail).not.toHaveBeenCalled();
  });

  it("falls back to polling when SSE endpoint rejects with 502", async () => {
    fetchMock.mockImplementation((url: string) => {
      if (url === "/api/v1/submissions/stream?id=8") {
        return Promise.resolve(new Response("bad gateway", { status: 502 }));
      }
      if (url === "/api/v1/submissions/8") {
        return Promise.resolve(jsonResponse({ id: 8, status: "WA", score: 50, judge_node: "vm3", cases: [] }));
      }
      throw new Error(`unexpected fetch: ${url}`);
    });

    const statuses: string[] = [];
    const onFail = vi.fn();
    const stop = watchSubmission(8, (r) => statuses.push(r.status), onFail);

    await waitFor(() => expect(statuses).toEqual(["WA"]));
    stop();
    expect(onFail).not.toHaveBeenCalled();
  });

  it("keeps archived course reviews read-only and requires applying exercise filter before showing batch rejudge", async () => {
    fetchMock.mockImplementation((url: string) => {
      if (url.endsWith("/runs")) {
        return Promise.resolve(
          jsonResponse({
            source_code: "print(1)",
            language: "python3",
            current_run_id: 10,
            runs: [
              {
                run_id: 10,
                trigger_type: "submit",
                status: "AC",
                score: 100,
                max_score: 100,
                testcase_version: 1,
                grading_rule_version: 1,
                time_limit_ms: 1000,
                memory_limit_mb: 128,
                requested_at: "2026-12-12T00:00:00Z",
                triggered_by: "stu",
                reason: "",
                cases: [],
              },
            ],
          }),
        );
      }
      return Promise.resolve(
        jsonResponse([
          {
            id: 5,
            exercise_id: 2,
            title: "求和",
            display_name: "学生甲",
            username: "stu",
            language: "python3",
            status: "AC",
            score: 100,
            created_at: "2026-12-12T00:00:00Z",
          },
        ]),
      );
    });

    const archivedCourse: Detail = {
      id: 1,
      title: "已归档课",
      role: "teacher",
      status: "archived",
      lessons: [],
      exercises: [{ id: 2, lesson_id: 1, title: "求和", prompt_md: "", samples: [], time_limit_ms: 1000, memory_limit_mb: 128 }],
    };

    render(<Review course={archivedCourse} />);
    fireEvent.click(await screen.findByText("#5"));
    expect(await screen.findByText("print(1)")).toBeTruthy();
    expect(screen.queryByText(/重判提交 #5/)).toBeNull();
    expect(screen.queryByText(/整题重判/)).toBeNull();

    // Active course: changing dropdown alone does NOT show batch rejudge until 筛选 is submitted.
    cleanup();
    const activeCourse: Detail = { ...archivedCourse, status: "published" };
    render(<Review course={activeCourse} />);
    expect(await screen.findByText("按编程题筛选后可发起整题重判。")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("编程题"), { target: { value: "2" } });
    expect(screen.queryByText(/整题重判 · 求和/)).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "筛选" }));
    expect(await screen.findByText(/整题重判 · 求和/)).toBeTruthy();
    expect(screen.getByText("范围包括这道题的全部提交，学生、状态和语言筛选只影响列表。")).toBeTruthy();
  });
});
