import {lazy,Suspense,useEffect,useLayoutEffect,useRef,useState,type ReactNode} from "react";
import {createPortal} from "react-dom";
import {api,ApiError,explain,type Choice,type Detail} from "./api";
import {Pages} from "./Pages";
import {useLoad} from "./useLoad";
import {Statement} from "./Statement";
import "./studio.css";
import "./bank.css";

const ProblemStudio=lazy(()=>import("./ProblemStudio").then(m=>({default:m.ProblemStudio})));
type Kind="programming"|"single_choice"|"multiple_choice";
const types:Record<Kind,string>={programming:"编程题",single_choice:"单选题",multiple_choice:"多选题"};
const icons:Record<Kind,string>={programming:"M8 6l-6 6 6 6m8-12 6 6-6 6M14 3l-4 18",single_choice:"M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0",multiple_choice:"M3 3h18v18H3zM7 12l3 3 7-7"};
type Row={id:number;type:Kind;title:string;mine:boolean;owner:string;bank_revision:number;max_score:number;ready:boolean};
type Item=Row & {prompt_md:string;options?:string[];correct?:number[];explanation_md?:string;partial_credit?:boolean;
  grants?:string[];samples?:{input:string;output:string}[];revision:number;case_count?:number};
type Page={total:number;page:number;items:Row[]};
type Binding={course:number;lesson:number;courseRevision:number};
const kinds=Object.keys(types) as Kind[];

function Icon({kind}:{kind:Kind}){
 return <span aria-hidden="true" className={"kind-icon "+kind}><svg viewBox="0 0 24 24" fill="none" stroke="currentColor"
   strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d={icons[kind]}/></svg></span>
}

function Modal({children,title,close,wide=false}:{children:ReactNode;title:string;close:()=>void;wide?:boolean}){
 const ref=useRef<HTMLDialogElement>(null);
 useLayoutEffect(()=>{const el=ref.current!;el.showModal();return ()=>el.close()},[]);
 return createPortal(<dialog aria-label={title} ref={ref} onSubmit={e=>e.stopPropagation()} className={"bank-modal"+(wide?" bank-wide":"")}
   onCancel={e=>{e.preventDefault();close()}}>
   <div className="bank-line"><h2>{title}</h2><button className="dismiss" aria-label="关闭" onClick={close}>×</button></div>
   {children}
 </dialog>,document.body)
}

