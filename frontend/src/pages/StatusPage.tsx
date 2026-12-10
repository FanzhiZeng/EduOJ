import { useEffect, useState } from "react";

type Status =
  | { kind: "loading" }
  | { kind: "ready"; node: string }
  | { kind: "error" };

export function StatusPage() {
  const [status, setStatus] = useState<Status>({ kind: "loading" });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      try {
        const response = await fetch("/api/v1/healthz", { signal: controller.signal });
        if (!response.ok) throw new Error("HTTP error");
        const result = await response.json();
        if (result.code !== 0 || result.data?.service !== "eduoj-api" || typeof result.data.node !== "string") {
          throw new Error("Invalid health response");
        }
        setStatus({ kind: "ready", node: result.data.node });
      } catch {
        if (!controller.signal.aborted) setStatus({ kind: "error" });
      }
    }
    void load();
    return () => controller.abort();
  }, [attempt]);

  return (
    <>
      <header>EduOJ</header>
      <main>
        <h1>服务状态</h1>
        <section aria-label="API 状态" aria-live="polite">
          <h2>教学平台 API</h2>
          {status.kind === "loading" && <p>正在连接…</p>}
          {status.kind === "ready" && <p>已连接 · 响应节点 <strong>{status.node}</strong></p>}
          {status.kind === "error" && <p>连接失败，请确认 API 已启动。</p>}
        </section>
        <button disabled={status.kind === "loading"} onClick={() => {
          setStatus({ kind: "loading" });
          setAttempt(attempt + 1);
        }}>重新检查</button>
      </main>
    </>
  );
}
