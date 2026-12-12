import { useEffect, useId, useState } from "react";
import { api, binary, explain } from "./api";
import "./gradebook.css";

type Report = {
  class_view:boolean;
  exercises:{id:number;title:string;max_score:number}[];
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
    <p className="grade-total">总分 <strong>{row.total}</strong> / {report.max_total}</p>
    <table>
      <caption>我的成绩</caption>
      <thead><tr><th scope="col">题目</th><th scope="col">满分</th><th scope="col">最高分</th></tr></thead>
      <tbody>{report.exercises.map(ex=><tr key={ex.id}>
        <th scope="row">{ex.title}</th><td>{ex.max_score}</td><td><Score value={row.scores[ex.id]}/></td>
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
      <div><dt>已发布习题</dt><dd>{report.exercises.length} 道</dd></div>
      <div><dt>班级平均分</dt><dd>{report.average} <small>/ {report.max_total}</small></dd></div>
    </dl>
    <div className="grade-actions">
      <label>查找学生 <input type="search" value={search} placeholder="姓名或用户名" onChange={e=>setSearch(e.target.value)}/></label>
      {text&&<span role="status">匹配 {rows.length} 人，统计和导出仍覆盖全班。</span>}
    </div>
    <div tabIndex={0} role="region" aria-labelledby={caption} className="grade-scroll">
      <table>
        <caption id={caption}>全班成绩 · 各题最高有效分</caption>
        <thead><tr><th scope="col">学生</th>
          {report.exercises.map(ex=><th key={ex.id} scope="col">{ex.title}<small>#{ex.id} · 满分 {ex.max_score}</small></th>)}
          <th scope="col">总分<small>满分 {report.max_total}</small></th>
        </tr></thead>
        <tbody>{rows.map(row=><tr key={row.user_id}>
          <th scope="row">{row.display_name}<small>{row.username}</small></th>
          {report.exercises.map(ex=><td key={ex.id}><Score value={row.scores[ex.id]}/></td>)}
          <td><strong>{row.total}</strong></td>
        </tr>)}</tbody>
        <tfoot><tr><th scope="row">全班通过率</th>
          {report.exercises.map(ex=><td key={ex.id}>{report.pass_rates?.[ex.id]}%</td>)}
          <td>—</td>
        </tr></tfoot>
      </table>
    </div>
    <p className="meta">通过率按每题达到满分的人数占全班在籍学生人数的比例计算。</p>
  </>;
}

export function Grades({course,staff}:{course:number;staff:boolean}){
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
  },[base,mine,revision]);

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
      <button className="quiet" onClick={()=>refresh(n=>n+1)}>刷新成绩</button>
      {staff&&<button className="quiet" onClick={()=>setMine(v=>!v)}>{mine?"返回全班成绩":"查看我的成绩"}</button>}
      {data?.class_view&&<button disabled={exporting||!data.rows.length||!data.exercises.length} onClick={download}>{exporting?"正在导出…":"导出全班 CSV"}</button>}
    </div>
    {error&&<p role="alert">{error}</p>}
    {!data&&!error&&<p role="status">正在读取成绩…</p>}
    {data&&(!data.exercises.length?<p>还没有已发布的习题。</p>:<>
      {data.class_view?<Matrix report={data}/>:<Personal report={data}/>}
      <p className="meta">“—”表示暂无有效成绩，汇总时计为 0 分。重判完成前保留原成绩。</p>
    </>)}
  </section>;
}
