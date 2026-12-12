import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Grades } from "./Grades";
import { forgetSession } from "./api";

afterEach(()=>{cleanup();forgetSession();vi.restoreAllMocks();vi.unstubAllGlobals()});

const anna={user_id:1,username:"anna",display_name:"安安",scores:{7:0,8:100},total:100};
const report={
  class_view:true,average:50,max_total:105,pass_rates:{7:0,8:50},
  exercises:[{id:7,title:"多选",max_score:5,included:true},{id:8,title:"两数之和",max_score:100,included:true}],
  rows:[anna,{user_id:2,username:"bo",display_name:"波波",scores:{},total:0}]
};
function json(data:unknown){return new Response(JSON.stringify({code:0,data}))}

it("distinguishes a zero from missing grades, filters locally and exports the entire course",async()=>{
  const fetcher=vi.fn(async (url:string)=>url.endsWith(".csv")
    ?new Response("grades",{headers:{"Content-Type":"text/csv; charset=utf-8"}})
    :json(report));
  vi.stubGlobal("fetch",fetcher);
  const make=vi.fn(()=>"blob:test");
  class URLMock extends URL {static createObjectURL=make;static revokeObjectURL=vi.fn()}
  vi.stubGlobal("URL",URLMock);
  const click=vi.spyOn(HTMLAnchorElement.prototype,"click").mockImplementation(()=>{});
  render(<Grades course={4} staff/>);
  const region=await screen.findByRole("region",{name:/全班成绩/});
  expect(region.tabIndex).toBe(0);
  const row=screen.getByRole("row",{name:/安安/});
  expect(within(row).getByRole("cell",{name:"0"})).toBeTruthy();
  expect(within(screen.getByRole("row",{name:/波波/})).getAllByLabelText("暂无有效成绩")).toHaveLength(2);
  fireEvent.change(screen.getByRole("searchbox"),{target:{value:"ANNA"}});
  expect(screen.queryByText("波波")).toBeNull();
  expect(screen.getByText("50%")).toBeTruthy();
  expect(screen.getByText(/匹配 1 人/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button",{name:"导出全班 CSV"}));
  await waitFor(()=>expect(click).toHaveBeenCalledOnce());
  expect(fetcher.mock.calls.map(([u])=>u)).toEqual(["/api/v1/courses/4/gradebook/matrix","/api/v1/courses/4/gradebook.csv"]);
});

it("shows only the personal table for students and permits a refresh",async()=>{
  const fetcher=vi.fn(async()=>json({...report,class_view:false,rows:[anna]}));
  vi.stubGlobal("fetch",fetcher);
  render(<Grades course={4} staff={false}/>);
  expect(await screen.findByRole("table",{name:"我的成绩"})).toBeTruthy();
  expect(screen.queryByText("班级平均分")).toBeNull();
  expect(screen.queryByText(/CSV/)).toBeNull();
  fireEvent.click(screen.getByText("刷新成绩"));
  await waitFor(()=>expect(fetcher).toHaveBeenCalledTimes(2));
});

it("allows teachers to inspect personal work separately and handles an empty roster",async()=>{
  const fetcher=vi.fn(async(url:string)=>url.endsWith("?scope=mine")
    ?json({...report,class_view:false,rows:[anna]})
    :json({...report,rows:[]}));
  vi.stubGlobal("fetch",fetcher);
  render(<Grades course={4} staff/>);
  expect(await screen.findByText("课程中还没有学生。")).toBeTruthy();
  expect((screen.getByText("导出全班 CSV") as HTMLButtonElement).disabled).toBe(true);
  fireEvent.click(screen.getByText("查看我的成绩"));
  expect(await screen.findByRole("table",{name:"我的成绩"})).toBeTruthy();
  expect(screen.queryByText(/CSV/)).toBeNull();
});
