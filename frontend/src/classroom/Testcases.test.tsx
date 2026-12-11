import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Testcases } from "./Testcases";

afterEach(()=>{cleanup();vi.unstubAllGlobals()});
it("loads public metadata on expansion and Unicode preview only on request", async()=>{
  const respond=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
  const get=vi.fn()
    .mockResolvedValueOnce(respond([{id:9,case_no:1,is_public:true,input_bytes:20*1024*1024,output_bytes:2}]))
    .mockResolvedValueOnce(respond({input:{text:"测".repeat(4000),bytes:20*1024*1024,truncated:true},output:{text:"好",bytes:3,truncated:false}}));
  vi.stubGlobal("fetch",get);
  render(<Testcases exercise={7} edit={false}/>);
  expect(get).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("测试点"));
  const show=await screen.findByRole("button",{name:"查看数据"});
  expect(get.mock.calls.map(c=>c[0])).toEqual(["/api/v1/exercises/7/testcases"]);
  expect(screen.queryByRole("button",{name:"保存测试点"})).toBeNull();
  fireEvent.click(show);
  expect(await screen.findByText("仅显示前 4,000 个字符，可下载完整文件。")).toBeTruthy();
  expect(get.mock.calls[1][0]).toBe("/api/v1/testcases/9/preview");
  expect(screen.getByRole("button",{name:"下载输入"})).toBeTruthy();
});
