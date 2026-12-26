import { initializeRum } from '@four-check/http-client'
import React from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Campus } from "./shared/Campus";
import { App } from "./app/App";
import "@four-check/design-tokens/tokens.css";
import "./style.css";

initializeRum('student', import.meta.env.VITE_OBSERVABILITY_ENABLED === 'true', Number(import.meta.env.VITE_OBSERVABILITY_SAMPLE_RATE ?? '0.1'))

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: false } },
});
const root = document.getElementById("root");
if (!root) throw new Error("学生端入口缺失");
createRoot(root).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter basename={import.meta.env.BASE_URL}>
        <Campus />
        <App />
      </BrowserRouter>
    </QueryClientProvider>
  </React.StrictMode>,
);
