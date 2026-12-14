import { Dashboard, type Health as Status } from "./Dashboard";
import { useEffect, useState } from "react";

const HEALTH_TIMEOUT_MS = 5_000;

export function StatusPage({cluster=false}:{cluster?:boolean}) {
  const [status, setStatus] = useState<Status>({ kind: "loading" });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    const timeout = window.setTimeout(() => {
      controller.abort();
      setStatus({ kind: "timeout" });
    }, HEALTH_TIMEOUT_MS);

    async function load() {
      try {
        const response = await fetch("/api/v1/healthz", { signal, cache: "no-store" });
        if (!response.ok) throw new Error("HTTP error");
        const result = await response.json();
        const node = result?.data?.node;
        if (result?.code !== 0 || result.message !== "ok" ||
            result.data?.service !== "eduoj-api" || typeof node !== "string" || !node.trim()) {
          throw new Error("Invalid health response");
        }
        if (!signal.aborted) setStatus({ kind: "ready", node: node.trim() });
      } catch {
        if (!signal.aborted) setStatus({ kind: "error" });
      } finally {
        window.clearTimeout(timeout);
      }
    }

    void load();
    return () => {
      window.clearTimeout(timeout);
      controller.abort();
    };
  }, [attempt]);

  function retry(){
    setStatus({kind:"loading"});
    setAttempt(n=>n+1);
  }
  useEffect(()=>{
    if(!cluster)return;
    const timer=window.setInterval(()=>{if(!document.hidden)retry()},60000);
    const visible=()=>{if(!document.hidden)retry()};
    document.addEventListener("visibilitychange",visible);
    return ()=>{window.clearInterval(timer);document.removeEventListener("visibilitychange",visible)};
  },[cluster]);
  return <Dashboard status={status} attempt={attempt} retry={retry} cluster={cluster}/>;
}
