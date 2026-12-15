import { useEffect, useState } from "react";
import { api, explain } from "./api";

export function useLoad<T>(path: string, revision = 0, active = true, retainOnRefresh = false) {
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
  // Preserve a mounted editor only for a refetch of the identical projection.
  const refreshing = state.key !== key;
  const samePath = state.key.slice(0,state.key.lastIndexOf(":")) === path;
  if(!refreshing)return {...state,refreshing};
  return {key,refreshing,data:retainOnRefresh&&samePath?state.data:undefined,error:undefined};
}
