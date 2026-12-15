import { useState, type FormEvent } from "react";
import { ReferenceActions } from "./Bank";
import Markdown from "react-markdown";
import remarkMath from "remark-math";
import rehypeKatex from "rehype-katex";
import "katex/dist/katex.min.css";
import { api, explain, type Choice, type ChoiceAttempt } from "./api";

const letter=(n:number)=>String.fromCharCode(65+n);
const labels={correct:"正确",partial:"部分正确",incorrect:"错误"};
function Prose({text}:{text:string}){
  return <Markdown skipHtml remarkPlugins={[remarkMath]} rehypePlugins={[rehypeKatex]}>{text}</Markdown>;
}
function updateKeys(keys:number[],index:number,multiple:boolean){
  if(!multiple)return [index];
  return keys.includes(index)?keys.filter(n=>n!==index):[...keys,index];
}

type ChoiceEditorProps = {
  course:number;
  courseRevision?:number;
  lesson:number;
  initial?:Choice;
  onSave:()=>void;
};

export function ChoiceEditor(props:ChoiceEditorProps){
  const [open,setOpen]=useState(false);
  if(!open)return <button className="quiet" onClick={()=>setOpen(true)}>{props.initial?"编辑选择题":"新增选择题"}</button>;
  return <ChoiceForm {...props} close={()=>setOpen(false)}/>;
}

function ChoiceForm({course,courseRevision,lesson,initial,onSave,close}:ChoiceEditorProps & {close:()=>void}){
  const [kind,setKind]=useState<Choice["type"]>(initial?.type??"single_choice");
  const [title,setTitle]=useState(initial?.title??"");
  const [prompt,setPrompt]=useState(initial?.prompt_md??"");
  const [options,setOptions]=useState(initial?.options??["",""]);
  const [correct,setCorrect]=useState<number[]>(initial?.correct??[]);
  const [partial,setPartial]=useState(initial?.partial_credit??false);
  const [max,setMax]=useState(initial?.max_score??10);
  const [solution,setSolution]=useState(initial?.explanation_md??"");
  const [published,setPublished]=useState(initial?.is_visible??false);
  const [error,setError]=useState(""),[busy,setBusy]=useState(false);
  const multiple=kind==="multiple_choice";
  async function save(e:FormEvent){
    e.preventDefault();setError("");
    if(correct.length<(multiple?2:1)){setError(multiple?"请至少设置两个正确选项":"请设置正确选项");return}
    setBusy(true);
    try{
      await api(initial?"/exercises/"+initial.id:"/courses/"+course+"/exercises",initial?"PUT":"POST",{
        type:kind,title,prompt_md:prompt,options,correct,explanation_md:solution,partial_credit:multiple&&partial,
        max_score:max,lesson_id:lesson,is_visible:published,course_revision:courseRevision,revision:initial?.revision??0
      });
      close();onSave();
    }catch(err){setError(explain(err))}finally{setBusy(false)}
  }
  return <form className="panel" aria-label="选择题编辑" onSubmit={save}>
    <label>题型<select value={kind} onChange={e=>{setKind(e.target.value as Choice["type"]);setCorrect([])}}>
      <option value="single_choice">单选题</option><option value="multiple_choice">多选题</option></select></label>
    <label>题目名称<input required maxLength={160} value={title} onChange={e=>setTitle(e.target.value)}/></label>
    <label>题干（Markdown）<textarea required value={prompt} onChange={e=>setPrompt(e.target.value)}/></label>
    <fieldset><legend>选项与正确答案</legend>{options.map((opt,i)=><div key={i}>
      <label>选项 {letter(i)}<input required value={opt} onChange={e=>setOptions(options.map((old,j)=>i===j?e.target.value:old))}/></label>
      <label><input type={multiple?"checkbox":"radio"} name="correct" checked={correct.includes(i)} onChange={()=>setCorrect(updateKeys(correct,i,multiple))}/> {letter(i)} 为正确答案</label>
    </div>)}
    <button type="button" disabled={options.length>=26} onClick={()=>setOptions([...options,""])}>添加选项</button>
    <button type="button" disabled={options.length<=2} onClick={()=>{setCorrect(correct.filter(n=>n<options.length-1));setOptions(options.slice(0,-1))}}>移除末项</button></fieldset>
    <label>满分<input disabled={initial?.purpose==="graded"} required type="number" min={1} max={100000} value={max} onChange={e=>setMax(Number(e.target.value))}/></label>
    {initial&&<small>已有提交的题目，请到「成绩簿」预览并修改满分。</small>}
    {multiple && <label><input type="checkbox" checked={partial} onChange={e=>setPartial(e.target.checked)}/> 漏选得半分，错选得零分</label>}
    <label>提交后显示的解析（Markdown）<textarea value={solution} onChange={e=>setSolution(e.target.value)}/></label>
    <label><input type="checkbox" checked={published} onChange={e=>setPublished(e.target.checked)}/> 习题可见</label>
    {error && <p role="alert">{error}</p>}<button disabled={busy}>保存选择题</button>
    <button type="button" className="quiet" disabled={busy} onClick={close}>关闭编辑</button>
  </form>;
}

