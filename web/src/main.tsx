import React from "react";
import ReactDOM from "react-dom/client";
import { App } from "./App";
import "./design/tokens.css";

// The Wails runtime injects `window.go` bindings at build time. In dev
// (`npm run dev`) there is no backend, so App must degrade to a synthetic
// fixture — never call a missing binding unguarded.
const root = document.getElementById("app");
if (!root) throw new Error("#app root not found");
ReactDOM.createRoot(root).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
