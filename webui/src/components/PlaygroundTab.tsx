import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  Button,
  Card,
  CardBody,
  CardHeader,
  Chip,
  Divider,
  Input,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
  Progress,
  Spinner,
  Switch,
  Tab,
  Tabs,
  Tooltip,
  useDisclosure,
} from "@heroui/react";
import {
  Activity,
  AlertTriangle,
  BookmarkPlus,
  CheckCircle2,
  Clock,
  Eye,
  Image as ImageIcon,
  Layers,
  Play,
  Radio,
  Search,
  ShieldAlert,
  SkipForward,
  Sparkles,
  Square,
  Terminal,
  XCircle,
} from "lucide-react";
import { applyDebugRule, buildImageProxyURL, runFusionDebugStream } from "../api";
import type {
  FieldTrace,
  FusionConfig,
  FusionTrace,
  ImageProbeResult,
  MovieInfo,
  ProgressEvent,
  ProviderMeta,
  ProviderTrace,
  RoutingKey,
  RoutingRule,
  ScheduledProvider,
} from "../types";

interface PlaygroundTabProps {
  config: FusionConfig;
  providers: ProviderMeta[];
  initialQuery?: string;
  onConfigChanged: () => Promise<void>;
  onToast: (kind: "success" | "danger" | "warning", message: string) => void;
}

interface LiveLogEntry {
  id: number;
  elapsedMs: number;
  level: "info" | "success" | "warning" | "danger";
  text: string;
}

interface LiveState {
  phase: "idle" | "routing" | "fetching" | "fallback" | "probing_images" | "done" | "error";
  phaseText: string;
  routingKey?: RoutingKey;
  matchedRule?: RoutingRule;
  usedColdStartProbe: boolean;
  usedFallbackProbe: boolean;
  ruleAction: string;
  scheduled: ScheduledProvider[];
  runningSet: string[];
  providerResults: Record<string, ProviderTrace>;
  skipped: ProviderTrace[];
  providersDone: number;
  providersTotal: number;
  merged?: MovieInfo;
  fieldTraces?: Record<string, FieldTrace>;
  imageProbes: ImageProbeResult[];
  imageProbesDone: number;
  imageProbesTotal: number;
  totalDurationMs?: number;
  logs: LiveLogEntry[];
}

const INITIAL_LIVE: LiveState = {
  phase: "idle",
  phaseText: "",
  usedColdStartProbe: false,
  usedFallbackProbe: false,
  ruleAction: "none",
  scheduled: [],
  runningSet: [],
  providerResults: {},
  skipped: [],
  providersDone: 0,
  providersTotal: 0,
  imageProbes: [],
  imageProbesDone: 0,
  imageProbesTotal: 0,
  logs: [],
};

const QUICK_SAMPLES = ["LUXU-1843", "ABW-123", "300MIUM-1024", "SSIS-001", "FC2-4000000", "010123-001"];

const FIELD_LABELS: Record<string, string> = {
  title: "标题",
  summary: "剧情简介",
  actors: "演员",
  cover: "封面图",
  thumb: "缩略图",
  genres: "标签/分类",
  maker: "片商",
  label: "发行商",
  series: "系列",
  director: "导演",
  score: "评分",
  runtime: "时长(分)",
  release_date: "发行日期",
  preview_images: "剧照",
  preview_video: "预告片",
  homepage: "源链接",
};

const STATUS_META: Record<
  string,
  { label: string; color: "success" | "danger" | "warning" | "default" | "primary" }
> = {
  running: { label: "请求中", color: "primary" },
  hit: { label: "命中", color: "success" },
  miss: { label: "未搜到", color: "default" },
  cooldown: { label: "冷却中", color: "warning" },
  error: { label: "报错", color: "danger" },
  skipped_format: { label: "格式过滤", color: "default" },
  skipped_rule: { label: "规则跳过", color: "default" },
  disabled: { label: "已禁用", color: "default" },
};

const RULE_ACTION_META: Record<
  string,
  { label: string; color: "success" | "primary" | "warning" | "secondary" | "default" }
> = {
  matched: { label: "命中已有规则", color: "primary" },
  auto_created: { label: "冷启动自动入库", color: "success" },
  auto_updated: { label: "已更新规则", color: "success" },
  cold_start_dry_run: { label: "冷启动试跑（未入库）", color: "warning" },
  none: { label: "待判定", color: "default" },
};

function fmtSec(ms: number): string {
  return `${(ms / 1000).toFixed(2)}s`;
}

function summarizeProviderHit(pt: ProviderTrace): string {
  if (!pt.info) return "命中";
  const parts: string[] = [];
  if (pt.info.actors?.length) parts.push(`演员: ${pt.info.actors.slice(0, 2).join("、")}`);
  if (pt.info.summary) parts.push(`简介 ${pt.info.summary.length}字`);
  if (pt.info.cover_url) parts.push("有封面");
  return parts.length ? parts.join(" · ") : "命中基础元数据";
}

