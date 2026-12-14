import {afterEach,expect,it,vi} from "vitest";
import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {UserManagement} from "./UserManagement";

afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks()});
const ok=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
const person={id:101,username:"last",display_name:"陈小雨",global_role:"user",is_active:true,
  password_version:1,reset_status:"pending"};
const button=(name:string)=>screen.getByRole("button",{name});
const choose=(label:string,value:string)=>fireEvent.change(screen.getByLabelText(label),{target:{value}});

it("keeps the server's corrected page after disabling the only match on the last page",async()=>{
  vi.spyOn(window,"confirm").mockReturnValue(true);
  let disabled=false;
  const pages:number[]=[];
  vi.stubGlobal("fetch",vi.fn(async(path:string,init:RequestInit)=>{
    if(init.method==="PATCH"){
      expect(path).toBe(disabled?"/api/v1/admin/users/3":"/api/v1/admin/users/101");
      expect(JSON.parse(String(init.body))).toEqual({is_active:false});
      disabled=true;
      return ok(null);
    }
    const params=new URL(path,"https://example.test").searchParams;
    const page=Number(params.get("page"));
    pages.push(page);
    const end=page===2&&!disabled;
    return ok({total:disabled?20:21,page_size:20,page:end?2:1,
      items:[end?person:{...person,id:3,username:"first",display_name:"第一人"}]});
  }));
  render(<UserManagement/>);
  await screen.findByText("共 21 人");
  choose("账号状态","active");
  fireEvent.click(await screen.findByRole("button",{name:"下一页"}));
  await screen.findByText("陈小雨");
  fireEvent.click(button("停用"));
  await screen.findByText("共 20 人");
  expect(screen.getByText("第一人")).toBeTruthy();
  expect(screen.queryByText("陈小雨")).toBeNull();
  expect(screen.queryByText("没有符合条件的用户。")).toBeNull();
  fireEvent.click(button("停用"));
  await screen.findByText("共 20 人");
  await waitFor(()=>expect(pages.at(-1)).toBe(1));
});

it("combines filters, ignores obsolete responses, clears an empty search and loads history only on demand",async()=>{
  HTMLDialogElement.prototype.showModal??=function(){this.open=true};
  HTMLDialogElement.prototype.close??=function(){this.open=false};
  let late!:(r:Response)=>void;
  let history=0;
  const result={page:1,page_size:20,items:[person],total:1};
  vi.stubGlobal("fetch",vi.fn(async(path:string)=>{
    const u=new URL(path,"https://example.test"), q=u.searchParams;
    if(u.pathname.endsWith("/101/password-resets")){
      history++;
      return ok({total:1,items:[{id:5,actor:"operator",status:"ended",
        created_at:"2026-12-12T01:00:00Z",ended_at:"2026-12-12T02:00:00Z"}]});
    }
    if(q.get("reset")==="expired"){
      expect(q.get("status")).toBe("disabled");
      expect(q.get("q")).toBe("陈 + 李");
      expect(q.get("page")).toBe("1");
      return ok({...result,items:[],total:0});
    }
    if(q.get("status")==="disabled")return new Promise<Response>(resolve=>{late=resolve});
    return ok(result);
  }));
  render(<UserManagement/>);
  await screen.findByText("陈小雨");
  choose("搜索用户"," 陈 + 李 ");
  choose("账号状态","disabled");
  choose("临时密码状态","expired");
  await screen.findByText("没有符合条件的用户。");
  late(ok(result));
  await waitFor(()=>expect(screen.queryByText("陈小雨")).toBeNull());
  fireEvent.click(button("清除筛选"));
  await screen.findByText("陈小雨");
  expect(history).toBe(0);
  fireEvent.click(button("重置记录"));
  await screen.findByText("operator");
  expect(screen.getByText("已结束")).toBeTruthy();
  fireEvent.click(button("关闭"));
  expect(screen.queryByRole("dialog")).toBeNull();
});
