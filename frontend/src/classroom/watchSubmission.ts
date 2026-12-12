import { api, binary, type Verdict } from "./api";

type Update = { id:number; run_id:number; status:string };
export const inProgress = (status:string) => status==="Pending" || status==="Judging";

// The API sends one JSON data line per event. Keep incomplete UTF-8 and lines across reads.
export async function readUpdates(body:ReadableStream<Uint8Array>, id:number, accept:(event:Update)=>void) {
  const reader=body.getReader(), decoder=new TextDecoder();
  let buffer="";
  try {
    while(true){
      const {done,value}=await reader.read();
      if(done)return;
      buffer+=decoder.decode(value,{stream:true});
      const lines=buffer.split("\n");
      buffer=lines.pop()!;
      for(const line of lines){
        if(!line.startsWith("data:"))continue;
        const event:Update=JSON.parse(line.slice(5));
        if(event.id!==id || typeof event.status!=="string")throw new Error("Invalid submission update");
        accept(event);
        if(!inProgress(event.status))return;
      }
    }
  } finally {await reader.cancel();}
}

export function watchSubmission(id:number, update:(result:Verdict)=>void, fail:(error:unknown)=>void){
  const controller=new AbortController(), {signal}=controller;
  let timer:ReturnType<typeof setTimeout>;
  async function poll(){
    try{
      const result=await api<Verdict>("/submissions/"+id,"GET",undefined,signal);
      if(signal.aborted)return;
      update(result);
      if(inProgress(result.status))timer=setTimeout(poll,1500);
    }catch(error){if(!signal.aborted)fail(error)}
  }
  async function listen(){
    try {
      const resp=await binary("/submissions/stream?id="+id,{headers:{Accept:"text/event-stream"}}, signal);
      if(resp.body && resp.headers.get("content-type")?.startsWith("text/event-stream")){
        await readUpdates(resp.body,id,event=>{
          if(!signal.aborted && inProgress(event.status))update({...event,score:null,judge_node:null,cases:[]});
        });
      }
    }catch{/* The normal result endpoint also works behind proxies that interrupt streams. */}
    if(!signal.aborted)void poll();
  }
  void listen();
  return ()=>{controller.abort();clearTimeout(timer)};
}