function ChoiceStudio({kind,item,done}:{kind:Choice["type"];item?:Item;done:(saved:boolean)=>void}){
 const [title,setTitle]=useState(item?.title??"");
 const [prompt,setPrompt]=useState(item?.prompt_md??"");
 const [options,setOptions]=useState(item?.options??["","","",""]);
 const [correct,setCorrect]=useState<number[]>(item?.correct??[]);
 const [partial,setPartial]=useState(!!item?.partial_credit);
 const [solution,setSolution]=useState(item?.explanation_md??"");
 const [max,setMax]=useState(item?.max_score??10);
 const [dirty,setDirty]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const multiple=kind==="multiple_choice";
 function leave(){if(!busy&&(!dirty||confirm("确定放弃未保存的修改？")))done(false)}
 useEffect(()=>{function warn(e:BeforeUnloadEvent){if(dirty)e.preventDefault()}
  window.addEventListener("beforeunload",warn);return()=>window.removeEventListener("beforeunload",warn)},[dirty]);
 async function save(){
   if(!title.trim()||!prompt.trim()||options.some(o=>!o.trim())){setError("请填写题目和所有选项，或移除多余的选项。");return}
   if(correct.length<(multiple?2:1)){setError(multiple?"请至少选择两个正确选项。":"请选择正确答案。");return}
   setBusy(true);setError("");
   try{
     await api(item?"/bank/"+item.id+"/choice":"/bank/choices",item?"PUT":"POST",{
       type:kind,title,prompt_md:prompt,max_score:max,options,correct,partial_credit:multiple&&partial,
       explanation_md:solution,revision:item?.revision??0});
     done(true);
   }catch(e){setError(explain(e))}finally{setBusy(false)}
 }
 return <Modal wide title={(item?"编辑":"新建")+types[kind]} close={leave}>
   <form onSubmit={e=>{e.preventDefault();void save()}} onChange={()=>setDirty(true)}>
     <fieldset disabled={busy}>
       <div className="choice-basics">
         <label>题目名称<input value={title} required maxLength={160} onChange={e=>setTitle(e.target.value)}/></label>
         <label>满分<input type="number" min={1} max={100000} required value={max||""} onChange={e=>setMax(Number(e.target.value))}/></label>
       </div>
       <label>题干（Markdown）<textarea value={prompt} onChange={e=>setPrompt(e.target.value)} rows={4} required/></label>
       <div className="bank-line"><strong>选项</strong><small>勾选左侧的正确答案</small></div>
       {options.map((value,i)=>{
         const key=String.fromCharCode(65+i);
         return <div key={i} className={"option-line"+(correct.includes(i)?" right":"")}>
           <input type={multiple?"checkbox":"radio"} name="answer" checked={correct.includes(i)} aria-label={key+" 为正确答案"}
             onChange={()=>setCorrect(!multiple?[i]:correct.includes(i)?correct.filter(n=>n!==i):[...correct,i].sort((a,b)=>a-b))}/>
           <b>{key}</b>
           <input required value={value} aria-label={"选项 "+key} placeholder={"填写选项 "+key} onChange={e=>setOptions(options.map((v,n)=>n===i?e.target.value:v))}/>
           <button type="button" className="dismiss" disabled={options.length<=2} aria-label={"移除选项 "+key} onClick={()=>{
            setDirty(true);setOptions(options.filter((_,n)=>n!==i));setCorrect(correct.filter(n=>n!==i).map(n=>n>i?n-1:n))
           }}>×</button>
         </div>
       })}
       <button type="button" className="as-link" disabled={options.length>=26} onClick={()=>{setDirty(true);setOptions([...options,""])}}>＋ 添加选项</button>
       {multiple&&<label className="partial"><input type="checkbox" checked={partial} onChange={e=>setPartial(e.target.checked)}/>漏选得一半分数，错选不得分</label>}
       <label>作答后显示的解析<textarea value={solution} onChange={e=>setSolution(e.target.value)} rows={3}/></label>
       <details><summary>预览题干与选项</summary><Statement text={prompt} samples={[]}/>
         {options.map((o,i)=><div key={i}>{String.fromCharCode(65+i)}. {o}</div>)}
       </details>
       {error&&<p role="alert">{error}</p>}
       <div className="bank-line"><small>{item?"不会自动更新课程中的旧版本":"新题仅自己可见"}</small>
         <button className="save" disabled={busy}>{busy?"保存中…":"保存到题库"}</button></div>
     </fieldset>
   </form>
 </Modal>
}

function Share({item,done}:{item:Item;done:()=>void}){
 const [name,setName]=useState(""),[people,setPeople]=useState(item.grants??[]);
 const [busy,setBusy]=useState(false),[error,setError]=useState("");
 async function change(username:string,allow:boolean){
   setBusy(true);setError("");
   try{
    await api("/bank/"+item.id+"/grants","POST",{username,allow});
    setPeople(allow?[...new Set([...people,username])]:people.filter(p=>p!==username));setName("");
   }catch(e){setError(explain(e))}finally{setBusy(false)}
 }
 return <Modal title="授权引用" close={()=>{if(!busy)done()}}>
   <h3>{item.title}</h3>
   <p>对方可以预览原题。拥有课程管理权限时，可以引用到课时，课程教职人员能查看答案和判题数据。撤销只阻止今后的使用，不影响已引用版本。</p>
   <form className="share-form" onSubmit={e=>{e.preventDefault();void change(name.trim().toLowerCase(),true)}}>
     <input aria-label="授权用户名" placeholder="对方的登录用户名" value={name} onChange={e=>setName(e.target.value)}/>
     <button className="save" disabled={busy||!name.trim()}>授权</button>
   </form>
   {error&&<p role="alert">{error}</p>}
   {people.length===0?<p>尚未授权给其他人。</p>:people.map(p=><div className="bank-line grant" key={p}>
    <b>{p}</b><button className="as-link" disabled={busy} onClick={()=>void change(p,false)}>撤销</button></div>)}
 </Modal>
}

async function bind(where:Binding,source_id:number,bank_revision:number,exercise_id=0){
 return api("/courses/"+where.course+"/bank-items","POST",{
    lesson_id:where.lesson,course_revision:where.courseRevision,source_id,bank_revision,exercise_id
 });
}

