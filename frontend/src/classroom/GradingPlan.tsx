import {canLeaveEditor} from "./CourseOutline";
import { useState, type FormEvent } from "react";
import { api, ApiError, explain, type Detail } from "./api";

type Rule = {purpose:"graded"|"practice";max_score:number;included:boolean};
type Preview = {
  preview_token:string;
  impact:{
    before:Rule;after:Rule;old_max_total:number;new_max_total:number;
    affected_students:number;has_submissions:boolean;effective_visible:boolean;
    examples:{before:number;after:number}[];
  };
};
type Task = Pick<Detail["exercises"][number],"id"|"title"|"max_score"|"revision"|"purpose"|"effective_visible">;
type Props = {detail:Detail;teacher:boolean;refresh:()=>void};

const label = (purpose:Task["purpose"])=>purpose==="graded"?"计分作业":"练习";

function RuleForm({task,teacher,detail,refresh}:Props & {task:Task}){
  const [purpose,setPurpose]=useState(task.purpose);
  const [max,setMax]=useState(String(task.max_score));
  const [reason,setReason]=useState("");
  const [preview,setPreview]=useState<Preview>();
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const impact=preview?.impact;
  const editable=teacher||task.purpose==="practice";
  const changed=purpose!==task.purpose||Number(max)!==task.max_score;
  function invalidate(){setPreview(undefined);setError("");}
  async function submit(event:FormEvent){
    event.preventDefault();
    if(!editable||!changed||busy)return;
    if(impact?.has_submissions&&!reason.trim()){setError("请填写修改原因。");return;}
    const path="/exercises/"+task.id+"/grading";
    const input={purpose,max_score:Number(max),revision:task.revision,course_revision:detail.revision};
    setBusy(true);setError("");
    try {
      if(!preview){
        setPreview(await api<Preview>(path+"/preview","POST",input));
      }else{
        await api(path,"PATCH",{...input,reason:reason.trim(),preview_token:preview.preview_token});
        refresh();
      }
    }catch(e){
      if(e instanceof ApiError && e.status===409)setPreview(undefined);
      setError(explain(e));
    }finally{setBusy(false);}
  }
  return <form className="rule-form" aria-label="调整习题计分" onSubmit={submit}>
    <p>当前为{label(task.purpose)}，满分 {task.max_score} 分。{!task.effective_visible?"本题或上级已隐藏，暂不计入总分。":task.purpose==="graded"?"已计入课程总分。":"练习成绩不计入总分。"}</p>
    {editable?<div className="grade-actions">
      {teacher&&<label>习题用途<select value={purpose} disabled={busy} onChange={e=>{invalidate();setPurpose(e.target.value as Rule["purpose"])}}>
        <option value="practice">练习</option><option value="graded">计分作业</option>
      </select></label>}
      <label>习题满分<input type="number" min="1" max="100000" step="1" required disabled={busy} value={max} onChange={e=>{invalidate();setMax(e.target.value)}}/></label>
    </div>:<p>仅本课教师和平台管理员可调整计分作业。</p>}
    {impact&&<>
      <div role="status" className="impact">
        <strong>课程满分 {impact.old_max_total} → {impact.new_max_total} 分</strong>
        <p>{label(impact.before.purpose)} {impact.before.max_score} 分 → {label(impact.after.purpose)} {impact.after.max_score} 分 · {impact.after.included?"计入总分":"不计入总分"}</p>
        <p>本题有 {impact.affected_students} 名在籍学生取得了有效正式成绩。历史记录保留原分，不会触发重判。</p>
        {impact.examples.length>0&&<p>单题最高分示例（调整前 → 调整后）<br/>{impact.examples.map(x=>x.before+" → "+x.after).join("　·　")}</p>}
      </div>
      <label>修改原因（{impact.has_submissions?"已有提交，必填":"选填"}）<textarea rows={2} maxLength={500} required={impact.has_submissions} disabled={busy} value={reason} onChange={e=>setReason(e.target.value)}/></label>
    </>}
    {error&&<p role="alert">{error} <button type="button" className="quiet" onClick={refresh}>刷新课程</button></p>}
    {editable&&<button type="submit" disabled={busy||!changed}>{busy?"正在处理…":preview?"确认保存方案":"预览影响"}</button>}
  </form>;
}

export function GradingPlan(props:Props){
  const {detail}=props;
  const tasks:Task[]=[...(detail.choices??[]),...detail.exercises].filter(t=>t.revision&&t.max_score&&t.purpose);
  const [id,setId]=useState(0);
  const task=tasks.find(t=>t.id===id)??tasks[0];
  if(!task)return null;
  return <details className="grading-plan">
    <summary>{props.teacher?"计分方案":"查看计分方案与调整练习满分"}</summary>
    <label>选择习题<select value={task.id} onChange={e=>{if(canLeaveEditor())setId(Number(e.target.value))}}>
      {tasks.map(t=><option key={t.id} value={t.id}>#{t.id} {t.title} · {label(t.purpose)}{t.effective_visible?"":" · 已隐藏"}</option>)}
    </select></label>
    <RuleForm key={task.id+"-"+task.revision+"-"+detail.revision} {...props} task={task}/>
  </details>;
}
