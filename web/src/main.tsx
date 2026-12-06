import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BrowserRouter, Link, Route, Routes } from "react-router-dom";
import { Layout } from "./components/Layout";
import { Meta } from "./components/Meta";
import { Home } from "./pages/Home";
import { Works } from "./pages/Works";
import { Detail } from "./pages/Detail";
import { Downloads } from "./pages/Downloads";
import "./styles.css";

const client = new QueryClient({
  defaultOptions: {
    queries: { staleTime: 30_000, refetchOnWindowFocus: false, retry: 1 },
  },
});
ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <QueryClientProvider client={client}>
      <BrowserRouter>
        <Routes>
          <Route element={<Layout />}>
            <Route index element={<Home />} />
            <Route path="works" element={<Works />} />
            <Route path="works/:slug" element={<Detail />} />
            <Route path="downloads" element={<Works downloads />} />
            <Route path="downloads/:slug" element={<Downloads />} />
            <Route
              path="*"
              element={
                <div className="container page not-found">
                  <Meta
                    title="页面未找到 - GlossTrainer"
                    description="该页面不存在，请返回首页浏览作品。"
                  />
                  <span className="mono">404</span>
                  <h1>这里还没有内容</h1>
                  <Link className="button primary" to="/">
                    返回首页
                  </Link>
                </div>
              }
            />
          </Route>
        </Routes>
      </BrowserRouter>
    </QueryClientProvider>
  </React.StrictMode>,
);
