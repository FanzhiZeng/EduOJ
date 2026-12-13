import { createRoot } from "react-dom/client";
import { Classroom } from "./classroom/Classroom";
import "./style.css";

const secure = window.location.protocol === "https:" || window.isSecureContext;
createRoot(document.getElementById("root")!).render(secure ? <Classroom/> :
  <main><h1>EduOJ</h1><a href={"https://"+window.location.host+"/"}>使用 HTTPS 访问教学平台</a></main>);
