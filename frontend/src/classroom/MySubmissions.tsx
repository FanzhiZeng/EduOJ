import { useEffect, useState } from "react";
import {api,explain} from "./api";

type Entry = {
  id:number; exercise_id:number; title:string|null; language:string|null;
  status:string; score:number|null; max_score:number; created_at:string; is_trial:boolean|null;
};
type Program = {source_code:string; runs:{run_id:number;status:string;score:number|null;max_score:number}[]};
const when=(date:string)=>new Date(date).toLocaleString("zh-CN",{hour12:false});
const labels:Record<string,string>={correct:"正确",partial:"部分正确",incorrect:"错误"};

function CodeHistory({id}:{id:number}){
  const [data,setData]=useState<Program>(),[error,setError]=useState("");
  useEffect(()=>{
    const ctl=new AbortController();
    api<Program>("/submissions/"+id+"/runs","GET",undefined,ctl.signal)
      .then(v=>{if(!ctl.signal.aborted)setData(v)})
      .catch(e=>{if(!ctl.signal.aborted)setError(explain(e))});
    return ()=>ctl.abort();
  },[id]);
  if(error)return <p role="alert">{error}</p>;
  if(!data)return <p role="status">正在获取本人源码…</p>;
  return <div>
    <pre><code>{data.source_code}</code></pre>
    {data.runs.map(run=><p key={run.run_id}>判题 #{run.run_id} · {run.status} {run.score!=null&&" · "+run.score+" / "+run.max_score}</p>)}
  </div>;
}

export function MySubmissions({course}:{course:number}){
  const [rows,setRows]=useState<Entry[]>([]),[selected,select]=useState<number>();
  const [before,setBefore]=useState<number>(),[busy,setBusy]=useState(true);
  const [more,setMore]=useState(false),[error,setError]=useState("");
  const [retry,setRetry]=useState(0);
  useEffect(()=>{
    const ctl=new AbortController();
    setBusy(true);setError("");
    api<Entry[]>("/courses/"+course+"/my-submissions"+(before?"?before="+before:""),"GET",undefined,ctl.signal)
      .then(page=>{
        if(ctl.signal.aborted)return;
        setRows(prev=>before?[...prev,...page]:page);
        setMore(page.length===20);
      })
      .catch(e=>{if(!ctl.signal.aborted){setRows([]);select(undefined);setMore(false);setError(explain(e))}})
      .finally(()=>{if(!ctl.signal.aborted)setBusy(false)});
    return ()=>ctl.abort();
  },[course,before,retry]);
  return <section className="panel submission-history">
    <h2>我的提交</h2>
    <p className="meta">分数按当次判题的满分显示。隐藏题目仍可查看自己的代码。</p>
    <button className="quiet" disabled={busy} onClick={()=>{setBefore(undefined);select(undefined);setRetry(x=>x+1)}}>刷新记录</button>
    {error&&<p role="alert">{error}</p>}
    {!busy&&!rows.length&&!error&&<p>还没有提交记录。</p>}
    {rows.map(row=><article key={row.id}>
      <h3>#{row.id} · {row.title??"题目暂不可见"} {row.is_trial&&<small>试答</small>}</h3>
      <p>{when(row.created_at)} · {labels[row.status]??row.status}
        {row.score!=null&&" · "+row.score+" / "+row.max_score}</p>
      {row.language&&<button className="quiet" aria-expanded={selected===row.id}
        onClick={()=>select(selected===row.id?undefined:row.id)}>{selected===row.id?"收起源码":"查看本人源码"} · {row.language}</button>}
      {selected===row.id&&<CodeHistory id={row.id}/>}
    </article>)}
    {busy&&<p role="status">正在读取记录…</p>}
    {!busy&&more&&<button onClick={()=>setBefore(rows.at(-1)?.id)}>更早的提交</button>}
  </section>;
}
