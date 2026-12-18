import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import "./styles/theme.css";
import "./styles/app.css";
import "./styles/ai-onboarding.css";

const container = document.getElementById("root");
if (!container) {
  throw new Error("QuotaVault frontend: #root container missing");
}

createRoot(container).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
