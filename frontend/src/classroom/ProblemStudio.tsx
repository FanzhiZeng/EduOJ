import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api,binary,explain,type Detail,type Language,type Verdict } from "./api";
import {useChecker,CheckerPanel} from "./Checker";
import { Statement } from "./Statement";
import "./studio.css";

import { CaseRow, type Case } from "./Testcases";
import { useLoad } from "./useLoad";

function SavedCases({id}:{id:number}){
  const [revision,retry]=useState(0);
  const {data,error}=useLoad<Case[]>("/exercises/"+id+"/testcases",revision);
  return <details className="saved-cases" open>
    <summary>已保存的测试点</summary>
    {error?<p role="alert">{error} <button className="text-btn" onClick={()=>retry(n=>n+1)}>重新读取</button></p>:
     !data?<p>正在读取…</p>:data.map(c=><CaseRow key={c.id} item={c} edit/>)}
  </details>
}

type Exercise=Detail["exercises"][number];
type Pair=Exercise["samples"][number];
type Saved={id:number;revision:number;template_version:number;testcase_version:number;};
type Props={existing?:Exercise;close:(refresh:boolean)=>void};
const languages:Record<Language,string>={python3:"Python 3",c:"C17",cpp:"C++17"};
const all=Object.keys(languages) as Language[];
const stages=["题面与样例","判题设置","Checker","测试数据","验题"];
const glyphs=["M5 4h14v16H5z M9 9h6 M9 13h6 M9 17h3","M4 7h5m4 0h7M4 17h10m4 0h2M9 4v6h4V4zM14 14v6h4v-6z","M8 6l-6 6 6 6m8-12 6 6-6 6M14 3l-4 18","M5 4h14v6H5zM5 14h14v6H5zM8 7h.2M8 17h.2","M5 12l4 4L19 6"];
function Glyph({n}:{n:number}){
  return <svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={glyphs[n]}/></svg>
}
const blank=():Pair=>({input:"",output:""});
const isEmpty=(p:Pair)=>!p.input&&!p.output;
function Pairs({items,onChange,kind}:{items:Pair[];onChange:(next:Pair[])=>void;kind:"样例"|"测试点"}){
  const max=kind==="样例"?20:256;
  return <div className="pair-editor">
    {items.map((pair,i)=><div key={i} className="pair">
      <div className="studio-line"><b>{kind} {i+1}</b>
        <button type="button" className="text-btn" aria-label={"移除"+kind+(i+1)}
          onClick={()=>onChange(items.filter((_,n)=>n!==i))}>移除</button></div>
      <div className="pair-fields">{(["input","output"] as const).map(field=>
        <label key={field}>{field==="input"?"输入":"预期输出"}
          <textarea rows={3} spellCheck={false} maxLength={kind==="样例"?4000:65536}
            aria-label={kind+(i+1)+(field==="input"?"输入":"输出")}
            placeholder={field==="input"?"输入数据":"程序应输出的内容"} value={pair[field]}
            onChange={e=>onChange(items.map((p,n)=>n===i?{...p,[field]:e.target.value}:p))}/>
        </label>)}</div>
    </div>)}
    <button className="text-btn" disabled={items.length>=max} onClick={()=>onChange([...items,blank()])}>＋ 添加{kind}</button>
  </div>;
}

