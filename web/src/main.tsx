import React from "react";
import ReactDOM from "react-dom/client";
import { App } from "./App";
import "./design/tokens.css";
import "./components/components.css";

// 后端通过 Wails v3 生成的绑定模块（src/bindings）调用，不再注入 window.go。
// 开发模式（npm run dev）且没有桌面后端时，App 会读取 /scan.json（由
// `sensesearch scan --pretty` 生成）；否则显示空状态。
const root = document.getElementById("app");
if (!root) throw new Error("#app root not found");
ReactDOM.createRoot(root).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