function Feedback({result}:{result:ChoiceAttempt}){
  return <div className="verdict"><strong>{labels[result.status]} · {result.score} / {result.max_score} 分</strong>
    <p>本次选择　{result.answer.map(n=>letter(n)+" · "+result.options[n]).join("，")}</p>
    {result.explanation_md && <><strong>题目解析</strong><Prose text={result.explanation_md}/></>}
  </div>;
}
export function ChoiceProblem({item,course,courseRevision,edit,answerable,refresh,preview=false,draft,onSelect}:{
  draft?:number[];onSelect?:(next:number[])=>void;preview?:boolean;courseRevision?:number;item:Choice;course:number;edit:boolean;answerable:boolean;refresh:()=>void}){
  const [local,setLocal]=useState<number[]>([]);
  const selected = draft ?? local;
  const setSelected = onSelect ?? setLocal;
  const [result,setResult]=useState<ChoiceAttempt>();
  const [history,setHistory]=useState<ChoiceAttempt[]>();
  const [more,setMore]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState("");
  const multiple=item.type==="multiple_choice";
  async function submit(e:FormEvent){
    e.preventDefault();if(!answerable||busy)return;
    setBusy(true);setError("");
    try{
      const next=await api<ChoiceAttempt>("/exercises/"+item.id+"/submissions","POST",{answer:selected,revision:item.revision});
      setResult(next);setHistory(undefined);
    }catch(err){setError(explain(err))}finally{setBusy(false)}
  }
  async function records(before?:number){
    setBusy(true);setError("");
    try{
      const page=await api<ChoiceAttempt[]>("/exercises/"+item.id+"/choice-attempts"+(before?"?before="+before:""));
      setHistory(before?[...(history??[]),...page]:page);setMore(page.length===20);
    }catch(err){setError(explain(err))}finally{setBusy(false)}
  }
  return <article className="problem"><h3>{item.title}</h3><p className="meta">{item.purpose==="graded"?"计分作业":"练习"} · {multiple?"多选题":"单选题"} · {item.max_score} 分{multiple && (item.partial_credit?" · 漏选得半分，错选零分":" · 全对得分")}</p>
    {edit&&<small>{!item.is_visible?"本题已隐藏":!item.effective_visible?"上级已隐藏":"本题可见"} · 教职试答不计入成绩</small>}
    <Prose text={item.prompt_md}/>{edit&&item.source_id&&<>
      <ReferenceActions item={item} where={{course,lesson:item.lesson_id,courseRevision:courseRevision!}} refresh={refresh}/>
      <button className="quiet" disabled={busy} onClick={async()=>{
        setBusy(true);setError("");
        if(item.purpose==="graded"&&!confirm(item.is_visible?"隐藏后此作业将暂不计入总分，确认继续？":"若上级可见，将按已有最高有效分恢复计分。继续？")){setBusy(false);return}
        try{await api("/exercises/"+item.id+"/visibility","PATCH",{is_visible:!item.is_visible,course_revision:courseRevision});refresh()}
        catch(e){setError(explain(e))}finally{setBusy(false)}
      }}>{item.is_visible?"隐藏选择题":"显示选择题"}</button>
    </>}{edit && !item.source_id && <ChoiceEditor courseRevision={courseRevision} course={course} lesson={item.lesson_id} initial={item} onSave={refresh}/>}
    <form className="choice-answer" onSubmit={submit}><fieldset disabled={busy||!answerable}><legend>选择答案</legend>
      {item.options.map((opt,i)=><label key={i}><input name={"answer-"+item.id} type={multiple?"checkbox":"radio"} checked={selected.includes(i)} onChange={()=>setSelected(updateKeys(selected,i,multiple))}/><span>{letter(i)} · {opt}</span></label>)}
      {answerable && <button disabled={!selected.length}>{edit?"试答":"提交答案"}</button>}</fieldset></form>
    {error && <p role="alert">{error}</p>}{result && <section aria-live="polite"><Feedback result={result}/></section>}
    {!preview&&<button className="quiet" disabled={busy} onClick={()=>history?setHistory(undefined):void records()}>{history?"收起作答记录":"我的作答记录"}</button>}
    {history && <section>{!history.length && <p>尚无作答记录。</p>}{history.map(a=><details key={a.id}><summary>#{a.id} · {a.revision&&<>第 {a.revision} 版 · </>}{a.score} 分</summary>{a.options?<><Prose text={a.prompt_md}/><Feedback result={a}/></>:<p>题目暂不可见。</p>}</details>)}
      {more && <button disabled={busy} onClick={()=>void records(history.at(-1)?.id)}>更早的记录</button>}</section>}
  </article>;
}
