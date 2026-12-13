import { useEffect, useState } from "react";

const HEALTH_TIMEOUT_MS = 5_000;

type Status =
  | { kind: "loading" }
  | { kind: "ready"; node: string }
  | { kind: "timeout" }
  | { kind: "error" };

export function StatusPage() {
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

  return (
    <>
      <header>EduOJ　<a href="/" style={{color:"inherit"}}>返回课程</a></header>
      <main>
        <h1>服务状态</h1>
        <section aria-label="API 状态" aria-live="polite">
          <h2>教学平台 API</h2>
          {status.kind === "loading" && <p>正在连接…</p>}
          {status.kind === "ready" && <p>已连接 · 响应节点 <strong>{status.node}</strong></p>}
          {status.kind === "timeout" && <p>连接超时，请重新检查。</p>}
          {status.kind === "error" && <p>连接失败，请确认 API 已启动。</p>}
        </section>
        <button disabled={status.kind === "loading"} onClick={() => {
          setStatus({ kind: "loading" });
          setAttempt((current) => current + 1);
        }}>重新检查</button>
      </main>
    </>
  );
}
