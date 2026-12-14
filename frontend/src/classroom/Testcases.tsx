import { useEffect, useState, type FormEvent } from "react";
import { api, binary, explain } from "./api";

export type Case = {id:number; case_no:number; is_public:boolean; note?:string; input_bytes:number; output_bytes:number};
type Part = {text:string; bytes:number; truncated:boolean};
type Preview = {input:Part; output:Part};

export function CaseRow({item,edit}:{item:Case;edit:boolean}) {
  const [isPublic,setPublic]=useState(item.is_public);
  const [note,setNote]=useState(item.note ?? "");
  const [preview,setPreview]=useState<Preview>();
  const [busy,setBusy]=useState(false);
  const [message,setMessage]=useState("");
  const [error,setError]=useState("");
  const base="/testcases/"+item.id;

  async function action(run:()=>Promise<void>) {
    setBusy(true);setMessage("");setError("");
    try {await run()} catch(e) {setPreview(undefined);setError(explain(e))}
    finally {setBusy(false)}
  }
  async function download(part:"in"|"out") {
    const response=await binary(base+"/download?part="+part);
    const url=URL.createObjectURL(await response.blob());
    const a=document.createElement("a");
    a.href=url;a.download="case_"+item.case_no+"."+part;a.click();
    setTimeout(()=>URL.revokeObjectURL(url),30000);
  }
  function save(e:FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form=e.currentTarget;
    void action(async()=>{
      await api(base,"PATCH",{is_public:isPublic,note});
      delete form.dataset.edited;
      setMessage("已保存");setPreview(undefined);
    });
  }
  return <section className="panel">
    <h4>测试点 {item.case_no}</h4>
    <p>输入 {item.input_bytes.toLocaleString()} 字节 · 预期输出 {item.output_bytes.toLocaleString()} 字节</p>
    {edit && <form onChange={e=>{e.currentTarget.dataset.edited="true";setMessage("")}} onSubmit={save}>
      <label><input type="checkbox" disabled={busy} checked={isPublic} onChange={e=>setPublic(e.target.checked)}/> 对选课学生公开数据</label>
      <label>教学备注（学生提交后可见）<textarea disabled={busy} maxLength={2000} value={note} onChange={e=>setNote(e.target.value)}/></label>
      <button disabled={busy}>保存测试点</button>
    </form>}
    <button disabled={busy} onClick={()=>preview?setPreview(undefined):void action(async()=>setPreview(await api<Preview>(base+"/preview")))}>{preview?"收起数据":"查看数据"}</button>
    {preview && <>{(["input","output"] as const).map(key=><div key={key}>
      <strong>{key==="input"?"输入":"预期输出"}</strong>
      <pre className="case-preview">{preview[key].text}</pre>
      {preview[key].truncated && <p>仅显示前 4,000 个字符，可下载完整文件。</p>}
    </div>)}</>}
    <button disabled={busy} onClick={()=>void action(()=>download("in"))}>下载输入</button>
    <button disabled={busy} onClick={()=>void action(()=>download("out"))}>下载预期输出</button>
    {error && <p role="alert">{error}</p>}
    {message && <p role="status">{message}</p>}
  </section>;
}
export function Testcases({exercise,edit,linked=false}:{exercise:number;edit:boolean;linked?:boolean}){
  const [open,setOpen]=useState(false);
  const [list,setList]=useState<Case[]>();
  const [error,setError]=useState("");
  const [revision,setRevision]=useState(0);
  const [busy,setBusy]=useState(false);
  const [file,setFile]=useState<File>();
  const [notice,setNotice]=useState("");
  const path="/exercises/"+exercise+"/testcases";
  useEffect(()=>{
    if(!open)return;
    const ctl=new AbortController();setList(undefined);setError("");
    api<Case[]>(path,"GET",undefined,ctl.signal).then(v=>{
      if(!ctl.signal.aborted)setList(v);
    }).catch(e=>{if(!ctl.signal.aborted)setError(explain(e))});
    return ()=>ctl.abort();
  },[open,path,revision]);
  async function upload(e:FormEvent<HTMLFormElement>){
    e.preventDefault();if(!file)return;
    if(file.size>50*1024*1024){setNotice("");setError("测试集 ZIP 最大 50 MiB");return}
    const form=e.currentTarget;setBusy(true);setError("");setNotice("");
    try{
      const response=await binary(path,{method:"POST",body:file,headers:{"Content-Type":"application/zip"}});
      const {data}=await response.json();
      form.reset();setFile(undefined);setNotice("已导入第 "+data.version+" 版，共 "+data.count+" 个测试点，默认隐藏。");
      setRevision(n=>n+1);
    }catch(e){setError(explain(e))}finally{setBusy(false)}
  }
  return <details onToggle={e=>setOpen(e.currentTarget.open)}>
    <summary>测试点</summary>
    {open && <>
      {edit && !linked && <form onSubmit={upload}>
        <label>导入新版测试集（ZIP）<input type="file" accept=".zip" required onChange={e=>setFile(e.target.files?.[0])}/></label>
        <small>将 1.in、1.out 等配对文件放在压缩包根目录。新版从隐藏、空备注开始，既有提交保留原版本。</small>
        <button disabled={busy || !file}>{busy?"正在导入…":"导入新版"}</button>
      </form>}
      {notice && <p role="status">{notice}</p>}
      {error && <p role="alert">{error} <button onClick={()=>setRevision(n=>n+1)}>重新读取</button></p>}
      {list?.length===0 && <p>{edit?"暂无测试点。":"暂无公开测试点。"}</p>}
      {list?.map(item=><CaseRow key={item.id} item={item} edit={edit}/>)}
    </>}
  </details>;
}
