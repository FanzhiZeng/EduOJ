import { useEffect, useRef, useState } from "react";
import { CreateCourse } from "./Management";
import { Pages } from "./Pages";
import { useLoad } from "./useLoad";

type Teacher = {username:string; display_name:string};
export type SoleTeacher = {id:number; username:string};
type Row = {
  id:number; title:string; slug:string; teachers:Teacher[]; student_count:number;
  status:"open"|"closed"|"archived"; visibility:"private"|"public";
};
type Directory = {items:Row[]; page:number; total:number; page_size:number};
const initial={q:"",status:"",visibility:"",page:1,pageSize:20};
const labels={open:"授课中",closed:"未开放",archived:"已归档"};

type Props = {
  active:boolean;
  open:(id:number)=>void;
  teacher?:SoleTeacher;
  clearTeacher:()=>void;
};

export function CourseDirectory({active,open,teacher,clearTeacher}:Props){
  const [query,setQuery]=useState("");
  const [filter,setFilter]=useState(initial);
  const [revision,refresh]=useState(0);
  const [creating,setCreating]=useState(false);
  const [notice,setNotice]=useState("");
  const heading=useRef<HTMLHeadingElement>(null);
  const params=new URLSearchParams({q:filter.q,status:filter.status,visibility:filter.visibility,
    page:String(filter.page),page_size:String(filter.pageSize)});
  if(teacher)params.set("sole_teacher_id",String(teacher.id));
  const {data,error}=useLoad<Directory>("/admin/courses?"+params,revision,active);

  useEffect(()=>{
    if(teacher){
      setQuery("");setFilter(initial);setNotice("");setCreating(false);
      heading.current?.focus();
    }
  },[teacher]);

  useEffect(()=>{
    if(active&&data&&data.page!==filter.page){
      setFilter(prev=>prev===filter?{...prev,page:data.page}:prev);
    }
  },[active,data,filter]);

  function apply(change:Partial<typeof initial>){
    setNotice("");
    setFilter({...filter,q:query.trim(),page:1,...change});
    refresh(n=>n+1);
  }
  function reset(){
    clearTeacher();
    setQuery("");
    apply(initial);
  }
  function created(title:string){
    reset();
    setCreating(false);
    setNotice("已创建「"+title+"」，学习入口默认关闭。");
    heading.current?.focus();
  }
  return <section className="panel directory course-directory">
    <div className="dir-heading">
      <h2 ref={heading} tabIndex={-1}>课程管理{data&&<small aria-live="polite">共 {data.total} 门</small>}</h2>
      <button aria-expanded={creating} aria-controls="course-builder" type="button"
        onClick={()=>{setNotice("");setCreating(!creating)}}>{creating?"收起表单":"创建课程"}</button>
    </div>
    <div id="course-builder" hidden={!creating}><CreateCourse onCreated={created}/></div>
    {notice&&<p role="status">{notice}</p>}
    {teacher&&<div className="sole-filter"><span>仅看 <strong>{teacher.username}</strong> 独自负责的未归档课程</span>
      <button type="button" className="quiet" onClick={reset}>查看全部课程</button>
    </div>}
    <form className="dir-filters" role="search" aria-label="查找课程" onSubmit={e=>{e.preventDefault();apply({})}}>
      <input aria-label="搜索课程" type="search" placeholder="课程名称、标识或教师" value={query}
        onChange={e=>setQuery(e.target.value)}/>
      <select aria-label="授课状态" value={filter.status} onChange={e=>apply({status:e.target.value})}>
        <option value="">全部状态</option><option value="open">授课中</option>
        <option value="closed">未开放</option>{!teacher&&<option value="archived">已归档</option>}
      </select>
      <select aria-label="课程可见范围" value={filter.visibility} onChange={e=>apply({visibility:e.target.value})}>
        <option value="">全部范围</option><option value="public">公开</option><option value="private">私有</option>
      </select>
      <button type="submit">查询</button>
    </form>
    {error?<p role="alert">{error} <button className="quiet" onClick={()=>refresh(n=>n+1)}>重试</button></p>
      : !data?<p role="status">正在查询课程…</p>
      : !data.items.length?<div className="dir-empty">
        <p>没有符合条件的课程。</p><button className="quiet" onClick={reset}>清除筛选</button>
      </div>:<>
        <table className="course-list" aria-label="平台课程">
          <thead><tr><th scope="col">课程</th><th scope="col">在用教师</th>
            <th scope="col">在籍学生</th><th scope="col">状态</th><th scope="col">操作</th></tr></thead>
          <tbody>{data.items.map(c=><tr key={c.id}>
            <th scope="row"><strong>{c.title}</strong><small>{c.slug}</small></th>
            <td className="course-team">
              {c.teachers.length?c.teachers.map(t=><div key={t.username}>{t.display_name||t.username}
                {t.display_name!==t.username&&<small>{t.username}</small>}</div>):<span>暂无在用教师</span>}
            </td>
            <td className="course-size">{c.student_count}<span> 人在籍</span></td>
            <td className="course-state">
              <span className={"dir-state "+(c.status==="open"?"enabled":"disabled")}>{labels[c.status]}</span>
              <small>{c.visibility==="private"?"私有":"公开"}</small>
            </td>
            <td className="course-enter"><button className="quiet" aria-label={"进入工作台 · "+c.title}
              onClick={()=>open(c.id)}>进入工作台</button></td>
          </tr>)}</tbody>
        </table>
        <div className="dir-footer">
          <select aria-label="每页课程数" value={filter.pageSize} onChange={e=>apply({pageSize:Number(e.target.value)})}>
            {[10,20,50].map(n=><option key={n} value={n}>每页 {n} 门</option>)}
          </select>
          <Pages page={data.page} total={data.total} size={data.page_size} go={page=>apply({page,q:filter.q})}/>
        </div>
      </>}
    <small className="dir-footnote">不含已删除课程。在籍学生按成绩簿名单统计。</small>
  </section>;
}
