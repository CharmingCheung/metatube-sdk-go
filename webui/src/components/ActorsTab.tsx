import React, { useCallback, useEffect, useState } from "react";
import {
  Button,
  Card,
  CardBody,
  Chip,
  Input,
  Spinner,
} from "@heroui/react";
import { Search, User, Users, X } from "lucide-react";
import { buildActorImageURL, getProviders, searchActors } from "../api";
import type { ActorSearchResult } from "../types";
import { ActorDetailModal, type ActorRef } from "./ActorDetailModal";

export interface ActorSeedQuery {
  text: string;
  seq: number;
}

interface ActorsTabProps {
  initialQuery?: ActorSeedQuery | null;
  onToast: (kind: "success" | "danger" | "warning", message: string) => void;
}

export const ActorsTab: React.FC<ActorsTabProps> = ({ initialQuery, onToast }) => {
  const [query, setQuery] = useState("");
  const [provider, setProvider] = useState<string>("");
  const [actorProviders, setActorProviders] = useState<string[]>([]);
  const [results, setResults] = useState<ActorSearchResult[]>([]);
  const [loading, setLoading] = useState(false);
  const [searched, setSearched] = useState(false);
  const [lastQuery, setLastQuery] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [failedImages, setFailedImages] = useState<Record<string, boolean>>({});
  const [selected, setSelected] = useState<ActorRef | null>(null);

  useEffect(() => {
    let cancelled = false;
    getProviders()
      .then((data) => {
        if (cancelled) return;
        const names = Object.keys(data?.actor_providers || {}).sort((a, b) =>
          a.localeCompare(b)
        );
        setActorProviders(names);
      })
      .catch(() => {
        // Non-fatal: users can still search across all providers.
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const runSearch = useCallback(
    async (rawQuery: string, targetProvider: string) => {
      const clean = rawQuery.trim();
      if (!clean) {
        onToast("warning", "请输入女优姓名、别名或演员主页 URL");
        return;
      }
      setLoading(true);
      setError(null);
      setSearched(true);
      setLastQuery(clean);
      setFailedImages({});
      try {
        const list = await searchActors(clean, targetProvider || undefined, true);
        setResults(list);
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        setError(msg);
        setResults([]);
        onToast("danger", `搜索女优失败：${msg}`);
      } finally {
        setLoading(false);
      }
    },
    [onToast]
  );

  useEffect(() => {
    if (initialQuery && initialQuery.text.trim()) {
      setQuery(initialQuery.text);
      setProvider("");
      runSearch(initialQuery.text, "");
    }
  }, [initialQuery, runSearch]);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    runSearch(query, provider);
  };

  const handleClear = () => {
    setQuery("");
    setResults([]);
    setSearched(false);
    setLastQuery("");
    setError(null);
  };

  return (
    <div className="space-y-5">
      <Card className="border border-default-200/70 shadow-sm">
        <CardBody className="p-4 sm:p-5 space-y-3.5">
          <form onSubmit={handleSubmit} className="flex flex-col sm:flex-row gap-2.5">
            <Input
              value={query}
              onValueChange={setQuery}
              placeholder="输入女优姓名、别名，或粘贴演员主页 URL（例如：三上悠亜 / 河北彩花）"
              size="md"
              variant="bordered"
              className="flex-1"
              startContent={<Search className="w-4 h-4 text-default-400" />}
              endContent={
                query ? (
                  <button
                    type="button"
                    onClick={handleClear}
                    className="text-default-400 hover:text-default-600 cursor-pointer"
                    aria-label="清空"
                  >
                    <X className="w-4 h-4" />
                  </button>
                ) : null
              }
            />
            <Button
              type="submit"
              color="primary"
              isLoading={loading}
              startContent={!loading ? <Search className="w-4 h-4" /> : undefined}
              className="sm:px-6 font-medium"
            >
              搜索女优
            </Button>
          </form>

          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            <span className="text-default-500 mr-1">来源筛选：</span>
            <Chip
              size="sm"
              variant={provider === "" ? "solid" : "flat"}
              color={provider === "" ? "secondary" : "default"}
              className="cursor-pointer"
              onClick={() => {
                setProvider("");
                if (searched && query.trim()) runSearch(query, "");
              }}
            >
              全部源
            </Chip>
            {actorProviders.map((name) => (
              <Chip
                key={name}
                size="sm"
                variant={provider === name ? "solid" : "flat"}
                color={provider === name ? "secondary" : "default"}
                className="cursor-pointer"
                onClick={() => {
                  setProvider(name);
                  if (searched && query.trim()) runSearch(query, name);
                }}
              >
                {name}
              </Chip>
            ))}
          </div>
        </CardBody>
      </Card>

      {loading ? (
        <div className="py-20 flex flex-col items-center gap-3">
          <Spinner size="lg" color="secondary" />
          <p className="text-sm text-default-500">
            正在{provider ? `从 ${provider}` : "跨全部演员源"}搜索「{lastQuery}」...
          </p>
        </div>
      ) : error ? (
        <Card className="border border-danger/30 bg-danger/5">
          <CardBody className="py-10 text-center space-y-2">
            <p className="text-sm text-danger font-medium">查询失败：{error}</p>
            <p className="text-xs text-default-500">
              可尝试切换单个来源或稍后重试。
            </p>
          </CardBody>
        </Card>
      ) : !searched ? (
        <Card className="border border-default-200/70 border-dashed bg-content1/50">
          <CardBody className="py-16 flex flex-col items-center gap-2.5 text-center">
            <div className="w-12 h-12 rounded-2xl bg-secondary/10 text-secondary flex items-center justify-center">
              <Users className="w-6 h-6" />
            </div>
            <p className="text-sm font-medium text-foreground">女优档案与头像查询</p>
            <p className="text-xs text-default-500 max-w-md">
              直接调用后端 <span className="font-mono">/v1/actors/search</span>，支持姓名、别名与主页 URL，点击任意卡片可查看完整照片相册与档案。
            </p>
          </CardBody>
        </Card>
      ) : results.length === 0 ? (
        <Card className="border border-default-200/70">
          <CardBody className="py-14 text-center space-y-1.5">
            <p className="text-sm font-medium text-default-600">
              未找到与「{lastQuery}」匹配的女优
            </p>
            <p className="text-xs text-default-400">
              可尝试使用日文原名/假名，或切换「全部源」搜索。
            </p>
          </CardBody>
        </Card>
      ) : (
        <div className="space-y-3">
          <div className="flex items-center justify-between text-xs text-default-500 px-0.5">
            <span>
              共找到 <strong className="text-foreground">{results.length}</strong> 条匹配结果（点击卡片查看详情）
            </span>
          </div>
          <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 gap-3.5">
            {results.map((item) => {
              const cardKey = `${item.provider}:${item.id}`;
              const firstImg = item.images?.find((u) => u?.trim());
              const imgUrl = firstImg
                ? buildActorImageURL(item.provider, item.id, firstImg)
                : buildActorImageURL(item.provider, item.id);
              const imgFailed = !!failedImages[cardKey];

              return (
                <Card
                  key={cardKey}
                  isPressable
                  onPress={() =>
                    setSelected({
                      provider: item.provider,
                      id: item.id,
                      name: item.name,
                    })
                  }
                  className="border border-default-200/70 hover:border-secondary/60 transition overflow-hidden"
                >
                  <div className="aspect-[3/4] w-full bg-default-100 relative overflow-hidden flex items-center justify-center">
                    {!imgFailed ? (
                      <img
                        src={imgUrl}
                        alt={item.name}
                        loading="lazy"
                        className="w-full h-full object-cover object-top"
                        onError={() =>
                          setFailedImages((prev) => ({ ...prev, [cardKey]: true }))
                        }
                      />
                    ) : (
                      <User className="w-10 h-10 text-default-400" />
                    )}
                    <div className="absolute top-2 left-2">
                      <Chip
                        size="sm"
                        variant="solid"
                        color="secondary"
                        className="h-5 text-[10px] bg-black/65 text-white backdrop-blur-sm"
                      >
                        {item.provider}
                      </Chip>
                    </div>
                  </div>
                  <CardBody className="p-2.5 text-left space-y-1">
                    <p className="text-sm font-semibold truncate">{item.name}</p>
                    {item.aliases && item.aliases.length > 0 ? (
                      <p className="text-[11px] text-default-500 truncate">
                        {item.aliases.join(" / ")}
                      </p>
                    ) : (
                      <p className="text-[11px] text-default-400 font-mono truncate">
                        {item.id}
                      </p>
                    )}
                  </CardBody>
                </Card>
              );
            })}
          </div>
        </div>
      )}

      <ActorDetailModal
        actor={selected}
        isOpen={!!selected}
        onClose={() => setSelected(null)}
        onToast={onToast}
      />
    </div>
  );
};
