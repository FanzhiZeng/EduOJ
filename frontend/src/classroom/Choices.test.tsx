import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { ChoiceProblem } from "./Choices";
import type { Choice } from "./api";

afterEach(()=>{cleanup();vi.unstubAllGlobals()});
it("renders a published choice without its explanation, then shows the saved score and history",async()=>{
  const item:Choice={id:7,lesson_id:2,type:"multiple_choice",title:"集合",prompt_md:"计算 $1+1$。",options:["甲","乙","丙"],partial_credit:true,max_score:5,revision:3,is_published:true};
  const result={id:44,status:"partial",score:2.5,max_score:5,answer:[0],options:item.options,prompt_md:item.prompt_md,revision:3,explanation_md:"这是提交后的解析"};
  const response=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
  const fetchMock=vi.fn().mockResolvedValueOnce(response(result)).mockResolvedValueOnce(response([result]));
  vi.stubGlobal("fetch",fetchMock);
  const {container}=render(<ChoiceProblem item={item} course={1} edit={false} answerable={true} refresh={()=>{}}/>);
  expect(container.querySelector(".katex")).toBeTruthy();
  expect(screen.queryByText(result.explanation_md)).toBeNull();
  fireEvent.click(screen.getByRole("checkbox",{name:"A · 甲"}));
  fireEvent.click(screen.getByRole("button",{name:"提交答案"}));
  expect(await screen.findByText("部分正确 · 2.5 / 5 分")).toBeTruthy();
  expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({answer:[0],revision:3});
  fireEvent.click(screen.getByRole("button",{name:"我的作答记录"}));
  const summary=await screen.findByText("#44 · 第 3 版 · 2.5 分");
  fireEvent.click(summary);
  expect(within(summary.parentElement!).getByText(result.explanation_md)).toBeTruthy();
});
