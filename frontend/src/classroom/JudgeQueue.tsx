import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, explain } from "./api";
import { Pages } from "./Pages";
import "./judgeQueue.css";

const labels={
  issues:"待排查", pending:"排队中", judging:"判题中",
  delayed:"等待异常", expired:"判题机超期未交回", se:"系统错误"
};
type Filter=keyof typeof labels;
type Row={
  run_id:number; submission_id:number; course:string; exercise:string;
  status:"Pending"|"Judging"|"SE"; trigger_type:"submit"|"rejudge";
  node:string|null; requested_at:string; lease_expires_at:string|null; finished_at:string|null;
  issue:"delayed"|"expired"|"se"|null; dispatch_attempts:number|null; claim_attempt:number;
};
type Result={
  configured_nodes?:string[];
  queue_available:boolean;queue_length:number|null;
  snapshot:{at:string;nodes:string[];counts:Record<Exclude<Filter,"issues">,number>;
    total:number;page:number;page_size:number;items:Row[]};
};
type Query={q:string;filter:Filter;node:string;page:number};
const initial:Query={q:"",filter:"issues",node:"",page:1};
const stamp=(value:string)=>new Date(value).toLocaleString("zh-CN",{
  month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit",second:"2-digit",hour12:false
});
function duration(now:string,start:string){
  const seconds=Math.max(0,Math.floor((Date.parse(now)-Date.parse(start))/1000));
  if(seconds<60)return seconds+" 秒";
  if(seconds<3600)return Math.floor(seconds/60)+" 分 "+seconds%60+" 秒";
  return Math.floor(seconds/3600)+" 小时 "+Math.floor(seconds%3600/60)+" 分";
}
function timing(row:Row,now:string){
  if(row.finished_at)return stamp(row.finished_at);
  if(row.issue==="expired"&&row.lease_expires_at)return "已超期 "+duration(now,row.lease_expires_at);
  return (row.status==="Pending"?"等待 ":"发起至今 ")+duration(now,row.requested_at);
}

