import { Fragment, useEffect, useId, useRef, useState, type FormEvent } from "react";
import { api, explain, type Detail, type Verdict } from "./api";
import { canLeaveEditor } from "./CourseOutline";
import { inProgress } from "./watchSubmission";

type Row = {
  id:number; title:string; display_name:string; username:string; language:string;
  status:string; score:number|null; max_score?:number; is_trial?:boolean|null; created_at:string;
};
type Run = Omit<Verdict,"id"> & {
  run_id:number; testcase_version:number; grading_rule_version:number; trigger_type:string;
  triggered_by:string; reason:string; requested_at:string; max_score:number;
  time_limit_ms:number; memory_limit_mb:number;
};
type History = {source_code:string; language:string; current_run_id:number; runs:Run[]};
const statuses=["Pending","Judging","AC","WA","CE","RE","TLE","MLE","OLE","SE"];
const time=(value:string)=>new Date(value).toLocaleString("zh-CN",{hour12:false});
const language=(name:string)=>({python3:"Python 3",c:"C17",cpp:"C++17"}[name]??name);

function useReview<T>(path:string,revision:number,waiting:(data:T)=>boolean):{data?:T;error?:string}{
  const [state,set]=useState<{path:string;data?:T;error?:string}>();
  useEffect(()=>{
    const ctl=new AbortController();
    let timer:ReturnType<typeof setTimeout>;
    async function load(){
      try {
        const data=await api<T>(path,"GET",undefined,ctl.signal);
        if(ctl.signal.aborted)return;
        set({path,data});
        if(waiting(data))timer=setTimeout(load,3000);
      }catch(e){if(!ctl.signal.aborted)set({path,error:explain(e)})}
    }
    void load();
    return ()=>{ctl.abort();clearTimeout(timer)};
  },[path,revision,waiting]);
  return state?.path===path?state:{};
}
const waitingRows=(rows:Row[])=>rows.some(row=>inProgress(row.status));
const waitingHistory=(h:History)=>inProgress(h.runs[0]?.status ?? "");

function Rejudge({target,label,done}:{target:string;label:string;done:(msg:string)=>void}){
  const [busy,setBusy]=useState(false),[error,setError]=useState("");
  async function submit(event:FormEvent<HTMLFormElement>){
    event.preventDefault();
    const form=event.currentTarget;
    if(!window.confirm("确认"+label+"？将使用最新测试点，原有判题记录会保留。"))return;
    setError("");setBusy(true);
    try{
      const {queued}=await api<{queued:number}>(target+"/rejudge","POST",{reason:new FormData(form).get("reason")});
      form.reset();
      done("已加入重判队列，共 "+queued+" 份提交。");
    }catch(e){setError(explain(e))}finally{setBusy(false)}
  }
  return <form onSubmit={submit}>
    <label>重判原因（选填）<input name="reason" disabled={busy} maxLength={500} /></label>
    <button disabled={busy}>{busy?"正在加入队列…":label}</button>
    {error&&<p role="alert">{error}</p>}
  </form>;
}

function Inspect({id,revision,done,editable}:{id:number;revision:number;done:(msg:string)=>void;editable:boolean}){
  const {data,error}=useReview<History>("/submissions/"+id+"/runs",revision,waitingHistory);
  if(error)return <p role="alert">{error}</p>;
  if(!data)return <p>正在读取判题记录…</p>;
  return <section className="review-detail">
    <h3>提交 #{id} · {language(data.language)}</h3>
    <pre className="review-source" tabIndex={0} aria-label="提交源码">{data.source_code}</pre>
    {editable&&!waitingHistory(data)&&<Rejudge target={"/submissions/"+id} label={"重判提交 #"+id} done={done}/>}
    <h4>历次判题</h4>
    {data.runs.map(run=><details key={run.run_id} open={run===data.runs[0]}>
      <summary>#{run.run_id} · {run.trigger_type==="rejudge"?"重判":"初判"} · {run.status}
        {run.score!==null&&" · "+run.score+" / "+run.max_score}
        {data.current_run_id===run.run_id&&run.score!==null&&" · 当前有效"}</summary>
      <p>{time(run.requested_at)} · {run.triggered_by} {run.judge_node&&" · "+run.judge_node}</p>
      <p>测试集 v{run.testcase_version} · 评分规则 v{run.grading_rule_version} · {run.time_limit_ms} ms · {run.memory_limit_mb} MiB</p>
      {run.reason&&<p>重判原因　{run.reason}</p>}
      {run.compile_output&&<pre>{run.compile_output}</pre>}
      {run.cases.map(c=><p key={c.case_no}>测试点 {c.case_no}　{c.status}　{c.time_ms} ms　{c.memory_kb} KiB</p>)}
    </details>)}
  </section>;
}

