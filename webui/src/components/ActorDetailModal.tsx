import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  Button,
  Chip,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
  Spinner,
} from "@heroui/react";
import { ExternalLink, RefreshCw, Search, User } from "lucide-react";
import { buildActorImageURL, getActorInfo } from "../api";
import type { ActorInfo } from "../types";

export interface ActorRef {
  provider: string;
  id: string;
  name?: string;
}

interface ActorDetailModalProps {
  actor: ActorRef | null;
  isOpen: boolean;
  onClose: () => void;
  onSearchInTab?: (name: string) => void;
  onToast?: (kind: "success" | "danger" | "warning", message: string) => void;
}

function formatDate(raw?: string): string {
  if (!raw) return "";
  const trimmed = raw.trim();
  if (!trimmed || trimmed.startsWith("0001-01-01")) return "";
  return trimmed.slice(0, 10);
}

export const ActorDetailModal: React.FC<ActorDetailModalProps> = ({
  actor,
  isOpen,
  onClose,
  onSearchInTab,
  onToast,
}) => {
  const [info, setInfo] = useState<ActorInfo | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [selectedIdx, setSelectedIdx] = useState(0);
  const [failedImages, setFailedImages] = useState<Record<string, boolean>>({});

  const load = useCallback(
    async (lazy: boolean) => {
      if (!actor) return;
      setLoading(true);
      setError(null);
      try {
        const data = await getActorInfo(actor.provider, actor.id, lazy);
        setInfo(data);
        setSelectedIdx(0);
        setFailedImages({});
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        setError(msg);
        onToast?.("danger", `获取女优详情失败：${msg}`);
      } finally {
        setLoading(false);
      }
    },
    [actor, onToast]
  );

  useEffect(() => {
    if (isOpen && actor) {
      setInfo(null);
      setSelectedIdx(0);
      setFailedImages({});
      load(true);
    }
  }, [isOpen, actor, load]);

  const images = useMemo(() => {
    const raw = info?.images || [];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const u of raw) {
      const clean = u?.trim();
      if (clean && !seen.has(clean)) {
        seen.add(clean);
        out.push(clean);
      }
    }
    return out;
  }, [info]);

  const activeRawUrl = images[selectedIdx];
  const activeProxyUrl =
    info && activeRawUrl
      ? buildActorImageURL(info.provider, info.id, activeRawUrl)
      : info
        ? buildActorImageURL(info.provider, info.id)
        : "";
  const activeFailed = activeProxyUrl ? !!failedImages[activeProxyUrl] : true;

  const displayName = info?.name || actor?.name || actor?.id || "女优详情";

  const facts = useMemo(() => {
    if (!info) return [];
    const birthday = formatDate(info.birthday);
    const debut = formatDate(info.debut_date);
    return [
      { label: "生日", value: birthday },
      { label: "出道日期", value: debut },
      { label: "身高", value: info.height && info.height > 0 ? `${info.height} cm` : "" },
      { label: "罩杯", value: info.cup_size || "" },
      { label: "三围", value: info.measurements || "" },
      { label: "血型", value: info.blood_type || "" },
      { label: "国籍/地区", value: info.nationality || "" },
      { label: "爱好", value: info.hobby || "" },
      { label: "特长", value: info.skill || "" },
    ].filter((item) => item.value);
  }, [info]);

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      size="3xl"
      scrollBehavior="inside"
      backdrop="blur"
    >
      <ModalContent>
        <ModalHeader className="flex items-center justify-between gap-2 pr-10">
          <div className="flex items-center gap-2 min-w-0">
            <span className="truncate font-bold">{displayName}</span>
            {actor && (
              <Chip size="sm" variant="flat" color="secondary">
                {actor.provider}
              </Chip>
            )}
          </div>
          {actor && (
            <Button
              size="sm"
              variant="flat"
              isLoading={loading}
              startContent={!loading ? <RefreshCw className="w-3.5 h-3.5" /> : undefined}
              onPress={() => load(false)}
            >
              强制刷新
            </Button>
          )}
        </ModalHeader>

        <ModalBody className="pb-4">
          {loading && !info ? (
            <div className="py-16 flex flex-col items-center gap-3">
              <Spinner size="lg" color="secondary" />
              <p className="text-xs text-default-500">正在加载女优档案...</p>
            </div>
          ) : error && !info ? (
            <div className="py-12 text-center space-y-2">
              <p className="text-sm text-danger">{error}</p>
              <Button size="sm" variant="flat" onPress={() => load(false)}>
                重试
              </Button>
            </div>
          ) : info ? (
            <div className="grid grid-cols-1 md:grid-cols-12 gap-5">
              {/* Photo column */}
              <div className="md:col-span-5 space-y-2.5">
                <div className="aspect-[3/4] w-full rounded-xl overflow-hidden bg-default-100 border border-default-200/70 flex items-center justify-center">
                  {!activeFailed && activeProxyUrl ? (
                    <img
                      key={activeProxyUrl}
                      src={activeProxyUrl}
                      alt={displayName}
                      className="w-full h-full object-cover object-top"
                      onError={() =>
                        setFailedImages((prev) => ({ ...prev, [activeProxyUrl]: true }))
                      }
                    />
                  ) : (
                    <div className="flex flex-col items-center gap-2 text-default-400">
                      <User className="w-12 h-12" />
                      <span className="text-xs">暂无可用照片</span>
                    </div>
                  )}
                </div>

                {images.length > 1 && (
                  <div className="grid grid-cols-5 gap-1.5">
                    {images.map((u, idx) => {
                      const thumbUrl = buildActorImageURL(info.provider, info.id, u);
                      const isSelected = idx === selectedIdx;
                      return (
                        <button
                          key={u}
                          type="button"
                          onClick={() => setSelectedIdx(idx)}
                          className={`aspect-square rounded-lg overflow-hidden border-2 transition cursor-pointer bg-default-100 ${
                            isSelected
                              ? "border-secondary ring-1 ring-secondary/40"
                              : "border-transparent opacity-75 hover:opacity-100"
                          }`}
                        >
                          <img
                            src={thumbUrl}
                            alt={`${displayName} ${idx + 1}`}
                            loading="lazy"
                            className="w-full h-full object-cover object-top"
                          />
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>

              {/* Info column */}
              <div className="md:col-span-7 space-y-4">
                <div className="text-xs text-default-500 font-mono break-all">
                  ID: {info.id}
                </div>

                {info.aliases && info.aliases.length > 0 && (
                  <div className="space-y-1.5">
                    <p className="text-xs font-semibold text-default-500">别名 / 曾用名</p>
                    <div className="flex flex-wrap gap-1.5">
                      {info.aliases.map((alias) => (
                        <Chip key={alias} size="sm" variant="flat">
                          {alias}
                        </Chip>
                      ))}
                    </div>
                  </div>
                )}

                {facts.length > 0 && (
                  <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
                    {facts.map((f) => (
                      <div
                        key={f.label}
                        className="rounded-lg bg-default-100/70 border border-default-200/60 px-2.5 py-2"
                      >
                        <p className="text-[11px] text-default-500">{f.label}</p>
                        <p className="text-xs font-medium text-foreground mt-0.5 break-words">
                          {f.value}
                        </p>
                      </div>
                    ))}
                  </div>
                )}

                {info.summary && (
                  <div className="space-y-1.5">
                    <p className="text-xs font-semibold text-default-500">简介</p>
                    <p className="text-sm text-default-700 leading-relaxed bg-default-100/70 p-3 rounded-xl border border-default-200/60 whitespace-pre-wrap">
                      {info.summary}
                    </p>
                  </div>
                )}

                {!facts.length && !info.summary && !(info.aliases && info.aliases.length) && (
                  <p className="text-xs text-default-400">
                    该来源仅提供了头像/基础索引，未包含更多文字档案。
                  </p>
                )}
              </div>
            </div>
          ) : null}
        </ModalBody>

        <ModalFooter className="flex items-center justify-between">
          <div>
            {onSearchInTab && info?.name && (
              <Button
                size="sm"
                variant="flat"
                color="secondary"
                startContent={<Search className="w-3.5 h-3.5" />}
                onPress={() => {
                  onClose();
                  onSearchInTab(info.name);
                }}
              >
                在女优查询中搜索全部源
              </Button>
            )}
          </div>
          <div className="flex items-center gap-2">
            {info?.homepage && (
              <Button
                as="a"
                href={info.homepage}
                target="_blank"
                rel="noreferrer"
                size="sm"
                variant="bordered"
                endContent={<ExternalLink className="w-3.5 h-3.5" />}
              >
                打开源页面
              </Button>
            )}
            <Button size="sm" color="primary" variant="flat" onPress={onClose}>
              关闭
            </Button>
          </div>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
};
