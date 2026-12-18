import type {
  ActorInfo,
  ActorSearchResult,
  ConfigPayload,
  DebugRequest,
  FusionConfig,
  FusionTrace,
  ProgressEvent,
  ProvidersPayload,
  RoutingRule,
} from "./types";

const TOKEN_STORAGE_KEY = "metatube_fusion_token";

export function getStoredToken(): string {
  return localStorage.getItem(TOKEN_STORAGE_KEY) || "";
}

export function setStoredToken(token: string): void {
  const clean = token.trim();
  if (clean) {
    localStorage.setItem(TOKEN_STORAGE_KEY, clean);
  } else {
    localStorage.removeItem(TOKEN_STORAGE_KEY);
  }
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const token = getStoredToken();
  const headers = new Headers(init.headers || {});
  if (!headers.has("Content-Type") && init.body) {
    headers.set("Content-Type", "application/json");
  }
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }

  const resp = await fetch(path, { ...init, headers });
  const text = await resp.text();
  let parsed: { data?: T; error?: { message?: string } | string } = {};
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      // non-json response
    }
  }

  if (!resp.ok) {
    const msg =
      typeof parsed.error === "string"
        ? parsed.error
        : parsed.error?.message || text || `HTTP ${resp.status}`;
    throw new ApiError(resp.status, msg);
  }

  return parsed.data as T;
}

export async function getAuthStatus(): Promise<{ auth_required: boolean }> {
  return request<{ auth_required: boolean }>("/v1/fusion/auth-status");
}

export async function getFusionConfig(): Promise<ConfigPayload> {
  return request<ConfigPayload>("/v1/fusion/config");
}

export async function saveFusionConfig(config: FusionConfig): Promise<ConfigPayload> {
  return request<ConfigPayload>("/v1/fusion/config", {
    method: "PUT",
    body: JSON.stringify(config),
  });
}

export async function reloadFusionConfig(): Promise<ConfigPayload> {
  return request<ConfigPayload>("/v1/fusion/config/reload", {
    method: "POST",
  });
}

export async function upsertFusionRule(rule: Partial<RoutingRule>): Promise<RoutingRule> {
  return request<RoutingRule>("/v1/fusion/rules", {
    method: "PUT",
    body: JSON.stringify(rule),
  });
}

export async function deleteFusionRule(id: string): Promise<{ deleted: string }> {
  return request<{ deleted: string }>(`/v1/fusion/rules/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
}

export async function runFusionDebug(req: DebugRequest): Promise<FusionTrace> {
  return request<FusionTrace>("/v1/fusion/debug", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export async function runFusionDebugStream(
  req: DebugRequest,
  onEvent: (ev: ProgressEvent) => void,
  signal?: AbortSignal
): Promise<void> {
  const token = getStoredToken();
  const headers = new Headers({
    "Content-Type": "application/json",
    Accept: "text/event-stream",
  });
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }

  const resp = await fetch("/v1/fusion/debug/stream", {
    method: "POST",
    headers,
    body: JSON.stringify(req),
    signal,
  });

  if (!resp.ok) {
    const text = await resp.text();
    let msg = text || `HTTP ${resp.status}`;
    try {
      const parsed = JSON.parse(text);
      msg = parsed?.error?.message || parsed?.error || msg;
    } catch {
      // ignore non-json
    }
    throw new ApiError(resp.status, msg);
  }

  if (!resp.body) {
    throw new Error("浏览器不支持流式响应读取");
  }

  const reader = resp.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";

  const processBlock = (block: string) => {
    const lines = block.split("\n");
    let eventName = "";
    const dataLines: string[] = [];
    for (const rawLine of lines) {
      const line = rawLine.trimEnd();
      if (!line || line.startsWith(":")) continue;
      if (line.startsWith("event:")) {
        eventName = line.slice(6).trim();
      } else if (line.startsWith("data:")) {
        dataLines.push(line.slice(5).trimStart());
      }
    }
    if (dataLines.length === 0) return;
    const rawData = dataLines.join("\n");
    try {
      const parsed = JSON.parse(rawData) as ProgressEvent;
      if (!parsed.type && eventName) {
        parsed.type = eventName;
      }
      onEvent(parsed);
    } catch {
      // ignore malformed chunk
    }
  };

  while (true) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let sepIdx: number;
    while ((sepIdx = buffer.indexOf("\n\n")) !== -1) {
      const block = buffer.slice(0, sepIdx);
      buffer = buffer.slice(sepIdx + 2);
      processBlock(block);
    }
  }
  if (buffer.trim()) {
    processBlock(buffer);
  }
}

export async function applyDebugRule(payload: {
  pattern: string;
  match_type: string;
  aliases?: string[];
  provider_formats?: Record<string, string>;
  official: string[];
  community: string[];
  locked: boolean;
  note?: string;
  sample_number?: string;
}): Promise<RoutingRule> {
  return request<RoutingRule>("/v1/fusion/debug/apply-rule", {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export function buildImageProxyURL(
  kind: "primary" | "thumb" | "backdrop",
  provider: string,
  id: string,
  rawUrl?: string
): string {
  const base = `/v1/images/${kind}/${encodeURIComponent(provider)}/${encodeURIComponent(id)}`;
  if (!rawUrl) return base;
  return `${base}?url=${encodeURIComponent(rawUrl)}`;
}

export function buildActorImageURL(provider: string, id: string, rawUrl?: string): string {
  const base = `/v1/images/primary/${encodeURIComponent(provider)}/${encodeURIComponent(id)}`;
  if (!rawUrl) return base;
  return `${base}?url=${encodeURIComponent(rawUrl)}&ratio=0`;
}

export async function getProviders(): Promise<ProvidersPayload> {
  return request<ProvidersPayload>("/v1/providers");
}

export async function searchActors(
  q: string,
  provider?: string,
  fallback = true
): Promise<ActorSearchResult[]> {
  const params = new URLSearchParams({ q: q.trim(), fallback: String(fallback) });
  if (provider) {
    params.set("provider", provider);
  }
  try {
    const res = await request<ActorSearchResult[] | null>(`/v1/actors/search?${params.toString()}`);
    return Array.isArray(res) ? res : [];
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) {
      return [];
    }
    throw err;
  }
}

export async function getActorInfo(
  provider: string,
  id: string,
  lazy = true
): Promise<ActorInfo> {
  const params = new URLSearchParams({ lazy: String(lazy) });
  return request<ActorInfo>(
    `/v1/actors/${encodeURIComponent(provider)}/${encodeURIComponent(id)}?${params.toString()}`
  );
}
