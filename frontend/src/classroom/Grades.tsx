import { useEffect, useId, useState } from "react";
import { api, binary, explain } from "./api";
import "./gradebook.css";
import {canLeaveEditor} from "./CourseOutline";
import { GradingPlan } from "./GradingPlan";
import type { ComponentProps } from "react";

type Report = {
  class_view:boolean;
  trial_view:boolean;
  exercises:{id:number;title:string;max_score:number;included:boolean}[];
  rows:{user_id:number;username:string;display_name:string;total:number;scores:Record<number,number>}[];
  max_total:number;
  average?:number;
  pass_rates?:Record<number,number>;
};

function Score({value}:{value?:number}){
  return value===undefined?<span aria-label="暂无有效成绩" className="meta">—</span>:<>{value}</>;
}

function Personal({report}:{report:Report}){
  const row=report.rows[0];
  if(!row)return <p>暂无个人成绩。</p>;
  return <>
    {report.trial_view&&<p>仅显示本人的试答，不计入学生成绩。</p>}
    {report.max_total>0&&<p className="grade-total">{report.trial_view?"试答总分":"总分"} <strong>{row.total}</strong> / {report.max_total}</p>}
    <table>
      <caption>我的成绩</caption>
      <thead><tr><th scope="col">题目</th><th scope="col">满分</th><th scope="col">最高分</th></tr></thead>
      <tbody>{report.exercises.map(ex=><tr key={ex.id}>
        <th scope="row">{ex.title}<small> · {ex.included?"计分作业":"练习"}</small></th><td>{ex.max_score}</td><td><Score value={row.scores[ex.id]}/></td>
      </tr>)}</tbody>
    </table>
  </>;
}

function Rate({value}:{value?:number}) {
  return value == null ? <>—</> : <>{value}%</>;
}

type GradeRow = Report["rows"][number];

function StudentResults({report,rows}:{report:Report;rows:GradeRow[]}) {
  return <div className="student-results" role="region" aria-label="全班成绩 · 逐人明细">
    {rows.map(row=><details key={row.user_id}>
      <summary>
        <span className="student-name">{row.display_name}<small>{row.username}</small></span>
        <span className="student-total">{report.max_total ? <>{row.total} <small>/ {report.max_total}</small></> : "仅练习"}</span>
      </summary>
      <dl>{report.exercises.map(ex=><div key={ex.id}>
        <dt>{ex.title}<small>#{ex.id} · {ex.included?"计分":"练习"}</small></dt>
        <dd><Score value={row.scores[ex.id]}/> <small>/ {ex.max_score}</small></dd>
      </div>)}</dl>
    </details>)}
    <details className="class-rates">
      <summary>全班通过率</summary>
      <dl>{report.exercises.map(ex=><div key={ex.id}>
        <dt>{ex.title}<small>#{ex.id}</small></dt>
        <dd><Rate value={report.pass_rates?.[ex.id]}/></dd>
      </div>)}</dl>
    </details>
  </div>;
}

