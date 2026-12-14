import {lazy,Suspense,useEffect,useState} from "react";
import {api,explain} from "./api";
import {useLoad} from "./useLoad";
const CheckerEditor=lazy(()=>import("./CheckerEditor"));

type Template={file:string;label:string;code:string};
type TemplateResponse={code:string;templates?:Template[]};
type Build={delayed?:boolean;status:"Pending"|"Compiling"|"OK"|"CE"|"SE";message:string};
const labels={Pending:"排队中",Compiling:"编译中…",OK:"编译通过",CE:"编译失败",SE:"编译服务异常"};

export function useChecker(initial:string|undefined,edit:()=>void,onCompile:()=>void){
  const [retry,setRetry]=useState(0);
  const template=useLoad<TemplateResponse>("/checker/template",retry);
  const [saved,setSaved]=useState(initial);
  const [changed,setChanged]=useState<string>();
  const [verified,setVerified]=useState<string>();
  const [build,setBuild]=useState<Build>();
  const [id,setId]=useState<number>();
  const code=changed??initial??template.data?.code;
  const standard=code===template.data?.code;
  const templates=template.data?.templates??[];
  const selected=templates.find(item=>item.code===code);
  const name=standard?"默认文本比对":selected?.label??"自定义";
  const busy=build?.status==="Pending"||build?.status==="Compiling";
  const valid=code===undefined||code===verified||code===saved||standard;
  const size=new TextEncoder().encode(code??"").length;
  function update(next:string){
    if(next===code)return;
    edit();setChanged(next);setBuild(undefined);
  }
  async function compile(){
    if(!code?.trim()||busy)return;
    onCompile();
    setBuild({status:"Pending",message:""});
    setVerified(undefined);
    try{
      const result=await api<{id:number}>("/checker/builds","POST",{code});
      setId(result.id);
    }catch(e){setBuild({status:"SE",message:explain(e)})}
  }
  useEffect(()=>{
    if(!id)return;
    const ctrl=new AbortController();
    const start=Date.now();
    let timer:ReturnType<typeof setTimeout>;
    async function poll(){
      try{
        const result=await api<Build>("/checker/builds/"+id,"GET",undefined,ctrl.signal);
        if(ctrl.signal.aborted)return;
        if(result.status==="Pending"||result.status==="Compiling"){
          if(Date.now()-start>(result.status==="Compiling"?125000:90000)){setBuild({status:"SE",message:"编译服务未及时响应，请重新编译。"});setId(undefined);return}
          setBuild(result);timer=setTimeout(poll,1000);return;
        }
        if(result.status==="OK")setVerified(code);
        setBuild(result);setId(undefined);
      }catch(e){
        if(!ctrl.signal.aborted){setBuild({status:"SE",message:explain(e)});setId(undefined)}
      }
    }
    void poll();
    return ()=>{ctrl.abort();clearTimeout(timer)};
  },[id,code]);
  return {code,standard,busy,build,compile,update,valid,size,selected,templates,name,
    retry:()=>setRetry(n=>n+1),template,markSaved:()=>setSaved(code)};
}

export function CheckerPanel({model:m,locked}:{model:ReturnType<typeof useChecker>;locked:boolean}){
  const source=m.template.data?.code;
  const hint=m.standard?"忽略行尾空格、制表符和文末空行。行首缩进与行内空格仍然影响结果。":
    m.selected?.file==="wcmp.cpp"?"按顺序逐词比较。空格、换行和制表符均可分隔各项，01 与 1 视为不同。":
    m.selected?.file.startsWith("rcmp")?"按顺序比较有限数值。每一项的绝对误差或相对误差满足所选精度即可。支持科学计数法。":
    "自定义 Checker 可按题意验证多种答案。可以直接编辑代码，或从模板开始。";
  function choose(file:string){
    const next=m.templates.find(item=>item.file===file);
    if(!next||next.code===m.code)return;
    if(!m.selected&&!confirm("使用「"+next.label+"」会替换当前自定义代码，确认继续？"))return;
    m.update(next.code);
  }
  const status=m.build?labels[m.build.status]:!m.code?"等待输入":m.standard?"默认文本比对":m.valid?"已验证":"修改后需编译";
  return <div className="checker-layout">
    <section className="checker-main">
      <div className="studio-line">
        <h2>判题程序</h2>
        <div className="checker-actions">
          <button className="text-btn" disabled={locked||m.busy||!source||m.standard} onClick={()=>{
            if(source&&confirm("恢复默认文本比对？会替换当前 Checker 代码。"))m.update(source);
          }}>恢复默认</button>
          <button className="save" onClick={m.compile} disabled={locked||m.busy||!m.code?.trim()||m.size>65536}>
            {m.busy?"编译中…":"编译"}
          </button>
        </div>
      </div>
      {m.templates.length>0&&<label className="checker-preset">
        比对模板
        <select value={m.selected?.file??""} onChange={e=>choose(e.target.value)} disabled={locked||m.busy}>
          {!m.selected&&<option value="" disabled>自定义代码</option>}
          {m.templates.map(item=><option value={item.file} key={item.file}>{item.label}</option>)}
        </select>
      </label>}
      {m.template.error&&<p role="alert">{m.template.error} <button onClick={m.retry}>重新加载模板</button></p>}
      <div className="checker-shell">
        <div className="checker-file"><b>{m.selected?.file??"checker.cpp"}</b><span>C++17　·　testlib.h</span></div>
        <div inert={m.busy||locked}>
          {m.code===undefined?<p>读取默认程序…</p>:<Suspense fallback={<p>加载编辑器…</p>}>
            <CheckerEditor value={m.code} onChange={m.update}/>
          </Suspense>}
        </div>
      </div>
      <div className="studio-line checker-info">
        <span role="status" className={m.busy?"":m.valid&&!m.build?.message?"pass":"pending"}>{status}</span>
        <small>{m.size.toLocaleString()} / 65,536 字节</small>
      </div>
      {m.build?.status==="Pending"&&m.build.delayed&&<p role="status">等待已超过 15 秒，正在排队。若编译服务未及时响应，可在超时后重新编译。</p>}
      {m.size>65536&&<p role="alert">代码超过 64 KiB。</p>}
      {m.build?.message&&<pre role="alert">{m.build.message}</pre>}
    </section>
    <aside className="checker-guide">
      <h2>如何判定答案</h2>
      <p>{hint}</p>
      <h3>输入文件</h3>
      <dl><dt>inf</dt><dd>测试输入</dd><dt>ouf</dt><dd>学生输出</dd><dt>ans</dt><dd>标准答案</dd></dl>
      <h3>返回结果</h3>
      <dl><dt>_ok</dt><dd>答案正确 · AC</dd><dt>_wa / _pe</dt><dd>答案或格式错误 · WA</dd><dt>_fail</dt><dd>判题异常 · SE</dd></dl>
      <details><summary>查看 testlib 用法</summary>
        <pre>{`#include "testlib.h"

int main(int argc, char* argv[]) {
    registerTestlibCmd(argc, argv);
    int n = inf.readInt();
    int x = ouf.readInt(0, n);
    int y = ouf.readInt(0, n);
    if (x != n - y)
        quitf(_wa, "wrong sum");
    quitf(_ok, "valid");
}`}</pre>
        <p>示例允许任意两个和为 n 的非负整数。输入 n 为非负 int。</p>
      </details>
      <p>除默认文本比对外，首次使用模板或修改代码后请先编译，再保存到题库。用「验题」运行参考解，确认判定符合预期。</p>
    </aside>
  </div>
}
