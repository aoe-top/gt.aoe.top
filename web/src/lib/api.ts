import { useQuery } from "@tanstack/react-query";

export interface Work {
  slug: string;
  title: string;
  englishTitle: string;
  category: string;
  summary: string;
  description: string;
  platform: string;
  cover: string;
  gallery: string[];
  features: string[];
  instructions: string[];
  version: string;
  sizeBytes: number;
  updatedAt: string;
  views: number;
  likes: number;
  downloads: number;
}
export interface Release {
  id: number;
  version: string;
  publishedAt: string;
  sizeBytes: number;
  notes: string;
  url: string;
}
export interface Detail {
  work: Work;
  releases: Release[];
  liked: boolean;
}
export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}
async function get<T>(path: string): Promise<T> {
  const response = await fetch(path, {
    headers: { Accept: "application/json" },
  });
  if (!response.ok)
    throw new ApiError(
      response.status,
      response.status === 404 ? "未找到这件作品" : "暂时无法加载，请稍后重试",
    );
  return response.json() as Promise<T>;
}
export function useWorks() {
  return useQuery({
    queryKey: ["works"],
    queryFn: () => get<{ works: Work[] }>("/api/works"),
  });
}
export function useWork(slug: string) {
  return useQuery({
    queryKey: ["work", slug],
    queryFn: () => get<Detail>(`/api/works/${encodeURIComponent(slug)}`),
    retry: (count, error) =>
      !(error instanceof ApiError && error.status === 404) && count < 2,
  });
}
export const bytes = (value: number) =>
  !value
    ? "未提供"
    : value >= 1024 ** 3
      ? `${(value / 1024 ** 3).toFixed(1)} GB`
      : value >= 1024 ** 2
        ? `${(value / 1024 ** 2).toFixed(1)} MB`
        : `${(value / 1024).toFixed(1)} KB`;
export const date = (value: string) => {
  const d = new Date(value);
  return Number.isNaN(d.valueOf())
    ? "未提供"
    : new Intl.DateTimeFormat("zh-CN", {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
      })
        .format(d)
        .replaceAll("/", "-");
};
export const number = (value: number) =>
  new Intl.NumberFormat("zh-CN").format(value || 0);

// Only this narrowly scoped public MCP endpoint is available to visitors.
export async function likeWork(
  slug: string,
): Promise<{ likes: number; liked: true }> {
  let session: string | null = null;
  let protocolVersion = "2025-06-18";
  const send = async (body: object) => {
    const response = await fetch("/mcp/public", {
      method: "POST",
      credentials: "same-origin",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json, text/event-stream",
        "MCP-Protocol-Version": protocolVersion,
        ...(session ? { "Mcp-Session-Id": session } : {}),
      },
      body: JSON.stringify(body),
    });
    if (!response.ok) throw new Error("点赞失败，请稍后重试");
    session = response.headers.get("Mcp-Session-Id") || session;
    if (response.status === 202 || response.status === 204) return undefined;
    return parseMcpResponse(response);
  };
  const initialized = await send({
    jsonrpc: "2.0",
    id: 1,
    method: "initialize",
    params: {
      protocolVersion,
      capabilities: {},
      clientInfo: { name: "glosstrainer-web", version: "1.0.0" },
    },
  });
  if (initialized?.error) throw new Error("点赞服务暂不可用");
  protocolVersion = initialized?.result?.protocolVersion || protocolVersion;
  await send({ jsonrpc: "2.0", method: "notifications/initialized" });
  const response = await send({
    jsonrpc: "2.0",
    id: 2,
    method: "tools/call",
    params: { name: "like_work", arguments: { slug } },
  });
  if (response?.error || response?.result?.isError)
    throw new Error("点赞失败，请稍后重试");
  const result = response?.result?.structuredContent;
  if (!result || typeof result.likes !== "number")
    throw new Error("点赞服务返回异常，请稍后重试");
  return result;
}

export interface SiteProfile {
  heroDescription: string;
  authorName: string;
  authorBio: string;
  authorAvatar: string;
  heroImage: string;
}
export function useSiteProfile() {
  return useQuery({
    queryKey: ["site-profile"],
    queryFn: () => get<SiteProfile>("/api/site-profile"),
  });
}

async function parseMcpResponse(response: Response) {
  const raw = await response.text();
  if (!raw.trim()) return undefined;
  if (response.headers.get("content-type")?.includes("text/event-stream")) {
    return raw
      .split("\n")
      .filter((line) => line.startsWith("data:"))
      .map((line) => JSON.parse(line.slice(5)))
      .find((item) => item.result || item.error);
  }
  return JSON.parse(raw);
}