export function Review({course}:{course:Detail}){
  const [filter,setFilter]=useState(""),[pages,setPages]=useState<number[]>([]);
  const [selected,select]=useState<number>(),[rev,refresh]=useState(0),[notice,announce]=useState("");
  const [problem,setProblem]=useState("");
  const [filtersOpen,setFiltersOpen]=useState(()=>!window.matchMedia?.("(max-width: 42rem)").matches);
  const formRef=useRef<HTMLFormElement>(null);
  const filterToggle=useRef<HTMLElement>(null);
  const detailId=useId();
  const batch=useRef<HTMLDetailsElement>(null);
  const list=useRef<HTMLDivElement>(null);
  const leaveDetail=()=>!list.current || canLeaveEditor(list.current);
  const current=course.exercises.find(e=>String(e.id)===problem);
  const query=new URLSearchParams(filter);
  if(pages.length)query.set("before",String(pages.at(-1)));
  const {data,error}=useReview<Row[]>("/courses/"+course.id+"/submissions?"+query,rev,waitingRows);
  const editable=!course.archived_at&&course.status!=="archived";
  function page(next:number[]){setPages(next);select(undefined);announce("")}
  function done(message:string){announce(message);refresh(v=>v+1)}
  function search(e:FormEvent<HTMLFormElement>){
    e.preventDefault();
    if(!leaveDetail())return;
    const params=new URLSearchParams();
    new FormData(e.currentTarget).forEach((val,key)=>{if(val)params.set(key,String(val))});
    setFilter(params.toString());page([]);refresh(v=>v+1);
    if(window.matchMedia?.("(max-width: 42rem)").matches) {
      setFiltersOpen(false);
      filterToggle.current?.focus();
    }
  }
  return <section className="panel review">
    <div className="page-actions">
      <h2>提交审阅</h2>
      <button className="quiet" onClick={()=>refresh(v=>v+1)}>刷新记录</button>
    </div>
    <details className="review-filters" open={filtersOpen} onToggle={e=>setFiltersOpen(e.currentTarget.open)}>
      <summary ref={filterToggle}>筛选条件{filter && "（已应用 "+new URLSearchParams(filter).size+" 项）"}</summary>
      <form ref={formRef} className="review-filter" onSubmit={search}>
        <label>编程题<select name="exercise" value={problem} onChange={e=>{
          if(!batch.current || canLeaveEditor(batch.current)) setProblem(e.target.value);
        }}>
          <option value="">全部题目</option>{course.exercises.map(e=><option key={e.id} value={e.id}>{e.title}</option>)}
        </select></label>
        <label>学生<input name="student" placeholder="姓名或用户名"/></label>
        <label>最新状态<select name="status"><option value="">全部状态</option>{statuses.map(s=><option key={s}>{s}</option>)}</select></label>
        <label>语言<select name="language"><option value="">全部语言</option>{["python3","c","cpp"].map(l=><option key={l} value={l}>{language(l)}</option>)}</select></label>
        <div className="filter-actions">
          <button>筛选</button>
          <button type="button" className="quiet" onClick={()=>{
            if (!canLeaveEditor()) return;
            formRef.current?.reset();
            setProblem("");setFilter("");page([]);refresh(v=>v+1);
          }}>清空</button>
        </div>
      </form>
      {editable&&!current&&<p className="meta">按编程题筛选后可发起整题重判。</p>}
    </details>
    {editable&&current&&query.get("exercise")===problem&&<details ref={batch} key={problem}>
      <summary>整题重判 · {current.title}</summary>
      <p>范围包括这道题的全部提交，学生、状态和语言筛选只影响列表。</p>
      <Rejudge target={"/exercises/"+problem} label={"重判《"+current.title+"》全部提交"} done={done}/>
    </details>}
    {notice && <p role="status">{notice}</p>}
    {error?<p role="alert">{error}</p>:!data?<p>正在读取…</p>:!data.length?<p>没有符合条件的编程提交。</p>:
    <div ref={list} className="review-table" role="region" aria-label="编程提交列表" tabIndex={0}><table>
      <thead><tr><th scope="col">提交</th><th scope="col">提交人</th><th scope="col">题目</th><th scope="col">语言</th><th scope="col">最新状态</th><th scope="col">有效分</th></tr></thead>
      <tbody>{data.slice(0,50).map(row=>{
        const expanded=selected===row.id;
        return <Fragment key={row.id}>
          <tr className="submission-row" data-expanded={expanded}>
            <td className="submission-number">
              <button className="quiet" aria-expanded={expanded} aria-controls={expanded?detailId:undefined}
                onClick={()=>{
                  if(selected!==undefined && !leaveDetail())return;
                  select(expanded?undefined:row.id);
                }}>#{row.id}</button>
              <small>{time(row.created_at)}</small>
            </td>
            <td className="submission-user">{row.display_name}<small>{row.username}</small>
              {row.is_trial===true&&<strong className="trial-tag">试答</strong>}
              {row.is_trial===null&&<small>身份待核对</small>}
            </td>
            <td className="submission-title">{row.title}</td>
            <td className="submission-language">{language(row.language)}</td>
            <td className="submission-status"><strong data-status={row.status}>{row.status}</strong></td>
            <td className="submission-score">{row.score??"—"}{row.score!==null&&row.max_score!=null&&<small> / {row.max_score}</small>}</td>
          </tr>
          {expanded && <tr className="submission-detail"><td colSpan={6} id={detailId}>
            <Inspect id={row.id} revision={rev} editable={editable} done={done}/>
          </td></tr>}
        </Fragment>;
      })}</tbody>
    </table></div>}
    {(pages.length>0 || (data && data.length>50)) && <nav className="review-pagination" aria-label="提交翻页">
      {pages.length>0&&<button className="quiet" onClick={()=>{if(leaveDetail())page(pages.slice(0,-1))}}>上一页</button>}
      {data&&data.length>50&&<button className="quiet" onClick={()=>{if(leaveDetail())page([...pages,data[49].id])}}>下一页</button>}
    </nav>}
  </section>;
}
