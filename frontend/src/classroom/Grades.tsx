import { useEffect, useId, useState } from "react";
import { api, binary, explain } from "./api";
import "./gradebook.css";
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

function Matrix({report}:{report:Report}){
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
      {text&&<span role="status">匹配 {rows.length} 人，统计和导出仍覆盖全班。</span>}
    </div>
    <div tabIndex={0} role="region" aria-labelledby={caption} className="grade-scroll">
      <table>
        <caption id={caption}>全班成绩 · 各题最高有效分</caption>
        <thead><tr><th scope="col">学生</th>
          {report.exercises.map(ex=><th key={ex.id} scope="col">{ex.title}<small>#{ex.id} · {ex.included?"计分":"练习"} · 满分 {ex.max_score}</small></th>)}
          <th scope="col">总分<small>满分 {report.max_total}</small></th>
        </tr></thead>
        <tbody>{rows.map(row=><tr key={row.user_id}>
          <th scope="row">{row.display_name}<small>{row.username}</small></th>
          {report.exercises.map(ex=><td key={ex.id}><Score value={row.scores[ex.id]}/></td>)}
          <td><strong>{report.max_total?row.total:"—"}</strong></td>
        </tr>)}</tbody>
        <tfoot><tr><th scope="row">全班通过率</th>
          {report.exercises.map(ex=><td key={ex.id}>{report.pass_rates?.[ex.id]}%</td>)}
          <td>—</td>
        </tr></tfoot>
      </table>
    </div>
    <p className="meta">通过率 = 至少一次正式有效作答全部正确的人数 ÷ 全班在籍学生人数。未作答也计入分母，四舍五入到满分不算通过。</p>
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
    <div className="grade-actions">
      <h2>成绩簿</h2>
      <button className="quiet" onClick={()=>{if(plan&&!mine)plan.refresh();else refresh(n=>n+1)}}>刷新成绩</button>
      {staff&&<button className="quiet" onClick={()=>setMine(v=>!v)}>{mine?"返回全班成绩":"查看我的成绩"}</button>}
      {data?.class_view&&<button disabled={exporting||!data.rows.length||!data.exercises.length} onClick={download}>{exporting?"正在导出…":"导出全班 CSV"}</button>}
    </div>
    {plan&&data?.class_view&&<GradingPlan {...plan}/>}
    {error&&<p role="alert">{error}</p>}
    {!data&&!error&&<p role="status">正在读取成绩…</p>}
    {data&&(!data.exercises.length?<p>还没有可见的习题。</p>:<>
      {!data.max_total&&<p>尚无计分作业，练习分数仅供参考。</p>}
      {data.class_view?<Matrix report={data}/>:<Personal report={data}/>}
      <p className="meta">练习不计入总分。各次作答按当前满分折算后取最高分。“—”表示暂无有效成绩，汇总时计为 0 分。重判完成前保留原成绩。</p>
    </>)}
  </section>;
}
