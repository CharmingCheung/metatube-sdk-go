import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Button, Chip, Spinner, Tooltip } from "@heroui/react";
import { User, Users } from "lucide-react";
import { buildActorImageURL, searchActors } from "../api";
import type { ActorSearchResult } from "../types";
import { ActorDetailModal, type ActorRef } from "./ActorDetailModal";

const CONCURRENCY = 3;
const actorSearchCache = new Map<string, ActorSearchResult[]>();

function normalizeName(s: string): string {
  return s.replace(/\s+/g, "").toLowerCase();
}

function pickBestMatch(name: string, list: ActorSearchResult[]): ActorSearchResult | null {
  if (!list.length) return null;
  const target = normalizeName(name);
  const exactWithImage = list.find(
    (item) => normalizeName(item.name) === target && item.images?.some((u) => u?.trim())
  );
  if (exactWithImage) return exactWithImage;
  const exact = list.find((item) => normalizeName(item.name) === target);
  if (exact) return exact;
  const anyWithImage = list.find((item) => item.images?.some((u) => u?.trim()));
  return anyWithImage || list[0];
}

interface ActorLookupState {
  status: "idle" | "loading" | "done" | "error";
  results: ActorSearchResult[];
  error?: string;
}

interface MovieActorsSectionProps {
  actors?: string[];
  winner?: string;
  onOpenActorsTab?: (name: string) => void;
  onToast: (kind: "success" | "danger" | "warning", message: string) => void;
}

