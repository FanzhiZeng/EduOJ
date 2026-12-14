import {afterEach,it,expect,vi} from "vitest";
import {render,fireEvent,screen,waitFor,cleanup} from "@testing-library/react";
import {AuditLog} from "./AuditLog";
import {AdminPanel} from "./AdminPanel";
afterEach(()=>{cleanup();vi.unstubAllGlobals()});
const anchor="2026-12-14T03:15:01.350998Z";
const row={actor:"li",actor_id:1,source:"course",event_id:1,action:"member.change",outcome:"success",
  occurred_at:anchor,course_id:9,course:"编程入门",course_slug:"coding",target_type:"user",target_id:5,target:"student_a",
  previous_role:"student",new_role:"ta",revision:3,meta_json:{password:"DO_NOT_RENDER"}};
const data={items:[row],page:1,page_size:20,total:21,started_at:anchor,as_of:anchor};
const ok=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
const btn=(name:string)=>screen.getByRole("button",{name});
const change=(label:string,value:string)=>fireEvent.change(screen.getByLabelText(label),{target:{value}});

it("loads on entry, anchors repeated pages and clears the previous audit view on tab exit",async()=>{
  const requests:URLSearchParams[]=[];
  vi.stubGlobal("fetch",vi.fn(async(path:string,init:RequestInit)=>{
    if(path.includes("/admin/users?"))return ok({items:[],page:1,total:0,page_size:20});
    expect(init.method).toBe("GET");
    const query=new URL(path,"https://example.test").searchParams;
    requests.push(query);
    return ok({...data,page:Number(query.get("page"))});
  }));
  render(<AdminPanel signedOut={vi.fn()} back={vi.fn()} openCourse={vi.fn()}/>);
  expect(requests.length).toBe(0);
  fireEvent.click(screen.getByRole("tab",{name:"操作审计"}));
  fireEvent.click(await screen.findByText("调整课程成员"));
  expect(screen.getByText("学生 → 助教")).toBeTruthy();
  expect(document.body.textContent).not.toContain("DO_NOT_RENDER");
  fireEvent.click(btn("下一页"));
  await screen.findByText("第 2 / 2 页");
  expect(requests.at(-1)?.get("as_of")).toBe(anchor);
  change("开始日期","2026-12-14");
  change("结束日期","2026-12-13");
  fireEvent.click(btn("查询"));
  expect(screen.getByRole("alert")).toBeTruthy();
  expect(requests.length).toBe(2);
  change("结束日期","2026-12-14");
  change("搜索审计记录"," user + 用户 ");
  change("操作类别","course");
  fireEvent.click(btn("查询"));
  await screen.findByText("第 1 / 2 页");
  expect(requests.at(-1)?.get("as_of")).toBe("");
  expect(requests.at(-1)?.get("q")).toBe("user + 用户");
  expect(requests.at(-1)?.get("group")).toBe("course");
  fireEvent.click(screen.getByRole("tab",{name:"用户管理"}));
  expect(screen.queryByText("调整课程成员")).toBeNull();
});

it("distinguishes missing results from errors and rejects a stale response",async()=>{
  let late!:(r:Response)=>void;
  const fetcher=vi.fn().mockImplementationOnce(()=>new Promise<Response>(resolve=>late=resolve))
    .mockResolvedValueOnce(new Response("{}",{status:503}))
    .mockResolvedValueOnce(ok({...data,items:[],total:0}));
  vi.stubGlobal("fetch",fetcher);
  render(<AuditLog/>);
  fireEvent.click(btn("查询"));
  await screen.findByRole("alert");
  expect(screen.queryByText("没有符合条件的记录。")).toBeNull();
  fireEvent.click(btn("重试"));
  await screen.findByText("没有符合条件的记录。");
  late(ok(data));
  await waitFor(()=>expect(screen.queryByText("调整课程成员")).toBeNull());
});

it("never credits a rejected login to the owner or an operator recovery to a user",async()=>{
  vi.stubGlobal("fetch",vi.fn(async()=>ok({...data,items:[
    {...row,event_id:6,actor:null,action:"auth.rejected",outcome:"failure",source:"platform"},
    {...row,event_id:6,actor:null,action:"account.recover",source:"reset"}
  ]})));
  render(<AuditLog/>);
  await screen.findByText("身份未验证");
  expect(screen.getByText("控制机恢复")).toBeTruthy();
  expect(screen.getByRole("cell",{name:"失败"})).toBeTruthy();
});
