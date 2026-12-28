import { initializeRum } from '@four-check/http-client'
import React from "react";
import { createRoot } from "react-dom/client";
import App from "./app/App";
import { AppProviders } from "./app/providers/AppProviders";
import "./shared/styles/global.css";

initializeRum('web', import.meta.env.VITE_OBSERVABILITY_ENABLED === 'true', Number(import.meta.env.VITE_OBSERVABILITY_SAMPLE_RATE ?? '0.1'))

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <AppProviders>
      <App />
    </AppProviders>
  </React.StrictMode>,
);
