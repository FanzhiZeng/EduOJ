import {cleanup, fireEvent, render, screen} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {Classroom} from "./Classroom";
import {forgetSession} from "./api";

afterEach(()=>{cleanup();forgetSession();vi.unstubAllGlobals();window.history.replaceState(null,"","/")});
const btn=(name:string)=>screen.getByRole("button",{name});
function account(global_role:string){
  const me={id:9,username:"tester",display_name:"测试用户",global_role};
  const writes:unknown[]=[];
  const ok=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
  vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
    if(init.method==="GET"&&url.endsWith("/me"))return ok(me);
    if (url.endsWith("/courses")) return ok([]);
    if (url.includes("/admin/users?")||url.includes("/admin/courses?")) return ok({page:1,page_size:20,total:0,items:[]});
    const body=JSON.parse(String(init.body));
    writes.push([init.method,url,body]);
    if(url.endsWith("/me"))return ok({...me,display_name:body.display_name});
    if(url.endsWith("/me/password"))return ok(null);
    throw new Error(url);
  }));
  render(<Classroom/>);
  return writes;
}
it("updates just the signed-in display name, checks confirmation, and leaves on password rotation",async()=>{
  const writes=account("user");
  fireEvent.click(await screen.findByRole("button",{name:"账号菜单"}));
  expect(screen.queryByText("用户管理")).toBeNull();
  expect(screen.queryByText("集群状态")).toBeNull();
  fireEvent.click(btn("个人中心"));
  fireEvent.change(screen.getByLabelText("显示名称"),{target:{value:" 新名字 "}});
  fireEvent.click(btn("保存资料"));
  await screen.findByText("显示名称已保存。");
  expect(writes).toEqual([["PATCH","/api/v1/me",{display_name:"新名字"}]]);
  fireEvent.click(btn("账号菜单"));
  expect(screen.getByText("新名字")).toBeTruthy();
  fireEvent.click(btn("账号菜单"));
  fireEvent.change(screen.getByLabelText("当前密码"),{target:{value:"current-test-only"}});
  fireEvent.change(screen.getByLabelText("新密码"),{target:{value:"new-test-only-2026"}});
  fireEvent.change(screen.getByLabelText("确认新密码"),{target:{value:"not-the-same"}});
  fireEvent.click(btn("保存新密码"));
  await screen.findByRole("alert");
  expect(writes).toHaveLength(1);
  fireEvent.change(screen.getByLabelText("确认新密码"),{target:{value:"new-test-only-2026"}});
  fireEvent.click(btn("保存新密码"));
  await screen.findByText("登录 EduOJ");
  expect(writes[1]).toEqual(["POST","/api/v1/me/password",{current_password:"current-test-only",new_password:"new-test-only-2026"}]);
});
it("keeps user management in the admin panel and supports keyboard navigation",async()=>{
  account("admin");
  fireEvent.click(await screen.findByRole("button",{name:"账号菜单"}));
  expect(screen.getByRole("link",{name:"集群状态"}).getAttribute("href")).toBe("/status");
  expect(screen.queryByRole("button",{name:"用户管理"})).toBeNull();
  fireEvent.click(btn("管理员后台"));
  const users=await screen.findByRole("tab",{name:"用户管理",selected:true});
  expect(screen.getByRole("tabpanel",{name:"用户管理"})).toBeTruthy();
  expect(screen.queryByRole("heading",{name:"创建课程"})).toBeNull();
  fireEvent.keyDown(users,{key:"ArrowRight"});
  expect(document.activeElement).toBe(screen.getByRole("tab",{name:"课程管理",selected:true}));
  expect(screen.getByRole("heading",{name:"课程管理"})).toBeTruthy();
  fireEvent.click(btn("返回课程"));
  await screen.findByRole("heading",{name:"全部课程"});
});
it("does not render cluster status via a direct URL for ordinary users",async()=>{
  window.history.replaceState(null,"","/status");
  account("user");
  await screen.findByText("我的课程");
  expect(screen.queryByText("服务状态")).toBeNull();
});