function ClassGrades({report}:{report:Report}){
  const [compact,setCompact]=useState(()=>window.matchMedia?.("(max-width: 42rem)").matches ?? false);
  const [byStudent,chooseView]=useState<boolean>();
  const individual=byStudent ?? compact;
  useEffect(()=>{
    const query=window.matchMedia?.("(max-width: 42rem)");
    if(!query)return;
    const update=()=>setCompact(query.matches);
    query.addEventListener("change",update);
    return ()=>query.removeEventListener("change",update);
  },[]);
  const caption=useId();
  const [search,setSearch]=useState("");
  const text=search.trim().toLowerCase();
  const rows=report.rows.filter(r=>(r.display_name+" "+r.username).toLowerCase().includes(text));
  if(!report.rows.length)return <p>课程中还没有学生。</p>;
  return <>
    <dl className="grade-stats">
      <div><dt>在籍学生</dt><dd>{report.rows.length} 人</dd></div>
      <div><dt>计分作业</dt><dd>{report.exercises.filter(ex=>ex.included).length} 道</dd></div>
      {report.average!==undefined&&<div><dt>班级平均分</dt><dd>{report.average} <small>/ {report.max_total}</small></dd></div>}
    </dl>
    <div className="grade-actions">
      <label>查找学生 <input type="search" value={search} placeholder="姓名或用户名" onChange={e=>setSearch(e.target.value)}/></label>
      <div className="view-options" role="group" aria-label="成绩展示方式">
        <button type="button" className="quiet" aria-pressed={individual} onClick={()=>chooseView(true)}>逐人明细</button>
        <button type="button" className="quiet" aria-pressed={!individual} onClick={()=>chooseView(false)}>全班矩阵</button>
      </div>
    </div>
    {text&&<p role="status" className="search-feedback">{rows.length?"匹配 "+rows.length+" 人":"没有匹配的学生"}，统计和导出仍覆盖全班。</p>}
    {individual ? <StudentResults report={report} rows={rows}/> :
    <div tabIndex={0} role="region" aria-labelledby={caption} className="grade-scroll">
      <table>
        <caption id={caption}>全班成绩 · 各题最高有效分</caption>
        <thead><tr><th scope="col">学生</th>
          {report.exercises.map(ex=><th key={ex.id} scope="col">{ex.title}<small>#{ex.id} · {ex.included?"计分":"练习"} · {ex.max_score} 分</small></th>)}
          <th scope="col">总分<small>满分 {report.max_total}</small></th>
        </tr></thead>
        <tbody>{rows.map(row=><tr key={row.user_id}>
          <th scope="row">{row.display_name}<small>{row.username}</small></th>
          {report.exercises.map(ex=><td key={ex.id}><Score value={row.scores[ex.id]}/></td>)}
          <td><strong>{report.max_total?row.total:"—"}</strong></td>
        </tr>)}</tbody>
        <tfoot><tr><th scope="row">全班通过率</th>
          {report.exercises.map(ex=><td key={ex.id}><Rate value={report.pass_rates?.[ex.id]}/></td>)}
          <td>—</td>
        </tr></tfoot>
      </table>
    </div>}
  </>;
}

export function Grades({course,staff,plan}:{course:number;staff:boolean;plan?:ComponentProps<typeof GradingPlan>}){
  const [mine,setMine]=useState(false);
  const [revision,refresh]=useState(0);
  const [exporting,setExporting]=useState(false);
  const [error,setError]=useState("");
  const [data,setData]=useState<Report>();
  const base="/courses/"+course+"/gradebook";
  useEffect(()=>{
    const ctl=new AbortController();
    setError("");setData(undefined);
    api<Report>(base+"/matrix"+(mine?"?scope=mine":""),"GET",undefined,ctl.signal)
      .then(report=>{if(!ctl.signal.aborted)setData(report)})
      .catch(e=>{if(!ctl.signal.aborted)setError(explain(e))});
    return ()=>ctl.abort();
  },[base,mine,revision,plan?.detail.revision]);

  async function download(){
    setExporting(true);setError("");
    try{
      const response=await binary(base+".csv");
      if(!response.headers.get("content-type")?.startsWith("text/csv"))throw new Error("Invalid CSV");
      const href=URL.createObjectURL(await response.blob());
      const link=document.createElement("a");
      link.href=href;
      link.download="eduoj-course-"+course+"-grades.csv";
      link.click();
      setTimeout(()=>URL.revokeObjectURL(href),1000);
    }catch(e){setError("导出失败，"+explain(e))}
    finally{setExporting(false)}
  }

  return <section className="panel gradebook">
    <div className="grade-actions page-actions">
      <h2>成绩簿</h2>
      <button className="quiet" onClick={()=>{if(!canLeaveEditor())return;if(plan&&!mine)plan.refresh();else refresh(n=>n+1)}}>刷新成绩</button>
      {staff&&<button className="quiet" onClick={()=>{if(canLeaveEditor())setMine(v=>!v)}}>{mine?"返回全班成绩":"查看我的成绩"}</button>}
      {data?.class_view&&<button disabled={exporting||!data.rows.length||!data.exercises.length} onClick={download}>{exporting?"正在导出…":"导出全班 CSV"}</button>}
    </div>
    {plan&&data?.class_view&&<GradingPlan {...plan}/>}
    {error&&<p role="alert">{error}</p>}
    {!data&&!error&&<p role="status">正在读取成绩…</p>}
    {data&&(!data.exercises.length?<p>还没有可见的习题。</p>:<>
      {!data.max_total&&<p>尚无计分作业，练习分数仅供参考。</p>}
      {data.class_view?<ClassGrades report={data}/>:<Personal report={data}/>}
      <details className="grade-help">
        <summary>成绩如何计算？</summary>
        {data.class_view&&<p>通过率 = 至少一次正式有效作答全部正确的人数 ÷ 全班在籍学生人数。未作答也计入分母，四舍五入到满分不算通过。</p>}
        <p>练习不计入总分。每次作答按当前满分折算，取最高分。“—”表示暂无有效成绩，汇总时计为 0 分。重判完成前保留原成绩。</p>
      </details>
    </>)}
  </section>;
}
