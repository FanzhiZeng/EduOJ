import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Catalog, SiteHeader } from "./Catalog";
import type { Course } from "./api";

const user = {id:1, username:"student", display_name:"示例学生", global_role:"user"};
const courses: Course[] = [
  { id:1, role:"student", title:"本学期", status:"published", visibility:"public" },
  { id:2, role:"ta", title:"往期班", status:"archived", visibility:"private" },
  { id:3, role:"guest", title:"Python 选修", status:"published", visibility:"public" },
  { id:4, role:"guest", title:"未选私有课", status:"draft", visibility:"private" },
];
afterEach(cleanup);

it("keeps enrolled and teaching roles together and searches only the joinable catalog", () => {
  const select = vi.fn();
  render(<Catalog user={user} courses={courses} select={select} retry={vi.fn()}/>);
  expect(screen.getByText("本学期")).toBeTruthy();
  expect(screen.getByText("已归档")).toBeTruthy();
  expect(screen.queryByText("Python 选修")).toBeNull();
  expect(screen.queryByRole("searchbox")).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"加入课程"}));
  expect(screen.getByText("使用邀请码加入课程")).toBeTruthy();
  expect(screen.queryByText("本学期")).toBeNull();
  expect(screen.queryByText("未选私有课")).toBeNull();
  const input=screen.getByRole("searchbox");
  fireEvent.change(input,{target:{value:"不存在"}});
  expect(screen.getByText("没有匹配的课程。")).toBeTruthy();
  fireEvent.change(input,{target:{value:" python "}});
  fireEvent.click(screen.getByText("Python 选修"));
  expect(select).toHaveBeenCalledWith(3);
  fireEvent.click(screen.getByText("返回课程"));
  expect(screen.getByText("本学期")).toBeTruthy();
});

it("retains access to an unassigned private course for an administrator", () => {
  render(<Catalog user={{...user, global_role:"admin"}} courses={courses} select={vi.fn()} retry={vi.fn()}/>);
  expect(screen.getByRole("heading",{name:"全部课程"})).toBeTruthy();
  expect(screen.getByText("未选私有课")).toBeTruthy();
});

it("offers a guest only the public catalog, without enrollment controls", () => {
  render(<Catalog courses={courses} select={vi.fn()} retry={vi.fn()}/>);
  expect(screen.getByText("Python 选修")).toBeTruthy();
  expect(screen.queryByText("未选私有课")).toBeNull();
  expect(screen.queryByText("使用邀请码加入课程")).toBeNull();
});

it("closes the account disclosure with Escape or outside pointer and restores keyboard focus", () => {
  render(<SiteHeader user={user} guest={false} admin={false} boot={false}
    toggleGuest={vi.fn()} toggleAdmin={vi.fn()} signOut={vi.fn()}/>);
  const trigger=screen.getByRole("button",{name:"账号菜单"});
  fireEvent.click(trigger);
  expect(screen.queryByRole("button",{name:"管理员后台"})).toBeNull();
  expect(screen.queryByRole("link",{name:"集群状态"})).toBeNull();
  expect(screen.queryByRole("button",{name:"用户管理"})).toBeNull();
  const link=screen.getByRole("button",{name:"个人中心"});
  link.focus();
  fireEvent.keyDown(link,{key:"Escape"});
  expect(document.activeElement).toBe(trigger);
  expect(trigger.getAttribute("aria-expanded")).toBe("false");
  fireEvent.click(trigger);
  fireEvent.pointerDown(document.body);
  expect(screen.queryByRole("button",{name:"退出"})).toBeNull();
});
