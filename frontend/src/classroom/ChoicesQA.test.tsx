import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ChoiceEditor, ChoiceProblem } from "./Choices";
import { forgetSession, type Choice } from "./api";

function jsonResponse(data: unknown, status = 200, code = 0, message = "ok") {
  return new Response(JSON.stringify({ code, message, data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("ChoiceEditor and ChoiceProblem QA coverage", () => {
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

  it("enforces at least two correct answers on multiple-choice editor and posts expected payload", async () => {
    let postedBody: Record<string, unknown> | undefined;
    const onSave = vi.fn();
    fetchMock.mockImplementation((input: string, init?: RequestInit) => {
      if (input === "/api/v1/courses/3/exercises" && init?.method === "POST") {
        postedBody = JSON.parse(String(init.body));
        return Promise.resolve(jsonResponse({ id: 91, revision: 1 }, 201));
      }
      throw new Error(`unexpected request: ${init?.method ?? "GET"} ${input}`);
    });

    render(<ChoiceEditor course={3} lesson={8} onSave={onSave} />);
    fireEvent.click(screen.getByRole("button", { name: "新增选择题" }));

    fireEvent.change(screen.getByLabelText("题型"), { target: { value: "multiple_choice" } });
    fireEvent.change(screen.getByLabelText("题目名称"), { target: { value: "多选校验" } });
    fireEvent.change(screen.getByLabelText("题干（Markdown）"), { target: { value: "选出所有质数" } });
    fireEvent.click(screen.getByRole("button", { name: "添加选项" }));

    fireEvent.change(screen.getByLabelText("选项 A"), { target: { value: "2" } });
    fireEvent.change(screen.getByLabelText("选项 B"), { target: { value: "3" } });
    fireEvent.change(screen.getByLabelText("选项 C"), { target: { value: "4" } });

    // Only 1 correct option checked -> blocked client-side.
    fireEvent.click(screen.getByLabelText("A 为正确答案"));
    fireEvent.click(screen.getByRole("button", { name: "保存选择题" }));
    expect((await screen.findByRole("alert")).textContent).toContain("请至少设置两个正确选项");
    expect(postedBody).toBeUndefined();

    // Check second correct option, enable partial credit, fill explanation & publish.
    fireEvent.click(screen.getByLabelText("B 为正确答案"));
    fireEvent.click(screen.getByLabelText("漏选得半分，错选得零分"));
    fireEvent.change(screen.getByLabelText("提交后显示的解析（Markdown）"), { target: { value: "2 和 3 是质数" } });
    fireEvent.click(screen.getByLabelText("发布此题"));
    fireEvent.click(screen.getByRole("button", { name: "保存选择题" }));

    await waitFor(() => expect(onSave).toHaveBeenCalledTimes(1));
    expect(postedBody).toEqual({
      type: "multiple_choice",
      title: "多选校验",
      prompt_md: "选出所有质数",
      options: ["2", "3", "4"],
      correct: [0, 1],
      explanation_md: "2 和 3 是质数",
      partial_credit: true,
      max_score: 10,
      lesson_id: 8,
      is_published: true,
      revision: 0,
    });
  });

  it("strips raw HTML in prompt/explanation, surfaces 409 version conflict, and disables unanswerable draft", async () => {
    const item: Choice = {
      id: 15,
      lesson_id: 2,
      type: "single_choice",
      title: "安全与冲突",
      prompt_md: "安全题 <script>window.pwn=1</script><img src=x onerror=alert(1)>",
      options: ["A 选项", "B 选项"],
      partial_credit: false,
      max_score: 10,
      revision: 1,
      is_published: true,
    };

    fetchMock.mockResolvedValueOnce(jsonResponse(null, 409, 1, "题目已更新，请重新载入后作答"));

    const { container } = render(
      <ChoiceProblem item={item} course={1} edit={false} answerable={true} refresh={() => {}} />,
    );
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("img")).toBeNull();

    fireEvent.click(screen.getByRole("radio", { name: "A · A 选项" }));
    fireEvent.click(screen.getByRole("button", { name: "提交答案" }));
    expect((await screen.findByRole("alert")).textContent).toContain("题目已更新，请重新载入后作答");
    expect((screen.getByRole("button", { name: "提交答案" }) as HTMLButtonElement).disabled).toBe(false);

    // Unanswerable draft hides submit button and disables inputs.
    cleanup();
    render(<ChoiceProblem item={item} course={1} edit={true} answerable={false} refresh={() => {}} />);
    expect(screen.queryByRole("button", { name: "提交答案" })).toBeNull();
    expect((screen.getByRole("group", { name: "选择答案" }) as HTMLFieldSetElement).disabled).toBe(true);
  });
});
