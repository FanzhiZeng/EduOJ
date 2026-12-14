import { useEffect, useState } from "react";
import { api, explain } from "./api";

export function useLoad<T>(path: string, revision = 0, active = true) {
  const [state, set] = useState<{key:string; data?:T; error?:string}>({key:""});
  const key = path + ":" + revision;
  useEffect(() => {
    if(!active)return;
    const controller = new AbortController();
    api<T>(path,"GET",undefined,controller.signal).then(data => {
      if (!controller.signal.aborted) set({key,data});
    }).catch(e => { if (!controller.signal.aborted) set({key,error:explain(e)}); });
    return () => controller.abort();
  },[key,path,active]);
  return state.key === key ? state : {key};
}
