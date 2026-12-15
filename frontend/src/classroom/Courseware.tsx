import { useEffect, useRef, useState } from "react";
import { binary, explain } from "./api";

export const formats = { markdown:"Markdown", slide_md:"Markdown 幻灯片", docx:"Word 文档", slide_pdf:"PDF 幻灯片", slide_pptx:"PowerPoint 幻灯片" } as const;
export type Format = keyof typeof formats;
export function isFile(kind: Format) { return kind === "docx" || kind === "slide_pdf" || kind === "slide_pptx"; }

import zipScript from "../../node_modules/jszip/dist/jszip.min.js?url";
import wordScript from "../../node_modules/docx-preview/dist/docx-preview.min.js?url";
import pptScript from "../../node_modules/pptx-preview/dist/pptx-preview.umd.js?url";

function officeFrame(kind: string, nonce: string) {
  const scripts = (kind === "docx" ? [zipScript,wordScript] : [pptScript]).map(url =>
    '<script nonce="'+nonce+'" src="'+new URL(url,location.origin).href+'"></script>').join("");
  // Uploaded markup is rendered in an opaque origin without application cookies,
  // network requests, form submission or navigation of the parent.
  return `<!doctype html><html lang="zh-CN"><meta charset="utf-8">
    <meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'nonce-${nonce}'; style-src 'unsafe-inline'; img-src blob: data:; font-src blob: data:; base-uri 'none'; form-action 'none'">
    <style>body{margin:0;font-family:sans-serif;background:#f2f4f1}#view{min-height:360px}.docx-wrapper{padding:12px!important}section.docx{margin:0 auto!important}</style>
    <div id="view"></div>${scripts}<script nonce="${nonce}">
    const view=document.getElementById('view');let loaded=false;
    document.addEventListener('click',e=>{if(e.target.closest('a')) e.preventDefault()},true);
    addEventListener('message',async e=>{
      if(e.source!==parent || e.data.tag!=='${nonce}')return;
      if(e.data.zoom){view.style.zoom=e.data.zoom;return;}
      if(loaded || !(e.data.bytes instanceof ArrayBuffer))return;loaded=true;
      try{
        if('${kind}'==='docx')await docx.renderAsync(e.data.bytes,view,undefined,{useBase64URL:true,renderAltChunks:false});
        else await pptxPreview.init(view,{width:Math.max(480,innerWidth-16),height:Math.max(300,innerHeight-16),mode:'slide'}).preview(e.data.bytes);
        parent.postMessage({tag:'${nonce}',state:'rendered'},'*');
      }catch{parent.postMessage({tag:'${nonce}',state:'failed'},'*');}
    });
    parent.postMessage({tag:'${nonce}',state:'ready'},'*');</script></html>`;
}

function Office({bytes,kind}:{bytes:ArrayBuffer;kind:string}){
  const frame=useRef<HTMLIFrameElement>(null);
  const [nonce]=useState(()=>crypto.randomUUID()),[ready,setReady]=useState(false),[error,setError]=useState(false),[zoom,setZoom]=useState(1);
  const html=useRef(officeFrame(kind,nonce));
  useEffect(()=>{
    let sent=false;
    const handle=(event:MessageEvent)=>{
      if(event.source!==frame.current?.contentWindow || event.origin!=="null" || event.data?.tag!==nonce)return;
      if(event.data.state==="ready"&&!sent){sent=true;event.source && frame.current?.contentWindow?.postMessage({tag:nonce,bytes},"*");}
      if(event.data.state==="rendered")setReady(true);
      if(event.data.state==="failed")setError(true);
    };
    window.addEventListener("message",handle);return ()=>window.removeEventListener("message",handle);
  },[bytes,nonce]);
  return <><div className="reader-tools">{kind==="docx" && <label>缩放 <select value={zoom} onChange={e=>{const n=Number(e.target.value);setZoom(n);frame.current?.contentWindow?.postMessage({tag:nonce,zoom:n},"*");}}>
    {[0.75,1,1.25,1.5].map(n=><option key={n} value={n}>{n*100}%</option>)}</select></label>}
    <button onClick={()=>frame.current?.requestFullscreen().catch(()=>{})}>全屏</button></div>
    {error?<p role="alert">无法预览此文件，可下载原件查看。</p>:<>{!ready&&<p role="status">正在排版…</p>}
    <iframe title={kind==="docx"?"Word 课件预览":"PowerPoint 幻灯片预览"} sandbox="allow-scripts" ref={frame} srcDoc={html.current}/></>}
    {kind==="slide_pptx"&&<small>复杂动画或特殊字体建议由教师导出为 PDF。</small>}</>;
}

