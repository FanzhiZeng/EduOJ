import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Testcases } from "./Testcases";
import { forgetSession } from "./api";

function jsonResponse(data: unknown, status = 200, code = 0, message = "ok") {
  return new Response(JSON.stringify({ code, message, data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("Testcases teacher management and revocation recovery", () => {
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

  it("lets teacher import a ZIP version, toggle visibility and note, and persists via PATCH", async () => {
    let imported = false;
    let patchedBody: Record<string, unknown> | undefined;

    fetchMock.mockImplementation((input: string, init?: RequestInit) => {
      if (input === "/api/v1/exercises/11/testcases" && (!init?.method || init.method === "GET")) {
        return Promise.resolve(
          jsonResponse(
            imported
              ? [{ id: 51, case_no: 1, is_public: false, note: "", input_bytes: 12, output_bytes: 4 }]
              : [],
          ),
        );
      }
      if (input === "/api/v1/exercises/11/testcases" && init?.method === "POST") {
        imported = true;
        return Promise.resolve(jsonResponse({ version: 2, count: 1 }, 201));
      }
      if (input === "/api/v1/testcases/51" && init?.method === "PATCH") {
        patchedBody = JSON.parse(String(init.body));
        return Promise.resolve(jsonResponse(null));
      }
      throw new Error(`unexpected request: ${init?.method ?? "GET"} ${input}`);
    });

    render(<Testcases exercise={11} edit={true} />);
    fireEvent.click(screen.getByText("测试点"));
    expect(await screen.findByText("暂无测试点。")).toBeTruthy();

    const fileInput = screen.getByLabelText("导入新版测试集（ZIP）");
    const zipFile = new File([new Uint8Array([0x50, 0x4b, 0x03, 0x04])], "cases.zip", {
      type: "application/zip",
    });
    fireEvent.change(fileInput, { target: { files: [zipFile] } });
    const importBtn = screen.getByRole("button", { name: "导入新版" }) as HTMLButtonElement;
    expect(importBtn.disabled).toBe(false);
    fireEvent.submit(fileInput.closest("form")!);

    expect((await screen.findByRole("status")).textContent).toContain("已导入第 2 版，共 1 个测试点，默认隐藏。");
    const publicCheckbox = (await screen.findByLabelText("对选课学生公开数据")) as HTMLInputElement;
    expect(publicCheckbox.checked).toBe(false);

    fireEvent.click(publicCheckbox);
    fireEvent.change(screen.getByLabelText("教学备注（学生提交后可见）"), { target: { value: "注意 0 边界" } });
    fireEvent.click(screen.getByRole("button", { name: "保存测试点" }));

    await waitFor(() => expect(patchedBody).toEqual({ is_public: true, note: "注意 0 边界" }));
    expect(await screen.findByText("已保存")).toBeTruthy();
  });

  it("clears stale preview and stays recoverable when student download is revoked with 403", async () => {
    fetchMock.mockImplementation((input: string) => {
      if (input === "/api/v1/exercises/12/testcases") {
        return Promise.resolve(
          jsonResponse([{ id: 70, case_no: 1, is_public: true, input_bytes: 5, output_bytes: 2 }]),
        );
      }
      if (input === "/api/v1/testcases/70/preview") {
        return Promise.resolve(
          jsonResponse({
            input: { text: "1 2\n", bytes: 4, truncated: false },
            output: { text: "3\n", bytes: 2, truncated: false },
          }),
        );
      }
      if (input === "/api/v1/testcases/70/download?part=in") {
        return Promise.resolve(jsonResponse(null, 403, 1, "当前账号无法访问该测试点"));
      }
      throw new Error(`unexpected request: ${input}`);
    });

    render(<Testcases exercise={12} edit={false} />);
    fireEvent.click(screen.getByText("测试点"));

    fireEvent.click(await screen.findByRole("button", { name: "查看数据" }));
    expect(await screen.findByText("收起数据")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "下载输入" }));
    expect((await screen.findByRole("alert")).textContent).toContain("当前账号无法访问该测试点");
    expect(screen.queryByText("收起数据")).toBeNull();
    expect((screen.getByRole("button", { name: "查看数据" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("surfaces malformed ZIP upload rejection in alert without losing existing rows", async () => {
    fetchMock.mockImplementation((input: string, init?: RequestInit) => {
      if (input === "/api/v1/exercises/13/testcases" && (!init?.method || init.method === "GET")) {
        return Promise.resolve(
          jsonResponse([{ id: 81, case_no: 1, is_public: false, note: "旧版点", input_bytes: 4, output_bytes: 2 }]),
        );
      }
      if (input === "/api/v1/exercises/13/testcases" && init?.method === "POST") {
        return Promise.resolve(jsonResponse(null, 400, 1, "测试集无效：文件须从 1.in、1.out 起连续配对并位于 ZIP 根目录"));
      }
      throw new Error(`unexpected request: ${init?.method ?? "GET"} ${input}`);
    });

    render(<Testcases exercise={13} edit={true} />);
    fireEvent.click(screen.getByText("测试点"));
    expect(await screen.findByText("测试点 1")).toBeTruthy();

    const badInput = screen.getByLabelText("导入新版测试集（ZIP）");
    fireEvent.change(badInput, {
      target: { files: [new File(["bad"], "bad.zip", { type: "application/zip" })] },
    });
    fireEvent.submit(badInput.closest("form")!);

    expect((await screen.findByRole("alert")).textContent).toContain("测试集无效");
    expect(screen.getByText("测试点 1")).toBeTruthy();
    expect(screen.getByRole("button", { name: "重新读取" })).toBeTruthy();
  });
});
