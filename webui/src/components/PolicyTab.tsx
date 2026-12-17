import React, { useEffect, useMemo, useState } from "react";
import {
  Button,
  Card,
  CardBody,
  CardHeader,
  Chip,
  Divider,
  Input,
  Select,
  SelectItem,
  Switch,
} from "@heroui/react";
import { ArrowLeft, ArrowRight, RotateCcw, Save, X } from "lucide-react";
import { saveFusionConfig } from "../api";
import type { FieldRule, FusionConfig, ProviderMeta } from "../types";

interface PolicyTabProps {
  config: FusionConfig;
  providers: ProviderMeta[];
  onConfigSaved: (next: FusionConfig) => void;
  onToast: (kind: "success" | "danger" | "warning", message: string) => void;
}

const ORDERED_FIELDS: Array<{ key: string; label: string; hint: string }> = [
  { key: "actors", label: "演员 (Actors)", hint: "建议民间校对库优先，规避素人假名" },
  { key: "summary", label: "剧情简介 (Summary)", hint: "建议官方源优先，获取完整文本" },
  { key: "title", label: "标题 (Title)", hint: "官方片名通常更规范完整" },
  { key: "cover", label: "封面图 (Cover)", hint: "结合图片探活与坏图自动回退" },
  { key: "thumb", label: "缩略图 (Thumb)", hint: "用于 Poster 竖版封面裁剪" },
  { key: "genres", label: "标签 (Genres)", hint: "可选合并去重以汇集多源标签" },
  { key: "maker", label: "片商 (Maker)", hint: "" },
  { key: "label", label: "发行商 (Label)", hint: "" },
  { key: "series", label: "系列 (Series)", hint: "" },
  { key: "director", label: "导演 (Director)", hint: "" },
  { key: "release_date", label: "发行日期 (Release Date)", hint: "" },
  { key: "runtime", label: "时长 (Runtime)", hint: "" },
  { key: "score", label: "评分 (Score)", hint: "" },
  { key: "preview_images", label: "剧照 (Preview Images)", hint: "" },
  { key: "preview_video", label: "预告视频 (Preview Video)", hint: "" },
];