export function JudgeQueue({active}:{active:boolean}){
  const [query,setQuery]=useState<Query>(initial);
  // Keep the actual page for polls and refreshes without refetching a
  // corrected page the server has already returned.
  const resolved=useRef<{query:Query;page:number}|undefined>(undefined);
  const [word,setWord]=useState("");
  const [revision,refresh]=useState(0);
  const [view,setView]=useState<{key:string;data?:Result;error?:string;loading:boolean}>({key:"",loading:false});
  const key=new URLSearchParams({q:query.q,filter:query.filter,node:query.node,page:String(query.page)}).toString();
  useEffect(()=>{
    if(!active)return;
    let timer:number|undefined;
    const ctl=new AbortController();
    let running=false;
    async function load(){
      if(ctl.signal.aborted||running||document.hidden)return;
      window.clearTimeout(timer);
      running=true;
      setView(old=>({key,loading:true,data:old.key===key?old.data:undefined}));
      try{
        const params=new URLSearchParams(key);
        if(resolved.current?.query===query)params.set("page",String(resolved.current.page));
        const result=await api<Result>("/admin/judge-queue?"+params,"GET",undefined,ctl.signal);
        if(ctl.signal.aborted)return;
        resolved.current={query,page:result.snapshot.page};
        setView({key,data:result,loading:false});
      }catch(e){
        if(!ctl.signal.aborted)setView({key,error:explain(e),loading:false});
      }finally{
        running=false;
        if(!ctl.signal.aborted)timer=window.setTimeout(load,30000);
      }
    }
    void load();
    document.addEventListener("visibilitychange",load);
    return ()=>{ctl.abort();window.clearTimeout(timer);document.removeEventListener("visibilitychange",load)};
  },[active,query,key,revision]);

  const result=view.key===key?view.data:undefined;
  const snapshot=result?.snapshot;
  const counts=snapshot?.counts;
  const total=counts?counts.delayed+counts.expired+counts.se:undefined;
  const loading=view.key!==key||view.loading;
  function filter(changes:Partial<Query>){
    setQuery({...query,q:changes.page===undefined?word.trim():query.q,page:1,...changes});
  }
  function submit(e:FormEvent){
    e.preventDefault();
    filter({q:word.trim()});
  }
  const nodes=new Set([...(result?.configured_nodes??[]),...(snapshot?.nodes??[])]);
  if(query.node&&query.node!=="@waiting")nodes.add(query.node);
  return <section className="panel directory judge-queue" aria-label="判题排查">
    <div className="dir-heading">
      <h2>判题排查</h2>
      <button className="quiet" onClick={()=>refresh(x=>x+1)} disabled={loading}>{loading?"读取中…":"刷新"}</button>
    </div>
    <div className="queue-info">
      <span>Redis 消息数 <strong>{!result?"—":result.queue_available&&result.queue_length!=null?result.queue_length:"不可用"}</strong></span>
      <span>{snapshot&&"更新于 "+stamp(snapshot.at)+" · "}每 30 秒刷新</span>
    </div>
    <form role="search" aria-label="查找判题任务" className="queue-search" onSubmit={submit}>
      <input aria-label="搜索判题任务" type="search" value={word} placeholder="提交编号、课程或题目" onChange={e=>setWord(e.target.value)}/>
      <select aria-label="判题节点" value={query.node} onChange={e=>filter({node:e.target.value})}>
        <option value="">全部节点</option>
        <option value="@waiting">未分配</option>
        {[...nodes].map(n=><option key={n} value={n}>{n}</option>)}
      </select>
      <button type="submit">查询</button>
    </form>
    <div role="group" aria-label="任务状态" className="queue-types">
      {(["issues","pending","judging"] as const).map(k=><button type="button" key={k} className="quiet"
        aria-pressed={query.filter===k} onClick={()=>filter({filter:k})}>
        {labels[k]} <strong>{(k==="issues"?total:counts?.[k])??"—"}</strong>
      </button>)}
    </div>
    <div className="queue-signals" role="group" aria-label="按异常类型筛选">
      {(["delayed","expired","se"] as const).map(k=><button className="quiet" type="button"
        key={k} aria-pressed={query.filter===k} onClick={()=>filter({filter:query.filter===k?"issues":k})}>
        <span>{labels[k]}{k==="se"&&" · 24h"}</span>
        <strong>{counts?.[k]??"—"}</strong>
      </button>)}
    </div>
    {view.key===key&&view.error?<p role="alert">判题状态不可用。{view.error}</p>:
     !snapshot?<p role="status">正在读取判题任务…</p>:<>
      <div className="queue-caption">
        <strong>{labels[query.filter]} · {snapshot.total} 条</strong>
        {(query.q||query.node||query.filter!=="issues")&&<button type="button" className="quiet"
          onClick={()=>{setWord("");setQuery({...initial})}}>清除筛选</button>}
      </div>
      {!snapshot.items.length?<p className="queue-empty" role="status">
        {query.filter==="issues"&&!query.q&&!query.node?"当前没有需要排查的判题记录。":"没有符合条件的判题记录。"}
      </p>:<table className="jobs" aria-label="判题记录">
        <thead><tr><th scope="col">提交 / 判题</th><th scope="col">题目与课程</th><th scope="col">节点</th>
          <th scope="col">状态与时间</th><th scope="col">投递重试</th></tr></thead>
        <tbody>{snapshot.items.map(row=><tr key={row.run_id}>
          <th scope="row">#{row.submission_id}<small>{row.trigger_type==="rejudge"?"重判":"判题"} #{row.run_id}</small></th>
          <td>{row.exercise}<small>{row.course}</small></td>
          <td>{row.node??"未分配"}</td>
          <td><strong className={row.issue??""}>{row.issue?labels[row.issue]:row.status==="Pending"?"排队中":"判题中"}</strong>
            <small>{timing(row,snapshot.at)}</small></td>
          <td><span>投递重试 </span>{row.dispatch_attempts===null?"—":Math.max(0,row.dispatch_attempts-1)+" 次"}</td>
        </tr>)}</tbody>
      </table>}
      <Pages page={snapshot.page} total={snapshot.total} size={snapshot.page_size} go={page=>filter({page})}/>
    </>}
    <details className="queue-explain"><summary>哪些任务需要排查？</summary>
      <p>等待异常包括排队满 60 秒或投递达到 3 次的任务。判题机超期未交回（租约过期）表示节点在规定时间内没有交回结果，其他节点可以接手。学生程序的运行超时（TLE）单独判定。</p>
      <p>系统错误只统计近 24 小时内结束的 SE。按判题编号统计，重判另计。答案或编译错误不计入。</p>
      <p>状态计数随搜索条件和节点变化，排队中和判题中也包含各自的异常。Redis 消息数是全局未消费消息数，可能和数据库任务数不同。重试次数不含首次投递。</p>
    </details>
  </section>;
}