export const PlaygroundTab: React.FC<PlaygroundTabProps> = ({
  config,
  initialQuery,
  onConfigChanged,
  onToast,
}) => {
  const [query, setQuery] = useState(initialQuery || "");
  const [skipCache, setSkipCache] = useState(true);
  const [probeImages, setProbeImages] = useState(true);
  const [applyAutoLearn, setApplyAutoLearn] = useState(false);
  const [running, setRunning] = useState(false);
  const [elapsedTickMs, setElapsedTickMs] = useState(0);
  const [live, setLive] = useState<LiveState>(INITIAL_LIVE);
  const [finalTrace, setFinalTrace] = useState<FusionTrace | null>(null);
  const [statusFilter, setStatusFilter] = useState<string>("all");
  const [savingRule, setSavingRule] = useState(false);
  const [showLogs, setShowLogs] = useState(true);
  const [inspectProvider, setInspectProvider] = useState<ProviderTrace | null>(null);

  const abortRef = useRef<AbortController | null>(null);
  const startTimeRef = useRef<number>(0);
  const logSeqRef = useRef<number>(1);
  const { isOpen, onOpen, onClose } = useDisclosure();

  useEffect(() => {
    if (initialQuery) setQuery(initialQuery);
  }, [initialQuery]);

  // Smooth live elapsed timer while a debug run is active.
  useEffect(() => {
    if (!running) return;
    const id = window.setInterval(() => {
      setElapsedTickMs(Date.now() - startTimeRef.current);
    }, 100);
    return () => window.clearInterval(id);
  }, [running]);

  // Clean up on unmount.
  useEffect(() => {
    return () => {
      abortRef.current?.abort();
    };
  }, []);

  const handleStop = () => {
    abortRef.current?.abort();
    abortRef.current = null;
    setRunning(false);
    setLive((prev) => ({
      ...prev,
      phase: "done",
      phaseText: "已手动停止当前调试任务",
      runningSet: [],
      logs: [
        ...prev.logs,
        {
          id: logSeqRef.current++,
          elapsedMs: Date.now() - startTimeRef.current,
          level: "warning",
          text: "用户手动中止了流式调试任务",
        },
      ],
    }));
  };

  const handleRun = async (overrideQuery?: string) => {
    const q = (overrideQuery ?? query).trim();
    if (!q) {
      onToast("warning", "请输入番号、片名或影片详情 URL");
      return;
    }
    if (overrideQuery !== undefined) {
      setQuery(overrideQuery);
    }

    // Abort any previous in-flight run.
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;

    startTimeRef.current = Date.now();
    setElapsedTickMs(0);
    setFinalTrace(null);
    setStatusFilter("all");
    setRunning(true);
    setLive({
      ...INITIAL_LIVE,
      phase: "routing",
      phaseText: `正在解析 "${q}" 并匹配路由规则...`,
      logs: [
        {
          id: logSeqRef.current++,
          elapsedMs: 0,
          level: "info",
          text: `提交调试任务：${q}（跳过缓存=${skipCache ? "是" : "否"}，图片探活=${
            probeImages ? "是" : "否"
          }）`,
        },
      ],
    });

    let shouldRefreshConfig = false;

    try {
      await runFusionDebugStream(
        {
          query: q,
          skip_cache: skipCache,
          probe_images: probeImages,
          apply_auto_learn: applyAutoLearn,
        },
        (ev: ProgressEvent) => {
          setLive((prev) => {
            const nextLogs = [...prev.logs];
            const pushLog = (level: LiveLogEntry["level"], text: string) => {
              nextLogs.push({
                id: logSeqRef.current++,
                elapsedMs: ev.elapsed_ms ?? Date.now() - startTimeRef.current,
                level,
                text,
              });
            };

            switch (ev.type) {
              case "start":
                return {
                  ...prev,
                  phase: "routing",
                  phaseText: ev.message || prev.phaseText,
                };

              case "routing": {
                const sched = ev.scheduled || [];
                const skipped = ev.skipped || [];
                pushLog(
                  "info",
                  ev.message ||
                    `已调度 ${sched.length} 个平台，跳过 ${skipped.length} 个无关平台`
                );
                return {
                  ...prev,
                  phase: "fetching",
                  phaseText:
                    sched.length > 0
                      ? `正在并发查询 ${sched.length} 个平台 (0/${sched.length})...`
                      : "没有可查询的候选平台",
                  routingKey: ev.routing_key,
                  matchedRule: ev.matched_rule,
                  usedColdStartProbe: !!ev.used_cold_start_probe,
                  ruleAction: ev.matched_rule ? "matched" : "cold_start_dry_run",
                  scheduled: sched,
                  runningSet: sched.map((s) => s.provider),
                  skipped,
                  providersDone: 0,
                  providersTotal: sched.length,
                  logs: nextLogs,
                };
              }

              case "fallback_start": {
                const extra = ev.scheduled || [];
                pushLog("warning", ev.message || `规则未命中，启动兜底探测 (+${extra.length} 平台)`);
                const mergedSched = [...prev.scheduled, ...extra];
                return {
                  ...prev,
                  phase: "fallback",
                  usedFallbackProbe: true,
                  phaseText: `规则内平台均未命中，正在兜底探测追加的 ${extra.length} 个平台...`,
                  scheduled: mergedSched,
                  runningSet: [...prev.runningSet, ...extra.map((s) => s.provider)],
                  skipped: prev.skipped.filter(
                    (sk) => !extra.some((e) => e.provider === sk.provider)
                  ),
                  providersTotal: prev.providersTotal + extra.length,
                  logs: nextLogs,
                };
              }

              case "provider_done": {
                const pt = ev.provider;
                if (!pt) return prev;
                const nextResults = { ...prev.providerResults, [pt.provider]: pt };
                const nextRunning = prev.runningSet.filter((p) => p !== pt.provider);
                const doneCount = Object.keys(nextResults).length;
                const totalCount = Math.max(prev.providersTotal, doneCount);

                if (pt.status === "hit") {
                  const qNote = pt.query_used ? ` [查: ${pt.query_used}]` : "";
                  pushLog(
                    "success",
                    `✅ ${pt.provider} 命中 (${pt.duration_ms}ms)${qNote} · ${summarizeProviderHit(pt)}`
                  );
                } else if (pt.status === "cooldown") {
                  pushLog("warning", `⏳ ${pt.provider} 冷却中 · ${pt.reason || ""}`);
                } else if (pt.status === "error") {
                  pushLog("danger", `⚠️ ${pt.provider} 报错 (${pt.duration_ms}ms) · ${pt.reason || ""}`);
                } else {
                  pushLog("info", `— ${pt.provider} 未搜到 (${pt.duration_ms}ms)`);
                }

                return {
                  ...prev,
                  providerResults: nextResults,
                  runningSet: nextRunning,
                  providersDone: doneCount,
                  providersTotal: totalCount,
                  phaseText:
                    nextRunning.length > 0
                      ? `平台抓取进度：${doneCount}/${totalCount} 完成（剩余：${nextRunning
                          .slice(0, 3)
                          .join("、")}${nextRunning.length > 3 ? "…" : ""}）`
                      : `全部 ${totalCount} 个平台抓取完毕，正在执行字段融合...`,
                  logs: nextLogs,
                };
              }

              case "merged": {
                if (ev.rule_action === "auto_created" || ev.rule_action === "auto_updated") {
                  shouldRefreshConfig = true;
                  pushLog("success", `📌 自动学习规则已入库 (${ev.matched_rule?.pattern || ""})`);
                }
                pushLog("success", ev.message || "字段融合完成");
                return {
                  ...prev,
                  phase: probeImages ? "probing_images" : "done",
                  phaseText: probeImages
                    ? "字段融合完成，正在逐张探活封面与缩略图可用性..."
                    : "字段融合完成",
                  merged: ev.merged,
                  fieldTraces: ev.field_traces,
                  ruleAction: ev.rule_action || prev.ruleAction,
                  matchedRule: ev.matched_rule || prev.matchedRule,
                  logs: nextLogs,
                };
              }

              case "image_probe": {
                const pr = ev.image_probe;
                if (!pr) return prev;
                const nextProbes = [...prev.imageProbes, pr];
                const done = ev.completed || nextProbes.length;
                const total = Math.max(ev.total || done, done);
                if (pr.status === "ok") {
                  pushLog(
                    "success",
                    `🖼️ [${pr.target}] ${pr.provider} 可用 (${pr.width}×${pr.height}, ${Math.round(
                      (pr.bytes || 0) / 1024
                    )}KB)${pr.selected ? " · 已选用" : ""}`
                  );
                } else {
                  pushLog(
                    "warning",
                    `🖼️ [${pr.target}] ${pr.provider} ${pr.status} · ${pr.error || "自动回退下一候选"}`
                  );
                }
                return {
                  ...prev,
                  phase: "probing_images",
                  phaseText: `图片探活进度：${done}/${total}（最新：${pr.provider} ${pr.status}）`,
                  imageProbes: nextProbes,
                  imageProbesDone: done,
                  imageProbesTotal: total,
                  logs: nextLogs,
                };
              }

              case "complete": {
                const tr = ev.trace;
                if (tr) {
                  setFinalTrace(tr);
                  if (tr.rule_action === "auto_created" || tr.rule_action === "auto_updated") {
                    shouldRefreshConfig = true;
                  }
                }
                pushLog("success", ev.message || "调试任务全部完成");
                return {
                  ...prev,
                  phase: "done",
                  phaseText: `调试完成 · 总耗时 ${fmtSec(tr?.total_duration_ms ?? ev.elapsed_ms)}`,
                  runningSet: [],
                  merged: tr?.merged ?? prev.merged,
                  fieldTraces: tr?.field_traces ?? prev.fieldTraces,
                  imageProbes: tr?.image_probes ?? prev.imageProbes,
                  ruleAction: tr?.rule_action ?? prev.ruleAction,
                  matchedRule: tr?.matched_rule ?? prev.matchedRule,
                  totalDurationMs: tr?.total_duration_ms ?? ev.elapsed_ms,
                  logs: nextLogs,
                };
              }

              case "error": {
                pushLog("danger", `执行异常：${ev.message || "未知错误"}`);
                return {
                  ...prev,
                  phase: "error",
                  phaseText: `执行失败：${ev.message || "未知错误"}`,
                  runningSet: [],
                  logs: nextLogs,
                };
              }

              default:
                return prev;
            }
          });
        },
        controller.signal
      );

      if (shouldRefreshConfig) {
        await onConfigChanged();
      }
    } catch (err) {
      if ((err as Error)?.name === "AbortError") {
        return;
      }
      const msg = err instanceof Error ? err.message : String(err);
      onToast("danger", `调试请求失败：${msg}`);
      setLive((prev) => ({
        ...prev,
        phase: "error",
        phaseText: `请求失败：${msg}`,
        runningSet: [],
        logs: [
          ...prev.logs,
          {
            id: logSeqRef.current++,
            elapsedMs: Date.now() - startTimeRef.current,
            level: "danger",
            text: `连接中断或报错：${msg}`,
          },
        ],
      }));
    } finally {
      setRunning(false);
    }
  };

  // Build unified live provider rows (running + finished + skipped).
  const allProviderRows = useMemo(() => {
    if (finalTrace && !running) {
      return finalTrace.providers;
    }
    const rows: ProviderTrace[] = [];
    for (const sp of live.scheduled) {
      const done = live.providerResults[sp.provider];
      if (done) {
        rows.push(done);
      } else {
        rows.push({
          provider: sp.provider,
          group: sp.group,
          status: "running",
          reason: "正在请求目标平台...",
          duration_ms: 0,
        });
      }
    }
    for (const sk of live.skipped) {
      rows.push(sk);
    }
    return rows;
  }, [finalTrace, running, live.scheduled, live.providerResults, live.skipped]);

  const hitProviders = useMemo(
    () => allProviderRows.filter((p) => p.status === "hit"),
    [allProviderRows]
  );

  const filteredProviders = useMemo(() => {
    if (statusFilter === "all") return allProviderRows;
    if (statusFilter === "skipped") {
      return allProviderRows.filter(
        (p) =>
          p.status === "skipped_rule" ||
          p.status === "skipped_format" ||
          p.status === "disabled"
      );
    }
    return allProviderRows.filter((p) => p.status === statusFilter);
  }, [allProviderRows, statusFilter]);

  const statusCounts = useMemo(() => {
    return {
      all: allProviderRows.length,
      running: allProviderRows.filter((p) => p.status === "running").length,
      hit: allProviderRows.filter((p) => p.status === "hit").length,
      miss: allProviderRows.filter((p) => p.status === "miss").length,
      cooldown: allProviderRows.filter((p) => p.status === "cooldown").length,
      error: allProviderRows.filter((p) => p.status === "error").length,
      skipped: allProviderRows.filter(
        (p) =>
          p.status === "skipped_rule" ||
          p.status === "skipped_format" ||
          p.status === "disabled"
      ).length,
    };
  }, [allProviderRows]);

  // Overall progress percentage (0 - 100).
  const progressValue = useMemo(() => {
    if (live.phase === "done") return 100;
    if (live.phase === "routing") return 8;
    if (live.phase === "fetching" || live.phase === "fallback") {
      if (live.providersTotal === 0) return 30;
      const weight = probeImages ? 75 : 95;
      return Math.min(weight, Math.round(10 + (live.providersDone / live.providersTotal) * (weight - 10)));
    }
    if (live.phase === "probing_images") {
      if (live.imageProbesTotal === 0) return 85;
      return Math.min(98, Math.round(78 + (live.imageProbesDone / live.imageProbesTotal) * 20));
    }
    return 0;
  }, [live, probeImages]);

  const handleApplyToRule = async () => {
    const rk = finalTrace?.routing_key || live.routingKey;
    if (!rk?.key) {
      onToast("warning", "未从当前输入提取出可入库的番号前缀/模式");
      return;
    }
    const official = hitProviders
      .filter((p) => p.group !== "community")
      .map((p) => p.provider);
    const community = hitProviders
      .filter((p) => p.group === "community")
      .map((p) => p.provider);
    if (official.length === 0 && community.length === 0) {
      onToast("warning", "当前没有命中的平台可入库");
      return;
    }
    const aliasSet = new Set<string>();
    const mainPrefix = rk.key.toUpperCase();
    for (const v of rk.variants || []) {
      const idx = v.indexOf("-");
      if (idx > 0) {
        const p = v.slice(0, idx).toUpperCase();
        if (p && p !== mainPrefix) aliasSet.add(p);
      }
    }
    const providerFormats: Record<string, string> = {};
    for (const hp of hitProviders) {
      if (hp.query_used) {
        const idx = hp.query_used.indexOf("-");
        if (idx > 0) {
          const p = hp.query_used.slice(0, idx).toUpperCase();
          if (p) {
            if (p !== mainPrefix) aliasSet.add(p);
            providerFormats[hp.provider] = p;
          }
        }
      }
    }
    const aliases = Array.from(aliasSet);

    setSavingRule(true);
    try {
      await applyDebugRule({
        pattern: rk.key,
        match_type: rk.match_type || "prefix",
        aliases: aliases.length ? aliases : undefined,
        provider_formats: aliases.length ? providerFormats : undefined,
        official,
        community,
        locked: true,
        note: `从调试台实测 ${rk.canonical_number} 一键入库`,
        sample_number: rk.canonical_number,
      });
      await onConfigChanged();
      onToast(
        "success",
        `已将规则 "${rk.key}"（官方 ${official.length} / 民间 ${community.length}）锁定并落盘`
      );
    } catch (err) {
      onToast("danger", `入库失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setSavingRule(false);
    }
  };

  const mergedMovie = finalTrace?.merged || live.merged;
  const fieldTraces = finalTrace?.field_traces || live.fieldTraces;
  const imageProbes = finalTrace?.image_probes || live.imageProbes;
  const routingKey = finalTrace?.routing_key || live.routingKey;
  const matchedRule = finalTrace?.matched_rule || live.matchedRule;
  const ruleAction = finalTrace?.rule_action || live.ruleAction;

  const selectedCoverProbe = useMemo(
    () => imageProbes?.find((p) => p.target === "cover" && p.selected),
    [imageProbes]
  );

  const previewCoverSrc = useMemo(() => {
    if (!mergedMovie) return "";
    if (selectedCoverProbe) {
      return buildImageProxyURL(
        "backdrop",
        selectedCoverProbe.provider,
        mergedMovie.id,
        selectedCoverProbe.url
      );
    }
    if (mergedMovie.cover_url) {
      const winner = fieldTraces?.cover?.winner || "fusion";
      return buildImageProxyURL("backdrop", winner, mergedMovie.id, mergedMovie.cover_url);
    }
    return "";
  }, [mergedMovie, selectedCoverProbe, fieldTraces]);

  const previewPosterSrc = useMemo(() => {
    if (!mergedMovie) return "";
    if (selectedCoverProbe) {
      return buildImageProxyURL(
        "primary",
        selectedCoverProbe.provider,
        mergedMovie.id,
        selectedCoverProbe.url
      );
    }
    if (mergedMovie.cover_url) {
      const winner = fieldTraces?.cover?.winner || "fusion";
      return buildImageProxyURL("primary", winner, mergedMovie.id, mergedMovie.cover_url);
    }
    return "";
  }, [mergedMovie, selectedCoverProbe, fieldTraces]);

  const fieldTraceList = useMemo(() => {
    if (!fieldTraces) return [];
    const preferredOrder = [
      "title",
      "actors",
      "summary",
      "cover",
      "thumb",
      "maker",
      "label",
      "series",
      "director",
      "genres",
      "release_date",
      "runtime",
      "score",
      "preview_images",
      "preview_video",
      "homepage",
    ];
    return preferredOrder.filter((k) => fieldTraces[k]).map((k) => fieldTraces[k]);
  }, [fieldTraces]);

  const openRawInspect = (pt: ProviderTrace) => {
    setInspectProvider(pt);
    onOpen();
  };

  const hasActivity = live.phase !== "idle";

  return (
    <div className="space-y-6">
      {/* Hero Search Card */}
      <Card shadow="sm" className="border border-default-200/80 bg-content1">
        <CardBody className="gap-4 p-5 sm:p-6">
          <div className="flex flex-col sm:flex-row gap-3">
            <Input
              value={query}
              onValueChange={setQuery}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !running) handleRun();
              }}
              size="lg"
              variant="bordered"
              radius="lg"
              placeholder="输入番号 / 片名 / 影片 URL（如 ABW-123、300MIUM-1024、010123-001）..."
              startContent={<Search className="w-5 h-5 text-default-400" />}
              isClearable
              className="flex-1"
            />
            {running ? (
              <Button
                color="danger"
                variant="flat"
                size="lg"
                radius="lg"
                startContent={<Square className="w-4 h-4 fill-current" />}
                onPress={handleStop}
                className="font-semibold px-7"
              >
                停止调试
              </Button>
            ) : (
              <Button
                color="primary"
                size="lg"
                radius="lg"
                startContent={<Play className="w-4 h-4 fill-current" />}
                onPress={() => handleRun()}
                className="font-semibold px-7 shadow-md shadow-primary/25"
              >
                开始实时调试
              </Button>
            )}
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-xs font-medium text-default-500">快捷示例：</span>
              {QUICK_SAMPLES.map((s) => (
                <Chip
                  key={s}
                  size="sm"
                  variant="flat"
                  color="default"
                  className="cursor-pointer hover:bg-primary/20 hover:text-primary transition-colors"
                  onClick={() => handleRun(s)}
                >
                  {s}
                </Chip>
              ))}
            </div>

            <div className="flex flex-wrap items-center gap-5">
              <Switch size="sm" isSelected={skipCache} onValueChange={setSkipCache}>
                <span className="text-xs text-default-600">跳过 DB 缓存</span>
              </Switch>
              <Switch size="sm" isSelected={probeImages} onValueChange={setProbeImages}>
                <span className="text-xs text-default-600">封面实时探活</span>
              </Switch>
              <Tooltip content="开启后，若本次为未知前缀冷启动，将把命中的平台直接自动写入 fusion.yaml">
                <div>
                  <Switch
                    size="sm"
                    color="success"
                    isSelected={applyAutoLearn}
                    onValueChange={setApplyAutoLearn}
                  >
                    <span className="text-xs text-default-600">自动入库</span>
                  </Switch>
                </div>
              </Tooltip>
            </div>
          </div>
        </CardBody>
      </Card>

      {/* Live Execution Progress Panel — visible immediately upon clicking Run */}
      {hasActivity && (
        <Card
          shadow="sm"
          className={`border transition-colors ${
            running
              ? "border-primary/50 bg-content1"
              : live.phase === "error"
              ? "border-danger/50 bg-content1"
              : "border-default-200/80 bg-content1"
          }`}
        >
          <CardHeader className="px-5 pt-4 pb-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div className="flex items-center gap-3">
              {running ? (
                <Spinner size="sm" color="primary" />
              ) : live.phase === "error" ? (
                <XCircle className="w-5 h-5 text-danger" />
              ) : (
                <CheckCircle2 className="w-5 h-5 text-success" />
              )}
              <div>
                <div className="text-sm font-semibold flex items-center gap-2">
                  <span>{live.phaseText}</span>
                  {running && (
                    <Chip size="sm" color="primary" variant="dot" className="h-5 text-[11px]">
                      实时流式推送中
                    </Chip>
                  )}
                </div>
                {routingKey && (
                  <div className="flex flex-wrap items-center gap-1.5 mt-1.5">
                    <Chip size="sm" color="primary" variant="flat" className="h-5 text-[11px]">
                      规范番号: {routingKey.canonical_number}
                    </Chip>
                    {routingKey.variants && routingKey.variants.length > 1 && (
                      <Chip size="sm" color="secondary" variant="bordered" className="h-5 text-[11px]">
                        多变体: {routingKey.variants.join(" / ")}
                      </Chip>
                    )}
                    {routingKey.key && (
                      <Chip size="sm" variant="bordered" className="h-5 text-[11px]">
                        路由键: {routingKey.key} ({routingKey.match_type})
                      </Chip>
                    )}
                    <Chip
                      size="sm"
                      color={RULE_ACTION_META[ruleAction]?.color || "default"}
                      variant="flat"
                      className="h-5 text-[11px]"
                    >
                      {RULE_ACTION_META[ruleAction]?.label || ruleAction}
                    </Chip>
                    {matchedRule && (
                      <Chip size="sm" color="secondary" variant="flat" className="h-5 text-[11px]">
                        规则 {matchedRule.pattern} ({matchedRule.origin}
                        {matchedRule.locked ? "·锁定" : ""})
                      </Chip>
                    )}
                  </div>
                )}
              </div>
            </div>

            <div className="flex items-center gap-2 shrink-0">
              <Chip
                size="sm"
                variant="flat"
                startContent={<Clock className="w-3.5 h-3.5" />}
                className="font-mono"
              >
                {fmtSec(running ? elapsedTickMs : live.totalDurationMs ?? elapsedTickMs)}
              </Chip>
              {!running && hitProviders.length > 0 && routingKey?.key && (
                <Button
                  size="sm"
                  color="success"
                  variant="flat"
                  isLoading={savingRule}
                  startContent={<BookmarkPlus className="w-4 h-4" />}
                  onPress={handleApplyToRule}
                >
                  锁定命中源 ({hitProviders.length}) 入库
                </Button>
              )}
            </div>
          </CardHeader>

          <CardBody className="px-5 pt-0 pb-5 space-y-4">
            <Progress
              aria-label="Scraping progress"
              size="sm"
              radius="full"
              color={
                live.phase === "error"
                  ? "danger"
                  : live.phase === "done"
                  ? "success"
                  : "primary"
              }
              isIndeterminate={running && live.phase === "routing"}
              value={progressValue}
              showValueLabel
            />

            {/* Live Scheduled Providers Cards */}
            {live.scheduled.length > 0 && (
              <div className="space-y-2">
                <div className="flex items-center justify-between text-xs text-default-500">
                  <span className="font-medium flex items-center gap-1.5">
                    <Radio className="w-3.5 h-3.5 text-primary" />
                    已调度平台实时状态（命中 {statusCounts.hit} / 完成 {live.providersDone} / 共{" "}
                    {live.providersTotal}，已跳过 {statusCounts.skipped} 个无关平台）
                  </span>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-2.5">
                  {live.scheduled.map((sp) => {
                    const pt = live.providerResults[sp.provider];
                    const isRunning = !pt && running;
                    const status = pt ? pt.status : isRunning ? "running" : "miss";
                    const sm = STATUS_META[status] || { label: status, color: "default" as const };

                    return (
                      <div
                        key={sp.provider}
                        onClick={() => pt?.info && openRawInspect(pt)}
                        className={`p-3 rounded-xl border transition-all ${
                          pt?.info ? "cursor-pointer hover:border-primary" : ""
                        } ${
                          status === "running"
                            ? "border-primary/40 bg-primary-50/30 dark:bg-primary-900/10"
                            : status === "hit"
                            ? "border-success/40 bg-success-50/30 dark:bg-success-900/10"
                            : status === "cooldown"
                            ? "border-warning/40 bg-warning-50/20 dark:bg-warning-900/10"
                            : status === "error"
                            ? "border-danger/40 bg-danger-50/20 dark:bg-danger-900/10"
                            : "border-default-200 bg-default-50/40 dark:bg-default-100/20"
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-2 min-w-0">
                            {isRunning ? (
                              <Spinner size="sm" color="primary" classNames={{ wrapper: "w-4 h-4" }} />
                            ) : status === "hit" ? (
                              <CheckCircle2 className="w-4 h-4 text-success shrink-0" />
                            ) : status === "cooldown" ? (
                              <ShieldAlert className="w-4 h-4 text-warning shrink-0" />
                            ) : status === "error" ? (
                              <XCircle className="w-4 h-4 text-danger shrink-0" />
                            ) : (
                              <Activity className="w-4 h-4 text-default-400 shrink-0" />
                            )}
                            <span className="font-semibold text-sm truncate">{sp.provider}</span>
                          </div>
                          <Chip size="sm" variant="flat" color={sm.color} className="h-5 text-[10px]">
                            {sm.label}
                          </Chip>
                        </div>

                        <div className="mt-2 flex items-center justify-between text-[11px] text-default-500 gap-2">
                          <span className="truncate">
                            {isRunning
                              ? "正在拉取数据..."
                              : status === "hit" && pt
                              ? `${pt.query_used ? `[${pt.query_used}] ` : ""}${summarizeProviderHit(pt)}`
                              : pt?.reason || "无匹配结果"}
                          </span>
                          {pt && pt.duration_ms > 0 && (
                            <span className="font-mono shrink-0">{pt.duration_ms}ms</span>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            {/* Collapsible Live Timeline Feed */}
            <div className="rounded-xl border border-default-200/80 bg-default-50/60 dark:bg-default-100/20 overflow-hidden">
              <button
                type="button"
                onClick={() => setShowLogs((s) => !s)}
                className="w-full px-3.5 py-2 flex items-center justify-between text-xs font-medium text-default-600 hover:bg-default-100/60 transition-colors"
              >
                <span className="flex items-center gap-1.5">
                  <Terminal className="w-3.5 h-3.5" />
                  实时执行日志 ({live.logs.length} 条事件)
                </span>
                <span className="text-[11px] text-default-400">{showLogs ? "收起" : "展开"}</span>
              </button>
              {showLogs && (
                <div className="px-3.5 pb-3 pt-1 max-h-44 overflow-y-auto space-y-1 font-mono text-[11px] border-t border-default-200/60">
                  {live.logs.map((entry) => (
                    <div key={entry.id} className="flex items-start gap-2.5 leading-relaxed">
                      <span className="text-default-400 shrink-0 w-12">
                        [{fmtSec(entry.elapsedMs)}]
                      </span>
                      <span
                        className={
                          entry.level === "success"
                            ? "text-success"
                            : entry.level === "warning"
                            ? "text-warning"
                            : entry.level === "danger"
                            ? "text-danger"
                            : "text-default-600"
                        }
                      >
                        {entry.text}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </CardBody>
        </Card>
      )}

      {/* Merged Metadata Result Showcase */}
      {mergedMovie ? (
        <Card shadow="sm" className="border border-default-200/80 bg-content1">
          <CardHeader className="px-5 pt-5 pb-3 flex items-center justify-between">
            <div className="flex items-center gap-2">
              <Layers className="w-5 h-5 text-primary" />
              <h2 className="text-base font-semibold">最终融合元数据 & 字段溯源</h2>
            </div>
            <div className="flex items-center gap-2 text-xs text-default-500">
              <Chip size="sm" color="success" variant="flat">
                整合了 {hitProviders.length} 个平台
              </Chip>
              {!config.enabled && (
                <Chip size="sm" color="warning" variant="flat">
                  全局 Fusion 已关闭
                </Chip>
              )}
            </div>
          </CardHeader>
          <Divider />
          <CardBody className="p-5 sm:p-6">
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
              {/* Left: Cover & Poster Preview */}
              <div className="lg:col-span-4 space-y-3">
                <div className="grid grid-cols-3 gap-3">
                  <div className="col-span-2 rounded-xl overflow-hidden border border-default-200 bg-default-100 aspect-[16/10] flex items-center justify-center shadow-sm">
                    {previewCoverSrc ? (
                      <img
                        src={previewCoverSrc}
                        alt="Backdrop"
                        className="w-full h-full object-cover"
                      />
                    ) : (
                      <span className="text-xs text-default-400">无封面图</span>
                    )}
                  </div>
                  <div className="col-span-1 rounded-xl overflow-hidden border border-default-200 bg-default-100 aspect-[2/3] flex items-center justify-center shadow-sm">
                    {previewPosterSrc ? (
                      <img
                        src={previewPosterSrc}
                        alt="Poster"
                        className="w-full h-full object-cover"
                      />
                    ) : (
                      <span className="text-xs text-default-400">无海报</span>
                    )}
                  </div>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  <Chip size="sm" variant="flat" color="primary">
                    封面 ← {selectedCoverProbe?.provider || fieldTraces?.cover?.winner || "-"}
                  </Chip>
                  {selectedCoverProbe && (
                    <Chip size="sm" variant="flat" color="success">
                      {selectedCoverProbe.width}×{selectedCoverProbe.height} ·{" "}
                      {Math.round((selectedCoverProbe.bytes || 0) / 1024)} KB
                    </Chip>
                  )}
                </div>
              </div>

              {/* Right: Fused Metadata + Source Chips */}
              <div className="lg:col-span-8 space-y-4">
                <div>
                  <div className="flex items-center gap-2 mb-1.5">
                    <Chip size="sm" color="primary" variant="solid" className="font-mono font-bold">
                      {mergedMovie.number}
                    </Chip>
                    {fieldTraces?.title?.winner && (
                      <Chip size="sm" variant="flat" color="primary">
                        标题 ← {fieldTraces.title.winner}
                      </Chip>
                    )}
                  </div>
                  <h3 className="text-lg font-bold leading-snug">{mergedMovie.title || "(无标题)"}</h3>
                </div>

                {/* Actors */}
                <div className="space-y-1.5">
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-semibold text-default-500">演员</span>
                    {fieldTraces?.actors?.winner && (
                      <Chip size="sm" variant="flat" color="secondary" className="h-5 text-[11px]">
                        演员 ← {fieldTraces.actors.winner}
                      </Chip>
                    )}
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {mergedMovie.actors && mergedMovie.actors.length > 0 ? (
                      mergedMovie.actors.map((a) => (
                        <Chip key={a} size="sm" color="secondary" variant="flat">
                          {a}
                        </Chip>
                      ))
                    ) : (
                      <span className="text-xs text-default-400">无演员信息</span>
                    )}
                  </div>
                </div>

                {/* Summary */}
                <div className="space-y-1.5">
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-semibold text-default-500">剧情简介</span>
                    {fieldTraces?.summary?.winner && (
                      <Chip size="sm" variant="flat" color="primary" className="h-5 text-[11px]">
                        简介 ← {fieldTraces.summary.winner}
                      </Chip>
                    )}
                  </div>
                  <p className="text-sm text-default-700 leading-relaxed bg-default-100/70 p-3.5 rounded-xl border border-default-200/60">
                    {mergedMovie.summary || "（所有命中平台均未提供剧情简介）"}
                  </p>
                </div>

                {/* Metadata Grid */}
                <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 gap-2.5 text-xs">
                  {[
                    { key: "maker", label: "片商", val: mergedMovie.maker },
                    { key: "label", label: "发行商", val: mergedMovie.label },
                    { key: "series", label: "系列", val: mergedMovie.series },
                    { key: "director", label: "导演", val: mergedMovie.director },
                    {
                      key: "release_date",
                      label: "发行日期",
                      val: fieldTraces?.release_date?.value as string,
                    },
                    {
                      key: "runtime",
                      label: "时长",
                      val: mergedMovie.runtime ? `${mergedMovie.runtime} 分钟` : "",
                    },
                    {
                      key: "score",
                      label: "评分",
                      val: mergedMovie.score ? mergedMovie.score.toFixed(1) : "",
                    },
                  ].map((item) => (
                    <div
                      key={item.key}
                      className="p-2.5 rounded-xl border border-default-200/70 bg-default-50/50 dark:bg-default-100/20"
                    >
                      <div className="flex items-center justify-between gap-1 text-default-500 mb-1">
                        <span>{item.label}</span>
                        {fieldTraces?.[item.key]?.winner && (
                          <span className="text-[10px] px-1.5 py-0.5 rounded-md bg-default-200/80 text-default-700 font-medium">
                            {fieldTraces[item.key].winner}
                          </span>
                        )}
                      </div>
                      <div className="font-semibold truncate">{item.val || "-"}</div>
                    </div>
                  ))}
                </div>

                {/* Genres */}
                {mergedMovie.genres && mergedMovie.genres.length > 0 && (
                  <div className="space-y-1.5">
                    <div className="flex items-center gap-2">
                      <span className="text-xs font-semibold text-default-500">标签</span>
                      {fieldTraces?.genres?.winners && (
                        <Chip size="sm" variant="flat" className="h-5 text-[11px]">
                          来源: {fieldTraces.genres.winners.join(" + ")}
                        </Chip>
                      )}
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {mergedMovie.genres.map((g) => (
                        <Chip key={g} size="sm" variant="bordered">
                          {g}
                        </Chip>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            </div>
          </CardBody>
        </Card>
      ) : (
        !running &&
        live.phase === "done" && (
          <Card shadow="sm" className="border border-danger-300 bg-danger-50/30 dark:bg-danger-900/10">
            <CardBody className="p-5 flex flex-row items-center gap-3 text-danger">
              <AlertTriangle className="w-6 h-6 shrink-0" />
              <div>
                <div className="font-semibold">未能聚合出有效影片元数据</div>
                <div className="text-xs text-default-500 mt-0.5">
                  请查看下方平台诊断矩阵，确认是否被规则跳过、处于冷却中或需要扩充该前缀对应的信源。
                </div>
              </div>
            </CardBody>
          </Card>
        )
      )}

      {/* Detailed Diagnostics Tabs */}
      {hasActivity && (
        <Card shadow="sm" className="border border-default-200/80 bg-content1">
          <CardBody className="p-4 sm:p-5">
            <Tabs aria-label="Trace Details" color="primary" variant="underlined">
              <Tab
                key="providers"
                title={`全平台诊断矩阵 (${statusCounts.hit}/${statusCounts.all} 命中)`}
              >
                <div className="pt-3 space-y-3">
                  <div className="flex flex-wrap gap-2">
                    {[
                      { key: "all", label: `全部 (${statusCounts.all})` },
                      ...(statusCounts.running > 0
                        ? [{ key: "running", label: `请求中 (${statusCounts.running})` }]
                        : []),
                      { key: "hit", label: `命中 (${statusCounts.hit})` },
                      { key: "miss", label: `未搜到 (${statusCounts.miss})` },
                      { key: "cooldown", label: `冷却中 (${statusCounts.cooldown})` },
                      { key: "error", label: `报错 (${statusCounts.error})` },
                      { key: "skipped", label: `已跳过/禁用 (${statusCounts.skipped})` },
                    ].map((f) => (
                      <Chip
                        key={f.key}
                        size="sm"
                        variant={statusFilter === f.key ? "solid" : "flat"}
                        color={statusFilter === f.key ? "primary" : "default"}
                        className="cursor-pointer"
                        onClick={() => setStatusFilter(f.key)}
                      >
                        {f.label}
                      </Chip>
                    ))}
                  </div>

                  <div className="overflow-x-auto rounded-xl border border-default-200/70">
                    <table className="w-full text-left text-xs border-collapse">
                      <thead>
                        <tr className="border-b border-default-200 text-default-500 bg-default-100/50">
                          <th className="py-2.5 px-3.5">平台</th>
                          <th className="py-2.5 px-3">分组</th>
                          <th className="py-2.5 px-3">状态</th>
                          <th className="py-2.5 px-3">耗时</th>
                          <th className="py-2.5 px-3">抓到的数据 / 跳过或失败原因</th>
                          <th className="py-2.5 px-3.5 text-right">原始 JSON</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-default-100">
                        {filteredProviders.map((pt) => {
                          const sm = STATUS_META[pt.status] || {
                            label: pt.status,
                            color: "default" as const,
                          };
                          return (
                            <tr key={pt.provider} className="hover:bg-default-100/40">
                              <td className="py-2.5 px-3.5 font-semibold">{pt.provider}</td>
                              <td className="py-2.5 px-3">
                                <Chip
                                  size="sm"
                                  variant="flat"
                                  color={
                                    pt.group === "official"
                                      ? "primary"
                                      : pt.group === "community"
                                      ? "secondary"
                                      : "default"
                                  }
                                  className="h-5 text-[11px]"
                                >
                                  {pt.group === "official"
                                    ? "官方"
                                    : pt.group === "community"
                                    ? "民间"
                                    : pt.group === "disabled"
                                    ? "禁用"
                                    : "其它"}
                                </Chip>
                              </td>
                              <td className="py-2.5 px-3">
                                <Chip
                                  size="sm"
                                  variant="flat"
                                  color={sm.color}
                                  startContent={
                                    pt.status === "running" ? (
                                      <Spinner size="sm" classNames={{ wrapper: "w-3 h-3" }} />
                                    ) : pt.status === "hit" ? (
                                      <CheckCircle2 className="w-3 h-3" />
                                    ) : pt.status === "error" ? (
                                      <XCircle className="w-3 h-3" />
                                    ) : pt.status === "cooldown" ? (
                                      <ShieldAlert className="w-3 h-3" />
                                    ) : pt.status.startsWith("skipped") ? (
                                      <SkipForward className="w-3 h-3" />
                                    ) : undefined
                                  }
                                  className="h-5 text-[11px]"
                                >
                                  {sm.label}
                                </Chip>
                              </td>
                              <td className="py-2.5 px-3 font-mono text-default-500">
                                {pt.duration_ms > 0 ? `${pt.duration_ms}ms` : "-"}
                              </td>
                              <td className="py-2.5 px-3">
                                {pt.status === "hit" && pt.info ? (
                                  <div className="flex flex-wrap items-center gap-1.5">
                                    {pt.query_used && (
                                      <Chip size="sm" variant="flat" color="warning" className="h-5 text-[10px]">
                                        查: {pt.query_used}
                                      </Chip>
                                    )}
                                    <Chip size="sm" variant="bordered" className="h-5 text-[10px]">
                                      ID: {pt.matched_id}
                                    </Chip>
                                    <Chip
                                      size="sm"
                                      variant="flat"
                                      color={pt.info.actors?.length ? "secondary" : "default"}
                                      className="h-5 text-[10px]"
                                    >
                                      演员: {pt.info.actors?.length ? pt.info.actors.join("、") : "无"}
                                    </Chip>
                                    <Chip
                                      size="sm"
                                      variant="flat"
                                      color={pt.info.summary ? "success" : "default"}
                                      className="h-5 text-[10px]"
                                    >
                                      简介: {pt.info.summary ? `${pt.info.summary.length}字` : "无"}
                                    </Chip>
                                    <Chip
                                      size="sm"
                                      variant="flat"
                                      color={pt.info.cover_url ? "primary" : "default"}
                                      className="h-5 text-[10px]"
                                    >
                                      封面: {pt.info.cover_url ? "有" : "无"}
                                    </Chip>
                                  </div>
                                ) : (
                                  <span className="text-default-500">{pt.reason || "-"}</span>
                                )}
                              </td>
                              <td className="py-2.5 px-3.5 text-right">
                                {pt.info ? (
                                  <Button
                                    size="sm"
                                    variant="light"
                                    isIconOnly
                                    onPress={() => openRawInspect(pt)}
                                  >
                                    <Eye className="w-4 h-4" />
                                  </Button>
                                ) : (
                                  <span className="text-default-300">-</span>
                                )}
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>
                </div>
              </Tab>

              <Tab key="fields" title={`字段溯源对比 (${fieldTraceList.length})`}>
                <div className="pt-3 overflow-x-auto rounded-xl border border-default-200/70">
                  <table className="w-full text-left text-xs border-collapse">
                    <thead>
                      <tr className="border-b border-default-200 text-default-500 bg-default-100/50">
                        <th className="py-2.5 px-3.5 w-28">字段</th>
                        <th className="py-2.5 px-3 w-28">合并模式</th>
                        <th className="py-2.5 px-3 w-36">最终胜出源</th>
                        <th className="py-2.5 px-3.5">各平台候选值</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-default-100">
                      {fieldTraceList.map((ft) => (
                        <tr key={ft.field} className="align-top hover:bg-default-100/40">
                          <td className="py-2.5 px-3.5 font-semibold">
                            {FIELD_LABELS[ft.field] || ft.field}
                          </td>
                          <td className="py-2.5 px-3 text-default-500 font-mono">{ft.mode}</td>
                          <td className="py-2.5 px-3">
                            {ft.winner ? (
                              <Chip size="sm" color="success" variant="flat" className="h-5 text-[11px]">
                                {ft.winners && ft.winners.length > 1
                                  ? ft.winners.join(" + ")
                                  : ft.winner}
                              </Chip>
                            ) : (
                              <span className="text-default-400">空</span>
                            )}
                          </td>
                          <td className="py-2.5 px-3.5 space-y-1.5">
                            {ft.candidates && ft.candidates.length > 0 ? (
                              ft.candidates.map((cand, idx) => (
                                <div
                                  key={`${cand.provider}-${idx}`}
                                  className="flex items-start gap-2"
                                >
                                  <Chip
                                    size="sm"
                                    variant={cand.provider === ft.winner ? "solid" : "flat"}
                                    color={cand.provider === ft.winner ? "primary" : "default"}
                                    className="h-5 text-[10px] shrink-0"
                                  >
                                    {cand.provider}
                                  </Chip>
                                  <span className="text-default-600 break-all line-clamp-2">
                                    {Array.isArray(cand.value)
                                      ? cand.value.join("、")
                                      : String(cand.value)}
                                  </span>
                                </div>
                              ))
                            ) : (
                              <span className="text-default-400">无候选值</span>
                            )}
                          </td>
                        </tr>
                      ))}
                      {fieldTraceList.length === 0 && (
                        <tr>
                          <td colSpan={4} className="py-8 text-center text-default-400">
                            {running ? "等待平台抓取完成后执行字段融合..." : "暂无字段融合数据"}
                          </td>
                        </tr>
                      )}
                    </tbody>
                  </table>
                </div>
              </Tab>

              <Tab
                key="images"
                title={
                  <div className="flex items-center gap-1.5">
                    <ImageIcon className="w-3.5 h-3.5" />
                    <span>图片探活报告 ({imageProbes?.length || 0})</span>
                  </div>
                }
              >
                <div className="pt-3">
                  {!imageProbes || imageProbes.length === 0 ? (
                    <p className="text-xs text-default-500 py-8 text-center">
                      {running
                        ? "等待元数据融合后自动开始逐张图片探活..."
                        : "未开启图片探活或暂无图片候选。"}
                    </p>
                  ) : (
                    <div className="overflow-x-auto rounded-xl border border-default-200/70">
                      <table className="w-full text-left text-xs border-collapse">
                        <thead>
                          <tr className="border-b border-default-200 text-default-500 bg-default-100/50">
                            <th className="py-2.5 px-3.5">用途</th>
                            <th className="py-2.5 px-3">来源</th>
                            <th className="py-2.5 px-3">状态</th>
                            <th className="py-2.5 px-3">尺寸 / 体积</th>
                            <th className="py-2.5 px-3">耗时</th>
                            <th className="py-2.5 px-3.5">URL / 说明</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-default-100">
                          {imageProbes.map((pr, i) => (
                            <tr key={`${pr.target}-${pr.url}-${i}`} className="hover:bg-default-100/40">
                              <td className="py-2.5 px-3.5 font-mono">
                                {pr.target} ({pr.kind})
                              </td>
                              <td className="py-2.5 px-3 font-semibold">{pr.provider}</td>
                              <td className="py-2.5 px-3">
                                <Chip
                                  size="sm"
                                  variant={pr.selected ? "solid" : "flat"}
                                  color={
                                    pr.status === "ok"
                                      ? "success"
                                      : pr.status === "placeholder"
                                      ? "warning"
                                      : "danger"
                                  }
                                  className="h-5 text-[11px]"
                                >
                                  {pr.status === "ok"
                                    ? pr.selected
                                      ? "可用 · 已选用"
                                      : "可用 · 备选"
                                    : pr.status === "placeholder"
                                    ? "占位图 · 已回退"
                                    : pr.status === "too_small"
                                    ? "尺寸过小 · 已回退"
                                    : `失败 (${pr.http_status || pr.status})`}
                                </Chip>
                              </td>
                              <td className="py-2.5 px-3 font-mono text-default-600">
                                {pr.width ? `${pr.width}×${pr.height}` : "-"}{" "}
                                {pr.bytes ? `(${Math.round(pr.bytes / 1024)}KB)` : ""}
                              </td>
                              <td className="py-2.5 px-3 font-mono text-default-500">
                                {pr.duration_ms}ms
                              </td>
                              <td className="py-2.5 px-3.5 max-w-md">
                                <div className="truncate text-default-600" title={pr.url}>
                                  {pr.url}
                                </div>
                                {pr.error && (
                                  <div className="text-[11px] text-danger">{pr.error}</div>
                                )}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </div>
              </Tab>
            </Tabs>
          </CardBody>
        </Card>
      )}

      {/* Empty Welcome Hint */}
      {!hasActivity && (
        <Card shadow="none" className="border border-dashed border-default-300 bg-content1/40">
          <CardBody className="py-12 text-center space-y-2">
            <Sparkles className="w-8 h-8 text-primary mx-auto opacity-80" />
            <p className="text-sm font-medium text-default-700">
              输入任意番号或点击上方快捷示例，实时追踪全链路刮削过程
            </p>
            <p className="text-xs text-default-500 max-w-lg mx-auto">
              你将实时看到：命中了哪条路由规则、跳过了哪些无关片商、每个平台耗时与抓取结果、字段融合胜出来源以及封面坏图/占位图自动回退过程。
            </p>
          </CardBody>
        </Card>
      )}

      {/* Raw Provider MovieInfo Modal */}
      <Modal isOpen={isOpen} onClose={onClose} size="3xl" scrollBehavior="inside">
        <ModalContent>
          <ModalHeader className="flex items-center gap-2">
            <span>原始抓取数据：{inspectProvider?.provider}</span>
            {inspectProvider?.matched_id && (
              <Chip size="sm" variant="flat" color="primary">
                {inspectProvider.matched_id}
              </Chip>
            )}
          </ModalHeader>
          <ModalBody>
            <pre className="text-xs font-mono bg-default-100 p-4 rounded-xl overflow-x-auto whitespace-pre-wrap break-all">
              {JSON.stringify(inspectProvider?.info, null, 2)}
            </pre>
          </ModalBody>
          <ModalFooter>
            <Button variant="flat" onPress={onClose}>
              关闭
            </Button>
          </ModalFooter>
        </ModalContent>
      </Modal>
    </div>
  );
};