export function ReferenceActions({where,item,refresh}:{where:Binding;item:{id:number;source_id?:number;source_revision?:number};refresh:()=>void}){
 const [busy,setBusy]=useState(false),[message,setMessage]=useState("");
 async function update(){
  setBusy(true);setMessage("");
  try{
   const source=await api<Item>("/bank/"+item.source_id);
   if(source.bank_revision===item.source_revision){setMessage("已是最新版本。");return}
   if(!confirm("更新至「"+source.title+"」v"+source.bank_revision+"？题面和判题设置会切换，测试点公开状态与备注按新版本加载。历史分数保留，不会自动重判。"))return;
   await bind(where,source.id,source.bank_revision,item.id);refresh();
  }catch(e){setMessage(e instanceof ApiError && [403,404].includes(e.status)?"无法访问原题，当前课程版本不受影响。":explain(e))}finally{setBusy(false)}
 }
 return <div className="ref-tools"><small>题库 #{item.source_id} · v{item.source_revision}</small>
   <button className="quiet" type="button" disabled={busy} onClick={update}>检查更新</button>
   {message&&<small role="status">{message}</small>}</div>
}

type Mode="edit"|"share"|"preview";
type Selection={kind:Kind;item?:Item;mode:Mode};

function Library({where,done,destination}:{where?:Binding;destination?:string;done:()=>void}){
 const [page,setPage]=useState(1),[query,setQuery]=useState(""),[q,search]=useState("");
 const [kind,setKind]=useState(""),[scope,setScope]=useState("");
 const [rev,refresh]=useState(0);
 const [busy,setBusy]=useState(false),[error,setError]=useState(""),[notice,setNotice]=useState("");
 const [create,setCreate]=useState(false);
 const [selected,select]=useState<Selection>();
 const params=new URLSearchParams({q,type:kind,scope,page:String(page)});
 const result=useLoad<Page>("/bank?"+params,rev);
 function reload(){setPage(1);refresh(n=>n+1)}
 function finish(changed:boolean){
   select(undefined);
   if(changed){setNotice("题库已更新。已有课程继续使用原版本。");setQuery("");search("");setScope("");setKind("");reload()}
 }
 async function inspect(row:Row,mode:Mode){
   setError("");setNotice("");setBusy(true);
   try{
     const item=await api<Item>("/bank/"+row.id);
     select({kind:item.type,mode,item});
   }catch(e){setError(explain(e))}finally{setBusy(false)}
 }
 async function add(row:Row|Item){
   if(!where||busy||!row.ready)return;
   if(!confirm("将「"+row.title+"」v"+row.bank_revision+" 引用到"+(destination??"当前课时")+"？默认隐藏，作为练习，不计入总分。"))return;
   setBusy(true);setError("");
   try{await bind(where,row.id,row.bank_revision);done()}
   catch(e){setError(explain(e));select(undefined);reload()}finally{setBusy(false)}
 }
 const item=selected?.item;
 return <>
   {!where&&<div className="bank-line library-heading">
    <h1>题库</h1><button className="save" onClick={()=>setCreate(true)}>＋ 新建题目</button>
   </div>}
   <div className="bank-filter">
    <div className="bank-switch">{[["","全部"],["mine","我的题目"],["shared","授权给我"]].map(([key,name])=>
      <button key={key} aria-pressed={scope===key} onClick={()=>{setScope(key);search(query.trim());setPage(1)}}>{name}</button>)}</div>
    <form role="search" onSubmit={e=>{e.preventDefault();search(query.trim());setPage(1);refresh(n=>n+1)}}>
      <select aria-label="题型筛选" value={kind} onChange={e=>{setKind(e.target.value);search(query.trim());setPage(1)}}>
        <option value="">全部题型</option>{kinds.map(k=><option key={k} value={k}>{types[k]}</option>)}
      </select>
      <input type="search" aria-label="搜索题库" placeholder="题名、编号或作者" value={query} onChange={e=>setQuery(e.target.value)}/>
      <button>搜索</button>
    </form>
   </div>
   {notice&&<p role="status">{notice}</p>}
   {error&&<p role="alert">{error}</p>}
   {result.error?<p role="alert">{result.error} <button onClick={reload}>重试</button></p>:
    !result.data?<p role="status">正在读取题库…</p>:
    !result.data.total?<div className="bank-empty">
      <Icon kind="programming"/>
      <h2>{q||kind||scope?"找不到符合条件的题目":"题库中还没有题目"}</h2>
      {q||kind||scope?<button onClick={()=>{setQuery("");search("");setScope("");setKind("");reload()}}>清除筛选</button>:
       <p>{where?"点击顶部的题库创建题目，或请出题人按用户名授权。":"先创建一道题，或让其他作者向你授权。"}</p>}
    </div>:<>
    <div className="library-list">
      {result.data.items.map(row=><article key={row.id}>
       <Icon kind={row.type}/>
       <div className="item-name">
        <button disabled={busy} onClick={()=>inspect(row,"preview")}>{row.title}</button>
        <small>#{row.id}　{types[row.type]}　v{row.bank_revision}　{row.mine?"我创建的":row.owner}</small>
       </div>
       <div className="bank-actions">
         {!row.ready&&<span>待补测试数据</span>}
         {where?<button className="save" disabled={busy||!row.ready} onClick={()=>add(row)}>引用到课时</button>:
          row.mine?<><button disabled={busy} onClick={()=>inspect(row,"share")}>授权</button>
            <button disabled={busy} onClick={()=>inspect(row,"edit")}>编辑</button></>:<button disabled={busy} onClick={()=>inspect(row,"preview")}>查看</button>}
       </div>
      </article>)}
    </div>
    <div className="bank-line library-footer"><small>共 {result.data.total} 题</small>
     <Pages page={result.data.page} total={result.data.total} size={20} go={setPage}/></div>
   </>}
   {create&&<Modal title="选择题型" close={()=>setCreate(false)}>
     <div className="kind-list">{kinds.map(k=><button key={k} onClick={()=>{setCreate(false);setNotice("");select({kind:k,mode:"edit"})}}>
       <Icon kind={k}/><span><strong>{types[k]}</strong><small>{k==="programming"?"编写题面、准备测试数据、运行参考解":k==="single_choice"?"设置一个正确答案和解析":"设置多个正确答案和部分得分"}</small></span>
       <span aria-hidden="true">→</span></button>)}</div>
   </Modal>}
   {selected?.mode==="edit"&&(selected.kind==="programming"?
     <Suspense fallback={<p role="status">正在加载出题工作台…</p>}>
       <ProblemStudio existing={item as Detail["exercises"][number]|undefined} close={finish}/>
     </Suspense>:<ChoiceStudio kind={selected.kind} item={item} done={finish}/>)}
   {selected?.mode==="share"&&item&&<Share item={item} done={()=>select(undefined)}/>}
   {selected?.mode==="preview"&&item&&<Modal wide title={item.title} close={()=>select(undefined)}>
     <p>{types[item.type]}　{item.max_score} 分　作者 {item.owner}　v{item.bank_revision}</p>
     <Statement text={item.prompt_md} samples={item.samples??[]}/>
     {item.options?.map((o,i)=><p key={i}>{String.fromCharCode(65+i)}. {o}</p>)}
     {item.mine&&item.correct&&<p>正确答案　{item.correct.map(n=>String.fromCharCode(65+n)).join("、")}</p>}
     {where&&<button className="save" disabled={busy||!item.ready} onClick={()=>add(item)}>{item.ready?"引用到课时":"待补测试数据"}</button>}
   </Modal>}
 </>;
}

export function Bank({back}:{back:()=>void}){
 return <main className="bank-page">
   <button className="as-link" onClick={back}>← 返回课程</button>
   <Library done={back}/>
 </main>
}

export function BankPicker({where,title,done,courseTitle}:{where:Binding;title:string;courseTitle?:string;done:()=>void}){
 const [open,setOpen]=useState(false);
 return <><button type="button" className="quiet bank-picker" onClick={()=>setOpen(true)}>＋ 从题库添加</button>
  {open&&<Modal wide title={"添加到「"+title+"」"} close={()=>setOpen(false)}>
    <Library where={where} destination={(courseTitle?courseTitle+" / ":"")+title} done={()=>{setOpen(false);done()}}/>
  </Modal>}
 </>;
}
