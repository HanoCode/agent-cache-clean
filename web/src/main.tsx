import React from "react";
import ReactDOM from "react-dom/client";
import { App } from "./App";
import "./design/tokens.css";
import "./components/components.css";

// The Wails runtime injects `window.go` bindings at build time.
// In dev (`npm run dev`) with no Wails backend, App loads /scan.json if present
// (output of `sensesearch scan --pretty`); otherwise shows an empty state.
const root = document.getElementById("app");
if (!root) throw new Error("#app root not found");
ReactDOM.createRoot(root).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
