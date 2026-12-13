import { useEffect, useRef, useState } from "react";
import type { Account, Course } from "./api";
import { canLeaveEditor } from "./CourseOutline";
import { JoinCode } from "./Management";

type HeaderProps = {
  user?: Account;
  home?: ()=>void;
  courseSlot?: (node:HTMLDivElement|null)=>void;
  guest: boolean;
  admin: boolean;
  boot: boolean;
  toggleGuest: () => void;
  openAccount?: (view:"profile"|"users")=>void;
  toggleAdmin: () => void;
  signOut: () => Promise<void>;
};

export function SiteHeader({ user, guest, admin, boot, toggleGuest, toggleAdmin, signOut, courseSlot, home, openAccount }: HeaderProps) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const profile = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const name = user?.display_name || user?.username || "用户";

  useEffect(() => {
    if (!open) return;
    function outside(event: Event) {
      if (!profile.current?.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("pointerdown", outside);
    document.addEventListener("focusin", outside);
    return () => {
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("focusin", outside);
    };
  }, [open]);

  function close() {
    setOpen(false);
    trigger.current?.focus();
  }
  return <header className="site-header">
    <div className="site-bar">
      <a href="/" className="site-logo" aria-label="EduOJ" onClick={event=>{
        if (!home || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        if (canLeaveEditor()) home();
      }}>EduOJ</a>
      <div className="course-slot" ref={courseSlot}/>
      {!boot && !user && <button className="quiet" onClick={toggleGuest}>
        {guest ? "返回登录" : "浏览公开课程"}
      </button>}
      {user && <div className="profile" ref={profile} onKeyDown={event=>{
        if (open && event.key === "Escape") { event.preventDefault(); close(); }
      }}>
        <button ref={trigger} className="avatar" aria-label="账号菜单" aria-expanded={open}
          aria-controls="profile-links" onClick={()=>setOpen(!open)}>
          {Array.from(name.trim())[0]?.toUpperCase() || "我"}
        </button>
        <div id="profile-links" hidden={!open}>
          <span>{name}</span>
          <button onClick={()=>{if(canLeaveEditor()){close();openAccount?.("profile")}}}>个人中心</button>
          {user.global_role==="admin" && <button onClick={()=>{if(canLeaveEditor()){close();openAccount?.("users")}}}>用户管理</button>}
          {user.global_role === "admin" && <button onClick={()=>{if(canLeaveEditor()){close(); toggleAdmin();}}}>
            {admin ? "课程首页" : "管理员后台"}
          </button>}
          {user.global_role==="admin" && <a href="/status">集群状态</a>}
          <button disabled={busy} onClick={async()=>{
            if (!canLeaveEditor()) return;
            setBusy(true);
            close();
            try { await signOut(); } finally { setBusy(false); }
          }}>退出</button>
        </div>
      </div>}
    </div>
  </header>;
}

function CourseCard({course, select}: {course:Course; select:(id:number)=>void}) {
  const archived = course.archived_at || course.status === "archived";
  const closed = !(course.learning_open ?? course.status === "published");
  const code = /python|编程|代码|程序设计|javascript|c\+\+/i.test([course.slug, course.title].join(" "));
  return <button className="course-card" onClick={()=>select(course.id)}>
    <img src={code ? "/terminal.svg" : "/book.svg"} alt="" width="500" height="226"/>
    <span className="card-caption">
      <span>{course.title}</span>
      <svg width="22" height="22" aria-hidden="true" viewBox="0 0 24 24">
        <path d="M4 12h15m-6-6 6 6-6 6" fill="none" stroke="currentColor" strokeWidth="1.8"
          strokeLinecap="round" strokeLinejoin="round"/>
      </svg>
    </span>
    {(archived || closed) && <small>{archived ? "已归档" : "尚未开课"}</small>}
  </button>;
}

type CatalogProps = {
  courses?: Course[];
  user?: Account;
  select: (id:number)=>void;
  error?: string;
  retry: ()=>void;
};

export function Catalog({ courses, user, select, error, retry }: CatalogProps) {
  const [joining, setJoining] = useState(false);
  const [query, setQuery] = useState("");
  const admin = user?.global_role === "admin";
  const browse = !user || joining;
  const heading = !user ? "公开课程" : joining ? "加入课程" : admin ? "全部课程" : "我的课程";
  const listed = courses?.filter(c => browse
    ? c.role === "guest" && c.visibility !== "private" && !c.archived_at && c.status !== "archived"
    : admin || c.role !== "guest");
  const searchable = !!listed && (browse ? listed.length > 0 : listed.length > 6);
  const found = listed?.filter(c => !searchable || c.title.toLowerCase().includes(query.trim().toLowerCase()));
  return <main className="course-home">
    <div className="catalog-title">
      <h1>{heading}</h1>
      {user && <button className="quiet" onClick={()=>{setQuery("");setJoining(!joining);}}>
        {joining ? "返回课程" : <><span aria-hidden="true">＋ </span>加入课程</>}
      </button>}
    </div>
    {joining && <JoinCode expanded={listed?.length===0} joined={select}/>}
    {searchable && <input type="search" className="catalog-search" aria-label="搜索课程"
      placeholder="搜索课程" value={query} onChange={event=>setQuery(event.target.value)}/>}
    {error && <p role="alert">{error} <button className="quiet" onClick={retry}>重试</button></p>}
    {!courses && !error && <p role="status">正在读取课程…</p>}
    {found?.length === 0 && <p role="status">{listed?.length ? "没有匹配的课程。" :
      browse ? "暂无可浏览的公开课程。" : admin ? "暂无课程。" : "还没有加入课程。"}</p>}
    <div className="course-grid">
      {found?.map(c=><CourseCard key={c.id} course={c} select={select}/>)}
    </div>
  </main>;
}