export const PolicyTab: React.FC<PolicyTabProps> = ({
  config,
  providers,
  onConfigSaved,
  onToast,
}) => {
  const [draft, setDraft] = useState<FusionConfig>(() => structuredClone(config));
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setDraft(structuredClone(config));
    setDirty(false);
  }, [config]);

  const updateDraft = (updater: (prev: FusionConfig) => FusionConfig) => {
    setDraft((prev) => updater(structuredClone(prev)));
    setDirty(true);
  };

  const allSourceTokens = useMemo(() => {
    const names = providers.map((p) => p.name);
    return ["group:official", "group:community", ...names];
  }, [providers]);

  const getProviderRole = (name: string): "official" | "community" | "disabled" => {
    const lower = name.toLowerCase();
    if (draft.groups.disabled.some((p) => p.toLowerCase() === lower)) return "disabled";
    if (draft.groups.community.some((p) => p.toLowerCase() === lower)) return "community";
    return "official";
  };

  const setProviderRole = (name: string, role: "official" | "community" | "disabled") => {
    const lower = name.toLowerCase();
    updateDraft((next) => {
      next.groups.official = next.groups.official.filter((p) => p.toLowerCase() !== lower);
      next.groups.community = next.groups.community.filter((p) => p.toLowerCase() !== lower);
      next.groups.disabled = next.groups.disabled.filter((p) => p.toLowerCase() !== lower);
      next.groups[role].push(name);
      return next;
    });
  };

  const isInProbePool = (name: string): boolean => {
    const lower = name.toLowerCase();
    return (
      draft.probe_pool.official.some((p) => p.toLowerCase() === lower) ||
      draft.probe_pool.community.some((p) => p.toLowerCase() === lower)
    );
  };

  const toggleProbePool = (name: string) => {
    const lower = name.toLowerCase();
    const role = getProviderRole(name);
    updateDraft((next) => {
      const inPool =
        next.probe_pool.official.some((p) => p.toLowerCase() === lower) ||
        next.probe_pool.community.some((p) => p.toLowerCase() === lower);
      next.probe_pool.official = next.probe_pool.official.filter((p) => p.toLowerCase() !== lower);
      next.probe_pool.community = next.probe_pool.community.filter((p) => p.toLowerCase() !== lower);
      if (!inPool && role !== "disabled") {
        if (role === "community") {
          next.probe_pool.community.push(name);
        } else {
          next.probe_pool.official.push(name);
        }
      }
      return next;
    });
  };

  const updateFieldRule = (field: string, updater: (r: FieldRule) => FieldRule) => {
    updateDraft((next) => {
      const cur = next.field_policy[field] || { order: [], mode: "first_non_empty" };
      next.field_policy[field] = updater({
        order: [...cur.order],
        mode: cur.mode || "first_non_empty",
      });
      return next;
    });
  };

  const handleSave = async () => {
    setSaving(true);
    try {
      const payload = await saveFusionConfig(draft);
      onConfigSaved(payload.config);
      setDirty(false);
      onToast("success", "全局融合策略已保存并原子落盘");
    } catch (err) {
      onToast("danger", `保存失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setSaving(false);
    }
  };

  const handleReset = () => {
    setDraft(structuredClone(config));
    setDirty(false);
  };

  return (
    <div className="space-y-6 pb-16">
      {/* Top Save Banner */}
      {dirty && (
        <div className="sticky top-16 z-30 flex items-center justify-between gap-3 px-4 py-3 rounded-xl bg-primary-50/95 dark:bg-primary-900/40 border border-primary/40 backdrop-blur-md shadow-md">
          <span className="text-sm font-medium text-primary">
            你有未保存的策略更改，点击右侧按钮立即生效并写入磁盘配置
          </span>
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant="flat"
              startContent={<RotateCcw className="w-3.5 h-3.5" />}
              onPress={handleReset}
            >
              放弃更改
            </Button>
            <Button
              size="sm"
              color="primary"
              isLoading={saving}
              startContent={!saving ? <Save className="w-3.5 h-3.5" /> : undefined}
              onPress={handleSave}
            >
              保存并落盘
            </Button>
          </div>
        </div>
      )}

      {/* Core Switches & Image Health */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <Card className="border border-default-200/60 bg-content1/90">
          <CardHeader className="px-5 pt-4 pb-2">
            <h3 className="text-sm font-semibold">核心调度开关</h3>
          </CardHeader>
          <Divider />
          <CardBody className="p-5 space-y-4">
            <Switch
              isSelected={draft.enabled}
              onValueChange={(v) => updateDraft((n) => ({ ...n, enabled: v }))}
            >
              <div className="ml-1">
                <div className="text-sm font-medium">启用 Fusion 聚合信源</div>
                <div className="text-xs text-default-500">开启后可作为虚拟信源 provider=fusion 使用</div>
              </div>
            </Switch>
            <Switch
              isSelected={draft.auto_use_fusion}
              onValueChange={(v) => updateDraft((n) => ({ ...n, auto_use_fusion: v }))}
            >
              <div className="ml-1">
                <div className="text-sm font-medium">Auto 默认搜索走 Fusion</div>
                <div className="text-xs text-default-500">
                  不指定单一 provider 的搜索（如 Jellyfin/Emby 自动刮削）全部走聚合融合
                </div>
              </div>
            </Switch>
            <Switch
              isSelected={draft.auto_learn}
              onValueChange={(v) => updateDraft((n) => ({ ...n, auto_learn: v }))}
            >
              <div className="ml-1">
                <div className="text-sm font-medium">冷启动静默学习入库</div>
                <div className="text-xs text-default-500">
                  遇到规则库里没有的新前缀时自动探测有效源并写入 fusion.yaml
                </div>
              </div>
            </Switch>
            <Switch
              isSelected={draft.fallback_probe_on_miss}
              onValueChange={(v) => updateDraft((n) => ({ ...n, fallback_probe_on_miss: v }))}
            >
              <div className="ml-1">
                <div className="text-sm font-medium">规则全灭时兜底扩展探测</div>
                <div className="text-xs text-default-500">
                  命中的前缀规则内所有平台均无结果时，回退至探测池尝试一次补全
                </div>
              </div>
            </Switch>
          </CardBody>
        </Card>

        <Card className="border border-default-200/60 bg-content1/90">
          <CardHeader className="px-5 pt-4 pb-2">
            <h3 className="text-sm font-semibold">图片坏图检测与多源回退</h3>
          </CardHeader>
          <Divider />
          <CardBody className="p-5 space-y-4">
            <Switch
              isSelected={draft.image_fallback.enabled}
              onValueChange={(v) =>
                updateDraft((n) => {
                  n.image_fallback.enabled = v;
                  return n;
                })
              }
            >
              <div className="ml-1">
                <div className="text-sm font-medium">启用图片探活与坏图自动回退</div>
                <div className="text-xs text-default-500">
                  官方图 404 / 解码失败 / 尺寸过小时自动切到民间存档图并缓存健康 URL
                </div>
              </div>
            </Switch>
            <Switch
              isSelected={draft.image_fallback.detect_placeholder}
              onValueChange={(v) =>
                updateDraft((n) => {
                  n.image_fallback.detect_placeholder = v;
                  return n;
                })
              }
            >
              <div className="ml-1">
                <div className="text-sm font-medium">识别 NOW PRINTING / 空白占位图</div>
                <div className="text-xs text-default-500">
                  检测 URL 关键字与纯白/单色占位图并自动降级至下一个候选源
                </div>
              </div>
            </Switch>
            <div className="grid grid-cols-3 gap-3 pt-1">
              <Input
                type="number"
                size="sm"
                label="最小宽度 (px)"
                value={String(draft.image_fallback.min_width)}
                onValueChange={(v) =>
                  updateDraft((n) => {
                    n.image_fallback.min_width = Math.max(0, Number(v) || 0);
                    return n;
                  })
                }
              />
              <Input
                type="number"
                size="sm"
                label="最小高度 (px)"
                value={String(draft.image_fallback.min_height)}
                onValueChange={(v) =>
                  updateDraft((n) => {
                    n.image_fallback.min_height = Math.max(0, Number(v) || 0);
                    return n;
                  })
                }
              />
              <Input
                type="number"
                size="sm"
                label="最小体积 (Bytes)"
                value={String(draft.image_fallback.min_bytes)}
                onValueChange={(v) =>
                  updateDraft((n) => {
                    n.image_fallback.min_bytes = Math.max(0, Number(v) || 0);
                    return n;
                  })
                }
              />
            </div>
          </CardBody>
        </Card>
      </div>

      {/* Field-level Priority Policy */}
      <Card className="border border-default-200/60 bg-content1/90">
        <CardHeader className="px-5 pt-4 pb-2 flex items-center justify-between">
          <div>
            <h3 className="text-sm font-semibold">字段级融合优先级</h3>
            <p className="text-xs text-default-500 mt-0.5">
              支持具体平台名（如 AVBASE / FANZA）与分组通配（group:official / group:community），按从左到右优先级取值
            </p>
          </div>
        </CardHeader>
        <Divider />
        <CardBody className="p-5 space-y-3">
          {ORDERED_FIELDS.map(({ key, label, hint }) => {
            const rule = draft.field_policy[key] || { order: [], mode: "first_non_empty" };
            return (
              <div
                key={key}
                className="p-3.5 rounded-xl border border-default-200/70 bg-content2/30 space-y-2.5"
              >
                <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
                  <div>
                    <div className="text-sm font-semibold">{label}</div>
                    {hint && <div className="text-[11px] text-default-500">{hint}</div>}
                  </div>
                  <div className="flex items-center gap-2">
                    <Select
                      aria-label={`${key} mode`}
                      size="sm"
                      className="w-36"
                      selectedKeys={[rule.mode || "first_non_empty"]}
                      onSelectionChange={(keys) => {
                        const val = Array.from(keys)[0] as string;
                        if (val) updateFieldRule(key, (r) => ({ ...r, mode: val }));
                      }}
                    >
                      <SelectItem key="first_non_empty">首个非空</SelectItem>
                      <SelectItem key="merge_unique">合并去重</SelectItem>
                      <SelectItem key="longest">取最长文本</SelectItem>
                    </Select>
                    <Select
                      aria-label={`add source to ${key}`}
                      size="sm"
                      placeholder="+ 添加来源"
                      className="w-40"
                      selectedKeys={[]}
                      onSelectionChange={(keys) => {
                        const val = Array.from(keys)[0] as string;
                        if (!val) return;
                        updateFieldRule(key, (r) => {
                          if (r.order.some((o) => o.toLowerCase() === val.toLowerCase())) return r;
                          return { ...r, order: [...r.order, val] };
                        });
                      }}
                    >
                      {allSourceTokens.map((tok) => (
                        <SelectItem key={tok}>
                          {tok === "group:official"
                            ? "全部官方源 (group:official)"
                            : tok === "group:community"
                            ? "全部民间源 (group:community)"
                            : tok}
                        </SelectItem>
                      ))}
                    </Select>
                  </div>
                </div>

                <div className="flex flex-wrap gap-1.5">
                  {rule.order.map((item, idx) => {
                    const isGroup = item.startsWith("group:");
                    return (
                      <div
                        key={item}
                        className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-xs font-medium ${
                          isGroup
                            ? "bg-warning/15 text-warning-600 dark:text-warning"
                            : "bg-default-200/70 text-default-800"
                        }`}
                      >
                        <button
                          type="button"
                          disabled={idx === 0}
                          className="disabled:opacity-30"
                          onClick={() =>
                            updateFieldRule(key, (r) => {
                              const next = [...r.order];
                              [next[idx - 1], next[idx]] = [next[idx], next[idx - 1]];
                              return { ...r, order: next };
                            })
                          }
                        >
                          <ArrowLeft className="w-3 h-3" />
                        </button>
                        <span>
                          {item === "group:official"
                            ? "官方组"
                            : item === "group:community"
                            ? "民间组"
                            : item}
                        </span>
                        <button
                          type="button"
                          disabled={idx === rule.order.length - 1}
                          className="disabled:opacity-30"
                          onClick={() =>
                            updateFieldRule(key, (r) => {
                              const next = [...r.order];
                              [next[idx + 1], next[idx]] = [next[idx], next[idx + 1]];
                              return { ...r, order: next };
                            })
                          }
                        >
                          <ArrowRight className="w-3 h-3" />
                        </button>
                        <button
                          type="button"
                          className="ml-0.5 hover:text-danger"
                          onClick={() =>
                            updateFieldRule(key, (r) => ({
                              ...r,
                              order: r.order.filter((o) => o !== item),
                            }))
                          }
                        >
                          <X className="w-3 h-3" />
                        </button>
                      </div>
                    );
                  })}
                </div>
              </div>
            );
          })}
        </CardBody>
      </Card>

      {/* Provider Groups & Probe Pool */}
      <Card className="border border-default-200/60 bg-content1/90">
        <CardHeader className="px-5 pt-4 pb-2">
          <div>
            <h3 className="text-sm font-semibold">平台分类与冷启动探测池 ({providers.length})</h3>
            <p className="text-xs text-default-500 mt-0.5">
              划分官方/民间/全局禁用，并勾选允许参与“新前缀冷启动自动探测”的平台（避免盲打全部 30+ 源）
            </p>
          </div>
        </CardHeader>
        <Divider />
        <CardBody className="p-0 overflow-x-auto">
          <table className="w-full text-left text-xs border-collapse">
            <thead>
              <tr className="border-b border-default-200 text-default-500 bg-default-100/40">
                <th className="py-2.5 px-4">平台</th>
                <th className="py-2.5 px-3">能力</th>
                <th className="py-2.5 px-3">分组归属</th>
                <th className="py-2.5 px-3">冷启动探测池</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-default-100">
              {providers.map((p) => {
                const role = getProviderRole(p.name);
                const inPool = isInProbePool(p.name);
                return (
                  <tr key={p.name} className="hover:bg-default-100/40">
                    <td className="py-2.5 px-4">
                      <div className="font-semibold">{p.name}</div>
                      <div className="text-[11px] text-default-400 truncate max-w-[240px]">
                        {p.url}
                      </div>
                    </td>
                    <td className="py-2.5 px-3">
                      <div className="flex gap-1">
                        {p.supports_search && (
                          <Chip size="sm" variant="flat" className="h-5 text-[10px]">
                            搜索
                          </Chip>
                        )}
                        {p.supports_review && (
                          <Chip size="sm" variant="flat" className="h-5 text-[10px]">
                            评论
                          </Chip>
                        )}
                      </div>
                    </td>
                    <td className="py-2.5 px-3">
                      <div className="flex gap-1.5">
                        {(
                          [
                            { key: "official", label: "官方", color: "primary" },
                            { key: "community", label: "民间", color: "secondary" },
                            { key: "disabled", label: "禁用", color: "danger" },
                          ] as const
                        ).map((opt) => (
                          <Chip
                            key={opt.key}
                            size="sm"
                            variant={role === opt.key ? "solid" : "bordered"}
                            color={role === opt.key ? opt.color : "default"}
                            className="cursor-pointer h-6 text-[11px]"
                            onClick={() => setProviderRole(p.name, opt.key)}
                          >
                            {opt.label}
                          </Chip>
                        ))}
                      </div>
                    </td>
                    <td className="py-2.5 px-3">
                      <Switch
                        size="sm"
                        isDisabled={role === "disabled"}
                        isSelected={inPool && role !== "disabled"}
                        onValueChange={() => toggleProbePool(p.name)}
                      >
                        <span className="text-[11px] text-default-500">
                          {inPool && role !== "disabled" ? "参与探测" : "不参与"}
                        </span>
                      </Switch>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </CardBody>
      </Card>
    </div>
  );
};
