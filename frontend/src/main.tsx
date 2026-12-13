import { createRoot } from "react-dom/client";
import { Classroom } from "./classroom/Classroom";
import { StatusPage } from "./pages/StatusPage";
import "./style.css";

const teaching = window.location.protocol === "https:" && window.location.pathname !== "/status";
if (!teaching) document.title = "服务状态 · EduOJ";
createRoot(document.getElementById("root")!).render(teaching ? <Classroom/> : <StatusPage/>);