export const MovieActorsSection: React.FC<MovieActorsSectionProps> = ({
  actors,
  winner,
  onOpenActorsTab,
  onToast,
}) => {
  const uniqueActors = useMemo(() => {
    const out: string[] = [];
    const seen = new Set<string>();
    for (const raw of actors || []) {
      const clean = raw?.trim();
      if (clean && !seen.has(clean)) {
        seen.add(clean);
        out.push(clean);
      }
    }
    return out;
  }, [actors]);

  const [lookupMap, setLookupMap] = useState<Record<string, ActorLookupState>>({});
  const [batchLoading, setBatchLoading] = useState(false);
  const [failedAvatars, setFailedAvatars] = useState<Record<string, boolean>>({});
  const [selected, setSelected] = useState<ActorRef | null>(null);
  const runTokenRef = useRef(0);

  // Sync any already-cached actors when the movie changes (no network requests).
  useEffect(() => {
    runTokenRef.current += 1;
    setBatchLoading(false);
    const next: Record<string, ActorLookupState> = {};
    for (const name of uniqueActors) {
      const cached = actorSearchCache.get(name);
      if (cached) {
        next[name] = { status: "done", results: cached };
      }
    }
    setLookupMap(next);
  }, [uniqueActors]);

  const fetchOne = useCallback(async (name: string): Promise<ActorSearchResult[]> => {
    const cached = actorSearchCache.get(name);
    if (cached) return cached;
    const list = await searchActors(name, undefined, true);
    actorSearchCache.set(name, list);
    return list;
  }, []);

  const handleLoadAll = async () => {
    const pending = uniqueActors.filter((name) => {
      const st = lookupMap[name]?.status;
      return st !== "done" && st !== "loading";
    });
    if (pending.length === 0) return;

    const token = ++runTokenRef.current;
    setBatchLoading(true);

    let cursor = 0;
    const worker = async () => {
      while (cursor < pending.length) {
        if (runTokenRef.current !== token) return;
        const name = pending[cursor++];
        setLookupMap((prev) => ({
          ...prev,
          [name]: { status: "loading", results: prev[name]?.results || [] },
        }));
        try {
          const list = await fetchOne(name);
          if (runTokenRef.current !== token) return;
          setLookupMap((prev) => ({
            ...prev,
            [name]: { status: "done", results: list },
          }));
        } catch (err) {
          if (runTokenRef.current !== token) return;
          setLookupMap((prev) => ({
            ...prev,
            [name]: {
              status: "error",
              results: [],
              error: err instanceof Error ? err.message : String(err),
            },
          }));
        }
      }
    };

    const workerCount = Math.min(CONCURRENCY, pending.length);
    await Promise.all(Array.from({ length: workerCount }, () => worker()));
    if (runTokenRef.current === token) {
      setBatchLoading(false);
    }
  };

  const handleActorClick = async (name: string) => {
    const current = lookupMap[name];
    if (current?.status === "loading") return;

    if (current?.status === "done") {
      const best = pickBestMatch(name, current.results);
      if (best) {
        setSelected({ provider: best.provider, id: best.id, name: best.name });
      } else if (onOpenActorsTab) {
        onOpenActorsTab(name);
      } else {
        onToast("warning", `未找到「${name}」的女优档案`);
      }
      return;
    }

    // Fetch just this actor on demand when clicked.
    const token = runTokenRef.current;
    setLookupMap((prev) => ({
      ...prev,
      [name]: { status: "loading", results: [] },
    }));
    try {
      const list = await fetchOne(name);
      if (runTokenRef.current !== token) return;
      setLookupMap((prev) => ({
        ...prev,
        [name]: { status: "done", results: list },
      }));
      const best = pickBestMatch(name, list);
      if (best) {
        setSelected({ provider: best.provider, id: best.id, name: best.name });
      } else {
        onToast("warning", `未找到「${name}」的档案，可再次点击跳转到女优查询`);
      }
    } catch (err) {
      if (runTokenRef.current !== token) return;
      const msg = err instanceof Error ? err.message : String(err);
      setLookupMap((prev) => ({
        ...prev,
        [name]: { status: "error", results: [], error: msg },
      }));
      onToast("danger", `查询「${name}」失败：${msg}`);
    }
  };

  const doneCount = uniqueActors.filter((n) => lookupMap[n]?.status === "done").length;
  const remainingCount = uniqueActors.length - doneCount;

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="text-xs font-semibold text-default-500">演员</span>
          {winner && (
            <Chip size="sm" variant="flat" color="secondary" className="h-5 text-[11px]">
              演员 ← {winner}
            </Chip>
          )}
        </div>

        {uniqueActors.length > 0 && remainingCount > 0 && (
          <Button
            size="sm"
            variant="flat"
            color="secondary"
            className="h-6 min-w-0 px-2.5 text-[11px]"
            isLoading={batchLoading}
            startContent={!batchLoading ? <Users className="w-3 h-3" /> : undefined}
            onPress={handleLoadAll}
          >
            {batchLoading
              ? `加载中 ${doneCount}/${uniqueActors.length}`
              : `加载女优头像 (${remainingCount})`}
          </Button>
        )}
      </div>

      {uniqueActors.length === 0 ? (
        <span className="text-xs text-default-400">无演员信息</span>
      ) : (
        <div className="flex flex-wrap gap-2">
          {uniqueActors.map((name) => {
            const state = lookupMap[name];
            const isLoading = state?.status === "loading";
            const isDone = state?.status === "done";
            const isError = state?.status === "error";
            const best = isDone ? pickBestMatch(name, state.results) : null;
            const firstImg = best?.images?.find((u) => u?.trim());
            const avatarUrl = best
              ? firstImg
                ? buildActorImageURL(best.provider, best.id, firstImg)
                : buildActorImageURL(best.provider, best.id)
              : "";
            const avatarFailed = !avatarUrl || !!failedAvatars[avatarUrl];

            const tooltipText = isLoading
              ? "正在查询女优档案..."
              : best
                ? `来自 ${best.provider} · 点击查看详情`
                : isDone
                  ? "未匹配到档案 · 点击前往女优查询"
                  : isError
                    ? `查询失败：${state.error || "未知错误"} · 点击重试`
                    : "点击查询该女优详情";

            return (
              <Tooltip key={name} content={tooltipText} delay={400}>
                <button
                  type="button"
                  onClick={() => handleActorClick(name)}
                  className={`group inline-flex items-center gap-2 rounded-full pl-1 pr-3 py-1 border text-xs font-medium transition cursor-pointer ${
                    best
                      ? "bg-secondary/10 border-secondary/35 text-foreground hover:bg-secondary/20"
                      : isError
                        ? "bg-danger/5 border-danger/30 text-danger hover:bg-danger/10"
                        : "bg-default-100/80 border-default-200/80 text-default-700 hover:border-secondary/40 hover:bg-secondary/10"
                  }`}
                >
                  <span className="w-7 h-7 rounded-full overflow-hidden bg-default-200/80 flex items-center justify-center shrink-0">
                    {isLoading ? (
                      <Spinner size="sm" color="secondary" classNames={{ wrapper: "w-3.5 h-3.5" }} />
                    ) : best && !avatarFailed ? (
                      <img
                        src={avatarUrl}
                        alt={name}
                        loading="lazy"
                        className="w-full h-full object-cover object-top"
                        onError={() =>
                          setFailedAvatars((prev) => ({ ...prev, [avatarUrl]: true }))
                        }
                      />
                    ) : (
                      <User className="w-3.5 h-3.5 text-default-500" />
                    )}
                  </span>
                  <span>{name}</span>
                  {best && (
                    <span className="text-[10px] text-default-500 group-hover:text-secondary">
                      {best.provider}
                    </span>
                  )}
                </button>
              </Tooltip>
            );
          })}
        </div>
      )}

      <ActorDetailModal
        actor={selected}
        isOpen={!!selected}
        onClose={() => setSelected(null)}
        onSearchInTab={onOpenActorsTab}
        onToast={onToast}
      />
    </div>
  );
};