export function ProblemStudio({existing,close}:Props){
  const dialog=useRef<HTMLDialogElement>(null);
  const [step,go]=useState(0),[preview,showPreview]=useState(false);
  const [title,setTitle]=useState(existing?.title??"");
  const [prompt,setPrompt]=useState(existing?.prompt_md??"");
  const [samples,setSamples]=useState<Pair[]>(existing?.samples?.length?existing.samples:[blank()]);
  const [time,setTime]=useState(existing?.time_limit_ms??1000);
  const [memory,setMemory]=useState(existing?.memory_limit_mb??256);
  const [max,setMax]=useState(existing?.max_score??100);
  const [enabled,setEnabled]=useState<Language[]>(existing?.languages??all);
  const [codes,setCodes]=useState<Partial<Record<Language,string>>>(existing?.starter_codes??{});
  const [lang,setLang]=useState<Language>(enabled[0]);
  const [saved,setSaved]=useState<Saved|undefined>(existing?{id:existing.id,revision:existing.revision!,
    template_version:existing.template_version!,testcase_version:existing.testcase_version!}:undefined);
  const [count,setCount]=useState(existing?.case_count??0);
  const [method,setMethod]=useState<"manual"|"zip">("manual");
  const [cases,setCases]=useState<Pair[]>([blank()]);
  const [file,setFile]=useState<File>();
  const input=useRef<HTMLInputElement>(null);
  const [solution,setSolution]=useState("");
  const [trial,setTrial]=useState<number>();
  const [verdict,setVerdict]=useState<Verdict>();
  const [dirty,setDirty]=useState(false),[changed,setChanged]=useState(false);
  const [busy,setBusy]=useState(false),[error,setError]=useState(""),[notice,setNotice]=useState("");
  const checker=useChecker(existing?.checker_code,edit,()=>{setError('');setNotice('')});
  const hasTests=!!file||cases.some(p=>!isEmpty(p));

  const training=samples.filter(p=>!isEmpty(p));
  const ready=saved&&!dirty&&count>0&&!hasTests;
  const judging=!!trial&&(!verdict||["Judging","Pending"].includes(verdict.status));
  const language=enabled.includes(lang)?lang:enabled[0];
  useLayoutEffect(()=>{
    const el=dialog.current!;
    el.showModal();
    return ()=>el.close();
  },[]);
  useEffect(()=>{
    const warn=(e:BeforeUnloadEvent)=>{if(dirty||hasTests||busy||dialog.current?.querySelector("form[data-edited]")||!!solution&&!trial)e.preventDefault()};
    window.addEventListener("beforeunload",warn);
    return ()=>window.removeEventListener("beforeunload",warn);
  },[dirty,hasTests,busy,solution,trial]);
  useEffect(()=>{
    if(!trial)return;
    const ctrl=new AbortController();
    let timer:ReturnType<typeof setTimeout>;
    async function poll(){
      try{
        const v=await api<Verdict>("/bank/trials/"+trial,"GET",undefined,ctrl.signal);
        if(ctrl.signal.aborted)return;
        setVerdict(v);
        if(["Pending","Judging"].includes(v.status))timer=setTimeout(poll,1400);
      }catch(e){if(!ctrl.signal.aborted){setTrial(undefined);setError(explain(e))}}
    }
    void poll();
    return ()=>{ctrl.abort();clearTimeout(timer)};
  },[trial]);
  function leave(){
    if(busy)return;
    if((dirty||hasTests||!!solution&&!trial||dialog.current?.querySelector("form[data-edited]"))&&!confirm("离开会丢失未保存的修改或未提交的验题代码，确认离开？"))return;
    close(changed||step===3);
  }
  function resetTrial(){setTrial(undefined);setVerdict(undefined)}
  function edit(){setDirty(true);setNotice("");setError("");resetTrial()}
  function navigate(index:number){
    if(index!==step&&dialog.current?.querySelector("form[data-edited]")&&!confirm("有未保存的测试点修改，确认离开？"))return;
    if(step===3)setChanged(true);
    go(index);showPreview(false);setNotice("");setError("");
    dialog.current?.querySelector(".studio-body")?.scrollTo?.(0,0);
  }
  async function action(fn:()=>Promise<void>){
    if(busy)return;
    setBusy(true);setNotice("");setError("");
    try{await fn()}catch(e){setError(explain(e))}finally{setBusy(false)}
  }
  function save(){
    if(checker.busy||!checker.valid){
      navigate(2);setError(checker.busy?"请等待 Checker 编译完成。":"请先编译当前 Checker 或恢复默认。");return
    }
    if(!title.trim()||!prompt.trim()){navigate(0);setError("请填写题目名称和题面。");return}
    if(!Number.isInteger(time)||time<100||time>5000||!Number.isInteger(memory)||memory<32||memory>512||
        !Number.isInteger(max)||max<1||max>100000||!enabled.length){
      navigate(1);setError("请检查判题限制、分值和可用语言。");return
    }
    void action(async()=>{
      const data=await api<Saved>(saved?"/bank/"+saved.id+"/program":"/bank/programs",saved?"PUT":"POST",{
        title:title.trim(),prompt_md:prompt,max_score:max,samples:training,checker_code:checker.code,
        time_limit_ms:time,memory_limit_mb:memory,languages:enabled,starter_codes:codes,
        revision:saved?.revision??0,template_version:saved?.template_version??0
      });
      checker.markSaved();setSaved(data);setChanged(true);setDirty(false);resetTrial();
      setNotice("已保存到题库。"+(count?"":"请在「测试数据」添加测试点。"));
    });
  }
  function upload(){
    if(!saved||dirty)return;
    if(dialog.current?.querySelector("form[data-edited]")){setError("请先保存下方测试点的修改。");return}
    if(method==="manual"&&(!cases.length||cases.some(isEmpty))){setError("请填写或移除空白测试点。");return}
    if(method==="zip"&&(!file||file.size>50*1024*1024)){setError("请选择 50 MiB 以内的 ZIP 测试集。");return}
    if(count&&!confirm("新测试集将替换当前整套数据，公开状态和备注都会重置。已有提交保留旧版本，确认继续？"))return;
    void action(async()=>{
      let body:Blob;
      if(method==="manual"){
        const JSZip=(await import("jszip")).default;
        const zip=new JSZip();
        cases.forEach((c,i)=>{zip.file((i+1)+".in",c.input);zip.file((i+1)+".out",c.output)});
        body=await zip.generateAsync({type:"blob"});
      }else body=file!;
      const r=await binary("/exercises/"+saved.id+"/testcases?version="+saved.testcase_version,
        {method:"POST",headers:{"Content-Type":"application/zip"},body});
      const {data}=await r.json();
      setSaved({...saved,testcase_version:data.version});setCount(data.count);setChanged(true);
      setCases([blank()]);setFile(undefined);if(input.current)input.current.value="";
      resetTrial();setNotice("已保存 "+data.count+" 个测试点，均为隐藏且备注为空。");
    });
  }
  function run(){
    if(!ready||!solution.trim())return;
    void action(async()=>{
      resetTrial();
      const {submission_id}=await api<{submission_id:number}>("/bank/"+saved.id+"/trials","POST",
        {language,source_code:solution,template_version:saved.template_version,testcase_version:saved.testcase_version,revision:saved.revision});
      setTrial(submission_id);
    });
  }
  const next=step<stages.length-1;
  return createPortal(<dialog className="problem-studio" ref={dialog} aria-labelledby="studio-heading"
    onCancel={e=>{e.preventDefault();leave()}}>
    <div className="studio-wrap">
      <div className="studio-head">
        <button className="go-back" onClick={leave} disabled={busy} aria-label="返回题库">←</button>
        <div className="studio-identity"><small>题库 / 编程题</small><h1 id="studio-heading">出题工作台</h1></div>
        <span className={"save-status"+(dirty||hasTests?" unsaved":"")}>{dirty||hasTests?"有未保存内容":saved?"已保存":"新建编程题"}</span>
        <button className="save" onClick={save} disabled={busy||checker.busy||!!saved&&!dirty}>{busy?"处理中…":saved?"保存修改":"保存草稿"}</button>
      </div>
      <nav className="studio-nav" aria-label="出题步骤">{stages.map((name,i)=>
        <button key={name} ref={el=>{if(step===i)el?.scrollIntoView?.({inline:"nearest",block:"nearest"})}} aria-pressed={step===i} onClick={()=>navigate(i)} disabled={busy}><Glyph n={i}/>{name}</button>)}</nav>
      <div className="studio-body" key={step}>
        {step===2?<CheckerPanel model={checker} locked={busy}/>:<div className="studio-grid">
          <div className="preview-toggle">
            <button aria-pressed={!preview} onClick={()=>showPreview(false)}>编辑</button>
            <button aria-pressed={preview} onClick={()=>showPreview(true)}>学生预览</button>
          </div>
          <fieldset className={"studio-form"+(preview?" mobile-hide":"")} disabled={busy}>
            {step===0&&<>
              <h2>编写题面</h2>
              <label>题目名称<input value={title} maxLength={160} placeholder="例如：两数之和" onChange={e=>{edit();setTitle(e.target.value)}}/></label>
              <div className="studio-line"><label htmlFor="prompt-md">题目描述</label>
                <button className="text-btn" onClick={()=>{
                  if(!prompt||confirm("用题面结构替换当前描述？")){
                    edit();setPrompt("## 题目描述\n\n\n## 输入格式\n\n\n## 输出格式\n\n\n## 数据范围与提示\n\n")
                  }
                }}>插入题面结构</button>
              </div>
              <textarea id="prompt-md" spellCheck={false} rows={9} value={prompt} maxLength={32000}
                placeholder={"说明需要解决的问题，再描述输入格式、输出格式和数据范围。\n\n支持 Markdown 和数学公式，例如 $a+b$。"}
                onChange={e=>{edit();setPrompt(e.target.value)}}/>
              <div className="studio-line"><h2>题面样例</h2><span className="studio-caption">仅作示例，不参与判题</span></div>
              <Pairs kind="样例" items={samples} onChange={v=>{edit();setSamples(v)}}/>
            </>}
            {step===1&&<>
              <h2>运行限制</h2>
              <div className="limits">
                <label>时间（ms）<input type="number" value={time||""} min={100} max={5000}
                  onChange={e=>{edit();setTime(Number(e.target.value))}}/><small>100 – 5000</small></label>
                <label>内存（MiB）<input type="number" value={memory||""} min={32} max={512}
                  onChange={e=>{edit();setMemory(Number(e.target.value))}}/><small>32 – 512</small></label>
                <label>满分<input type="number" value={max||""} min={1} max={100000}
                  onChange={e=>{edit();setMax(Number(e.target.value))}}/><small>1 – 100000</small></label>
              </div>
              <h2>允许提交的语言</h2>
              <div className="language-set">{all.map(k=><label key={k}>
                <input type="checkbox" checked={enabled.includes(k)} disabled={enabled.length===1&&enabled.includes(k)}
                  onChange={e=>{edit();setEnabled(e.target.checked?[...enabled,k]:enabled.filter(l=>l!==k))}}/>{languages[k]}
              </label>)}</div>
              <div className="studio-line"><h2>起始代码</h2><select aria-label="选择模板语言" value={language}
                onChange={e=>{setLang(e.target.value as Language);resetTrial()}}>{enabled.map(l=><option key={l} value={l}>{languages[l]}</option>)}</select></div>
              <p>学生会看到这里的代码。请把完整解法放到「验题」。</p>
              <textarea className="source-box" aria-label="学生起始代码" rows={10} spellCheck={false}
                placeholder="可选，填写后会成为学生的初始代码" value={codes[language]??""}
                onChange={e=>{edit();setCodes({...codes,[language]:e.target.value})}}/>
            </>}
            {step===3&&<>
              <div className="studio-line"><h2>判题数据</h2><span className="studio-caption">已保存 {count} 个测试点</span></div>
              <p>测试点默认隐藏、备注为空。公开后只在测试点列表提供预览和下载。</p>
              <div className="data-method">{(["manual","zip"] as const).map(m=>
                <button key={m} aria-pressed={method===m} onClick={()=>{
                  if(m===method)return;
                  if(hasTests&&!confirm("切换会清空本次尚未保存的测试数据，确定继续？"))return;
                  setCases([blank()]);setFile(undefined);setMethod(m);setNotice("");setError("");
                }}>{m==="manual"?"手动录入":"上传 ZIP"}</button>)}</div>
              {method==="manual"?<Pairs kind="测试点" items={cases} onChange={v=>{setCases(v);setNotice("");setError("")}}/>:
                <label className="zip-field">选择测试集 ZIP
                  <input ref={input} type="file" accept=".zip" onChange={e=>{setFile(e.target.files?.[0]);setNotice("");setError("")}}/>
                  {file&&<span>已选择 {file.name}</span>}<small>最多 50 MiB。将 1.in、1.out、2.in、2.out 等连续配对的文件放在根目录。</small>
                </label>}
              {count>0&&<p>保存新测试集会替换整套数据。仅修改公开状态或备注，请展开下方的已保存测试点。</p>}
              <button className="save" disabled={!hasTests||!saved||dirty} onClick={upload}>保存测试集</button>
              {(!saved||dirty)&&<p>请先保存题面与判题设置，再保存测试集。</p>}
              {saved&&count>0&&<SavedCases key={saved.testcase_version} id={saved.id}/>}
            </>}
            {step===4&&<>
              <h2>验题检查</h2>
              <ul className="checks">
                <li><span>题面与判题设置</span><strong>{!saved||dirty?"待保存":"已保存"}</strong></li>
                <li><span>Checker</span><strong>{checker.valid?(checker.standard?"默认文本比对":"自定义"):"待编译"}</strong></li>
                <li><span>测试数据</span><strong>{hasTests?"待保存":count?count+" 个测试点":"尚未添加"}</strong></li>
                <li><span>题面样例</span><strong>{training.length?training.length+" 组":"未设置（可选）"}</strong></li>
              </ul>
              <div className="studio-line"><h2>参考解试答</h2><select aria-label="验题语言" value={language} onChange={e=>{
                if(solution&&!confirm("切换语言会清空当前试答代码，确认切换？"))return;
                setLang(e.target.value as Language);setSolution("");resetTrial();
              }}>{enabled.map(l=><option key={l} value={l}>{languages[l]}</option>)}</select></div>
              <p>用已保存的测试集实际判题。代码只用于本题的独立验题记录，不会作为模板发给学生。</p>
              <textarea aria-label="参考解" className="source-box" value={solution} rows={8} spellCheck={false}
                onChange={e=>{setSolution(e.target.value);resetTrial()}} placeholder="粘贴参考解，验证判题结果"/>
              <button className="line-btn" onClick={run} disabled={!ready||judging||!solution.trim()}>{judging?"正在判题…":"运行试答"}</button>
              {trial&&<div role="status" className="trial-result">试答 #{trial} · {verdict?.status??"已提交"}
                {verdict?.score!=null&&" · "+verdict.score+" / "+max}
                {verdict?.compile_output&&<pre>{verdict.compile_output}</pre>}
                {verdict?.cases?.length? <p>{verdict.cases.filter(c=>c.status==="AC").length} / {verdict.cases.length} 个测试点通过</p>:null}
                {verdict?.cases?.filter(c=>c.status!=="AC").slice(0,10).map(c=><p key={c.case_no}>测试点 {c.case_no} · {c.status} · {c.time_ms} ms</p>)}
              </div>}
              <p>保存测试数据后，教师和助教可在课时中引用原题。后续修改不会自动更新已有课程。</p>
            </>}
          </fieldset>
          <aside className={"student-proof"+(preview?"":" mobile-hide")}>
            <div className="proof-bar"><span><svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8"><path d="M2 12Q12 -3 22 12Q12 27 2 12Z"/><circle cx="12" cy="12" r="3"/></svg>学生预览</span><span>实时渲染</span></div>
            <div className="proof-body">
              <h2>{title.trim()||"未命名编程题"}</h2>
              <div className="proof-meta">{time} ms　{memory} MiB　{max} 分</div>
              {prompt.trim()?<Statement text={prompt} samples={training}/>:<div className="empty-proof">
                <svg width="46" height="46" viewBox="0 0 48 48" fill="none" stroke="currentColor" strokeWidth="2"><rect x="5" y="7" width="38" height="34" rx="6"/><path d="M5 16h38M11 12h2m3 0h2m-1 11-5 5 5 5m14-10 5 5-5 5M26 21l-4 14"/></svg>
                <strong>在这里查看题面效果</strong>
                <p>标题、公式和样例会随编辑实时更新。</p>
              </div>}
            </div>
          </aside>
        </div>}
      </div>
      <div className="studio-footer">
        <div aria-live="polite">{error?<span role="alert">{error}</span>:notice|| (saved?"题目 #"+saved.id+" · "+(existing?.purpose==="graded"?"计分作业":"练习"):"仅自己可见，授权后可被引用")}</div>
        <div className="step-actions">
          {step>0&&<button className="text-btn" onClick={()=>navigate(step-1)} disabled={busy}>上一步</button>}
          {next?<button className="line-btn" disabled={busy} onClick={()=>navigate(step+1)}>下一步 →</button>:
            <button className="save" disabled={busy||judging||!ready} onClick={leave}>完成出题</button>}
        </div>
      </div>
    </div>
  </dialog>,document.body);
}
