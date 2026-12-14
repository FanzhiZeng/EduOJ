import { useEffect, useState } from "react";
import { api } from "../classroom/api";
import { combine,current,incidents,services,stateText,summarize,valid,type Snapshot,type State } from "./metrics";
import "./status.css";

export type Health =
  | {kind:"loading"}
  | {kind:"ready";node:string}
  | {kind:"timeout"}
  | {kind:"error"};

const clock=(time:number)=>new Date(time*1000).toLocaleTimeString("zh-CN",{hour:"2-digit",minute:"2-digit",hour12:false});
const stamp=(time:number)=>new Date(time*1000).toLocaleString("zh-CN",{month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit",hour12:false});

function Mark({state}:{state:State}){
  return <span className={"service-mark "+state}><i aria-hidden="true"/>{stateText[state]}</span>;
}

function Strip({snapshot,service,minutes}:{snapshot?:Snapshot;service:typeof services[number];minutes:number}){
  const [cursor,setCursor]=useState<number>();
  const [active,setActive]=useState(false);
  const {ranges,total,passed}=summarize(snapshot?.nodes??[],service.key,minutes);
  const end=Math.floor((snapshot?.at??Date.now()/1000)/60)*60;
  const step=minutes/60;
  function describe(i:number){
    const last=end-(59-i)*step*60;
    const at=step===1?clock(last):stamp(last-(step-1)*60)+" – "+clock(last);
    const range=ranges[i];
    return at+" · "+stateText[range.state]+(range.bad+range.ok?" · "+range.ok+"/"+(range.ok+range.bad)+" 次通过":"");
  }
  const point=cursor??59;
  const now=snapshot?combine(snapshot.nodes.map(n=>current(n,service.key,snapshot.at))):"missing";
  return <article className="service-row">
    <div className="service-title"><h3>{service.title}</h3><Mark state={now}/></div>
    <div className="strip-wrap" onPointerLeave={()=>setCursor(undefined)}>
      <div className="strip" aria-hidden="true">{ranges.map((r,i)=>
        <i key={i} className={r.state+((active||cursor!==undefined)&&i===point?" picked":"")}/>)}</div>
      <input type="range" min="0" max="59" step="1" value={point} aria-label={service.title+"采样历史"}
        aria-valuetext={describe(point)} onFocus={()=>setActive(true)}
        onBlur={()=>{setActive(false);setCursor(undefined)}}
        onKeyDown={e=>{if(e.key==="Escape")e.currentTarget.blur()}}
        onPointerMove={e=>{
          const rect=e.currentTarget.getBoundingClientRect();
          if(!(rect.width>0))return;
          const position=(e.clientX-rect.left)/rect.width;
          if(Number.isFinite(position))setCursor(Math.max(0,Math.min(59,Math.floor(position*60))));
        }} onChange={e=>setCursor(Number(e.target.value))}/>
      {(active||cursor!==undefined)&&<span className="sample-hint" aria-hidden="true"
        style={{left:Math.max(0,Math.min(100,point/59*100))+"%",transform:"translateX(-"+point/59*100+"%)"}}>{describe(point)}</span>}
    </div>
    <div className="service-meta">
      <details>
        <summary>节点详情</summary>
        <p>{service.description}</p>
        {snapshot?.nodes.map(n=><div key={n.name} className="node-detail">
          <strong>{n.name}</strong>
          <span>{n.last?"最近采样 "+stamp(n.last):"尚未采样"}</span>
          <Mark state={current(n,service.key,snapshot.at)}/>
        </div>)}
      </details>
      <span className="sample-count">{total?<>{passed} / {total} 次通过 · <strong>{(100*passed/total).toFixed(2)}%</strong></>:"暂无采样"}</span>
    </div>
  </article>;
}

export function Dashboard({status,attempt,retry,cluster}:{
  status:Health;attempt:number;retry:()=>void;cluster:boolean
}){
  const [minutes,setMinutes]=useState(60);
  const [snapshot,setSnapshot]=useState<Snapshot>();
  const [unavailable,setUnavailable]=useState(false);
  const [expanded,showMore]=useState(false);
  useEffect(()=>{
    if(!cluster)return;
    const controller=new AbortController();
    api<Snapshot>("/admin/status","GET",undefined,controller.signal).then(data=>{
      if(controller.signal.aborted)return;
      if(!valid(data))throw Error();
      setSnapshot(data);setUnavailable(false);
    }).catch(()=>{if(!controller.signal.aborted){setSnapshot(undefined);setUnavailable(true)}});
    return ()=>controller.abort();
  },[attempt,cluster]);
  const recent=snapshot?incidents(snapshot,minutes):[];
  const tasks=snapshot?services.flatMap(s=>snapshot.nodes.map(n=>current(n,s.key,snapshot.at))):[];
  const summary=combine(tasks);
  const loading=status.kind==="loading";
  const state=status.kind==="timeout"||status.kind==="error"?"failed":summary;
  const title=loading&&!snapshot?"正在检查服务":status.kind==="timeout"||status.kind==="error"?"教学平台连接异常":
    state==="healthy"?"所有监测项运行正常":state==="failed"?"部分服务检查失败":
    state==="partial"?"部分节点缺少数据":unavailable?"暂时无法读取监测数据":"正在等待节点采样";
  const haveData=snapshot?.nodes.some(n=>services.some(s=>/[01]/.test(n[s.key].slice(-minutes))));
  return <div className="system-status">
    <header><div><a className="status-logo" href="/">EduOJ</a><a href="/">返回课程</a></div></header>
    <main>
      <div className={"status-summary "+state} aria-live="polite">
        <svg aria-hidden="true" width="34" height="34" viewBox="0 0 32 32">
          <circle cx="16" cy="16" r="15" fill="currentColor"/>
          <path d={state==="healthy"?"M9 16l5 5 9-10":state==="failed"?"M16 9v9m0 5v.1":"M16 8v9l5 3"}
            fill="none" stroke="white" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round"/>
        </svg>
        <div><strong>{title}</strong>
          {loading?<p>正在连接…</p>:status.kind==="ready"?<p>已连接 · 响应节点 <b>{status.node}</b></p>:
            <p>{status.kind==="timeout"?"连接超时，请重新检查。":"连接失败，请确认 API 已启动。"}</p>}
        </div>
        <button onClick={retry} disabled={loading}><svg aria-hidden="true" width="15" height="15" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.6"><path d="M15 8a6.3 6.3 0 1 0-.8 4M15 2v6H9"/></svg>重新检查</button>
      </div>
      <div className="status-title"><h1>服务状态</h1>
        <div className="range-selector" role="group" aria-label="统计时段">{[60,1440].map(n=>
          <button key={n} aria-pressed={minutes===n} onClick={()=>{setMinutes(n);showMore(false)}}>{n===60?"近 1 小时":"近 24 小时"}</button>)}</div>
      </div>
      <div className="status-key">
        <span>{snapshot?"更新于 "+clock(snapshot.at):"尚无更新时间"} · 每分钟采样</span>
        <span><i className="healthy"/>正常<i className="failed"/>异常<i className="partial"/>不完整<i className="missing"/>无数据</span>
      </div>
      <div className="service-list">
        {services.map(service=><Strip key={service.key} snapshot={snapshot} minutes={minutes} service={service}/>)}
      </div>
      <p className="status-note">从左到右由早到晚。通过率按实际采样次数计算，缺失时段不计入。</p>
      <section className="status-events"><h2>近期异常</h2>
       {recent.length===0?<p>{haveData?"所选时段的有效采样中未发现异常。":"此时段暂无可用的监测记录。"}</p>:
        <><ul>{recent.slice(0,expanded?recent.length:5).map(r=>
          <li key={r.node+r.service+r.start}><time>{stamp(r.start)}{r.last!==r.start&&" – "+stamp(r.last)}</time>
            <strong>{r.service} · {r.node}</strong><span>{r.outcome}</span></li>)}</ul>
          {recent.length>5&&<button onClick={()=>showMore(!expanded)}>{expanded?"收起":"查看全部 "+recent.length+" 条"}</button>}</>}
      </section>
    </main>
  </div>;
}