import type { PDFDocumentProxy } from "pdfjs-dist";
import workerURL from "pdfjs-dist/build/pdf.worker.min.mjs?url";
function PDF({bytes}:{bytes:ArrayBuffer}){
  const [doc,setDoc]=useState<PDFDocumentProxy>(),[page,setPage]=useState(1),[error,setError]=useState("");
  const host=useRef<HTMLDivElement>(null), region=useRef<HTMLDivElement>(null);
  useEffect(()=>{
    let active=true,dispose:(()=>void)|undefined;
    void import("pdfjs-dist").then(async pdf=>{
      if(!active)return;
      pdf.GlobalWorkerOptions.workerSrc=workerURL;
      const task=pdf.getDocument({data:bytes.slice(0),isOffscreenCanvasSupported:false});
      dispose=()=>{void task.destroy();};const d=await task.promise;if(active)setDoc(d);
    }).catch(()=>{if(active)setError("无法解析 PDF，可下载原件查看。");});
    return ()=>{active=false;dispose?.();};
  },[bytes]);
  useEffect(()=>{
    if(!doc)return;let active=true;let cancel:(()=>void)|undefined;
    void doc.getPage(page).then(async pg=>{
      if(!active||!host.current)return;
      const canvas=document.createElement("canvas"),unit=pg.getViewport({scale:1});
      const scale=Math.min(2,1200/Math.max(1,unit.width),1700/Math.max(1,unit.height));
      const viewport=pg.getViewport({scale});canvas.width=viewport.width;canvas.height=viewport.height;
      host.current.replaceChildren(canvas);const render=pg.render({canvas,viewport});
      cancel=()=>render.cancel();await render.promise;
    }).catch(()=>{if(active)setError("本页无法显示，可下载原件查看。");});
    return ()=>{active=false;cancel?.();};
  },[doc,page]);
  return <div ref={region} className="pdf-reader" tabIndex={0} onKeyDown={e=>{if(doc&&e.key==="ArrowRight")setPage(p=>Math.min(p+1,doc.numPages));if(e.key==="ArrowLeft")setPage(p=>Math.max(1,p-1));}}>
    <div className="reader-tools"><button disabled={!doc||page<=1} onClick={()=>setPage(page-1)}>上一页</button><span aria-live="polite">{doc?page+" / "+doc.numPages:"正在读入…"}</span>
    <button disabled={!doc||page>=doc.numPages} onClick={()=>setPage(page+1)}>下一页</button><button onClick={()=>region.current?.requestFullscreen().catch(()=>{})}>全屏</button></div>
    {error&&<p role="alert">{error}</p>}<div ref={host}/></div>;
}

export function FileLesson({id,lesson,kind,name,localFile,autoPreview=false}:{
  id:number;lesson:number;kind:Format;name:string;localFile?:File;autoPreview?:boolean
}){
  const [bytes,setBytes]=useState<ArrayBuffer>(),[busy,setBusy]=useState(false),[error,setError]=useState("");
  const current=useRef<AbortController|null>(null);
  useEffect(()=>{
    if(autoPreview) void get(false);
    return ()=>current.current?.abort();
  },[autoPreview,id,lesson,localFile]);
  async function get(download:boolean){
    current.current?.abort();const ctl=new AbortController();current.current=ctl;setBusy(true);setError("");
    try{
      if(localFile){
        const data=await localFile.arrayBuffer();
        if(!ctl.signal.aborted)setBytes(data);
        return;
      }
      const r=await binary("/lessons/"+lesson+"/asset?asset_id="+id,{},ctl.signal);
      if(download){
        const url=URL.createObjectURL(await r.blob());if(ctl.signal.aborted){URL.revokeObjectURL(url);return}
        const a=document.createElement("a");a.href=url;a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(url),30000);
      }else{const data=await r.arrayBuffer();if(!ctl.signal.aborted)setBytes(data);}
    }catch(e){if(!ctl.signal.aborted)setError(explain(e));}finally{if(!ctl.signal.aborted)setBusy(false);}
  }
  return <div className="reader"><p>{name}</p><div className="reader-tools">
    {bytes?<button onClick={()=>setBytes(undefined)}>关闭预览</button>:<button disabled={busy} onClick={()=>get(false)}>预览课件</button>}
    {!localFile&&<button disabled={busy} onClick={()=>get(true)}>下载原文件</button>}</div>
    {error&&<p role="alert">{error}</p>}{bytes&&(kind==="slide_pdf"?<PDF bytes={bytes}/>:<Office bytes={bytes} kind={kind}/>)}</div>;
}
