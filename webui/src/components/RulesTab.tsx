import React, { useMemo, useState } from "react";
import {
  Button,
  Card,
  CardBody,
  Chip,
  Input,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
  Select,
  SelectItem,
  Switch,
  Textarea,
  Tooltip,
  useDisclosure,
} from "@heroui/react";
import {
  ArrowLeft,
  ArrowRight,
  Lock,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  Trash2,
  Unlock,
  X,
} from "lucide-react";
import { deleteFusionRule, reloadFusionConfig, upsertFusionRule } from "../api";
import type { FusionConfig, ProviderMeta, RoutingRule } from "../types";

interface RulesTabProps {
  config: FusionConfig;
  providers: ProviderMeta[];
  persisted: boolean;
  onConfigChanged: () => Promise<void>;
  onTestQuery: (query: string) => void;
  onToast: (kind: "success" | "danger" | "warning", message: string) => void;
}

const ORIGIN_META: Record<string, { label: string; color: "primary" | "success" | "default" }> = {
  manual: { label: "人工调配", color: "primary" },
  auto: { label: "自动入库", color: "success" },
  preset: { label: "内置预置", color: "default" },
};

const EMPTY_RULE: RoutingRule = {
  id: "",
  pattern: "",
  match_type: "prefix",
  aliases: [],
  provider_formats: {},
  origin: "manual",
  locked: true,
  official: [],
  community: [],
  note: "",
};

export const RulesTab: React.FC<RulesTabProps> = ({
  config,
  providers,
  persisted,
  onConfigChanged,
  onTestQuery,
  onToast,
}) => {
  const [search, setSearch] = useState("");
  const [originFilter, setOriginFilter] = useState("all");
  const [editing, setEditing] = useState<RoutingRule>(EMPTY_RULE);
  const [aliasInput, setAliasInput] = useState("");
  const [saving, setSaving] = useState(false);
  const [reloading, setReloading] = useState(false);
  const { isOpen, onOpen, onClose } = useDisclosure();

  const officialChoices = useMemo(
    () =>
      providers
        .filter((p) => p.group !== "community" && p.group !== "disabled")
        .map((p) => p.name),
    [providers]
  );

  const communityChoices = useMemo(
    () => providers.filter((p) => p.group === "community").map((p) => p.name),
    [providers]
  );

  const allProviderNames = useMemo(() => providers.map((p) => p.name), [providers]);

  const filteredRules = useMemo(() => {
    return (config.rules || []).filter((r) => {
      if (originFilter !== "all" && r.origin !== originFilter) return false;
      if (!search.trim()) return true;
      const q = search.trim().toLowerCase();
      return (
        r.pattern.toLowerCase().includes(q) ||
        (r.aliases || []).some((a) => a.toLowerCase().includes(q)) ||
        (r.note || "").toLowerCase().includes(q) ||
        r.official.some((p) => p.toLowerCase().includes(q)) ||
        r.community.some((p) => p.toLowerCase().includes(q))
      );
    });
  }, [config.rules, search, originFilter]);

  const openCreate = () => {
    setAliasInput("");
    setEditing({
      ...EMPTY_RULE,
      aliases: [],
      provider_formats: {},
      official: ["FANZA", "MGS"],
      community: ["AVBASE", "JavBus"],
    });
    onOpen();
  };

  const openEdit = (rule: RoutingRule) => {
    setAliasInput("");
    setEditing({
      ...rule,
      aliases: [...(rule.aliases || [])],
      provider_formats: { ...(rule.provider_formats || {}) },
      official: [...(rule.official || [])],
      community: [...(rule.community || [])],
    });
    onOpen();
  };

  const addAlias = () => {
    const tokens = aliasInput
      .split(/[,，\s]+/)
      .map((s) => s.trim().toUpperCase())
      .filter(Boolean);
    if (tokens.length === 0) return;
    setEditing((prev) => {
      const existing = prev.aliases || [];
      const merged = [...existing];
      for (const tok of tokens) {
        if (tok === prev.pattern.trim().toUpperCase()) continue;
        if (!merged.includes(tok)) merged.push(tok);
      }
      return { ...prev, aliases: merged };
    });
    setAliasInput("");
  };

  const removeAlias = (alias: string) => {
    setEditing((prev) => ({
      ...prev,
      aliases: (prev.aliases || []).filter((a) => a !== alias),
    }));
  };

  const setProviderFormat = (providerName: string, prefix: string) => {
    setEditing((prev) => {
      const nextFormats = { ...(prev.provider_formats || {}) };
      if (!prefix || prefix === "__auto__") {
        delete nextFormats[providerName];
      } else {
        nextFormats[providerName] = prefix;
      }
      return { ...prev, provider_formats: nextFormats };
    });
  };

  const handleSave = async () => {
    if (!editing.pattern.trim()) {
      onToast("warning", "请填写番号前缀或正则表达式");
      return;
    }
    setSaving(true);
    try {
      await upsertFusionRule({
        ...editing,
        origin: "manual",
      });
      await onConfigChanged();
      onClose();
      onToast("success", `规则 "${editing.pattern}" 已保存并生效`);
    } catch (err) {
      onToast("danger", `保存失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setSaving(false);
    }
  };

  const handleToggleLock = async (rule: RoutingRule) => {
    try {
      await upsertFusionRule({
        ...rule,
        locked: !rule.locked,
      });
      await onConfigChanged();
      onToast("success", rule.locked ? `已解锁规则 "${rule.pattern}"` : `已锁定规则 "${rule.pattern}"`);
    } catch (err) {
      onToast("danger", `更新失败：${err instanceof Error ? err.message : String(err)}`);
    }
  };

  const handleDelete = async (rule: RoutingRule) => {
    if (!window.confirm(`确认删除路由规则 "${rule.pattern}" 吗？`)) return;
    try {
      await deleteFusionRule(rule.id);
      await onConfigChanged();
      onToast("success", `已删除规则 "${rule.pattern}"`);
    } catch (err) {
      onToast("danger", `删除失败：${err instanceof Error ? err.message : String(err)}`);
    }
  };

  const handleReload = async () => {
    setReloading(true);
    try {
      await reloadFusionConfig();
      await onConfigChanged();
      onToast("success", "已从磁盘重新加载 fusion.yaml");
    } catch (err) {
      onToast("danger", `重载失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setReloading(false);
    }
  };

  const moveItem = (list: string[], idx: number, dir: -1 | 1): string[] => {
    const next = [...list];
    const target = idx + dir;
    if (target < 0 || target >= next.length) return next;
    [next[idx], next[target]] = [next[target], next[idx]];
    return next;
  };

  const addProvider = (field: "official" | "community", name: string) => {
    if (!name) return;
    setEditing((prev) => {
      if (prev[field].some((p) => p.toLowerCase() === name.toLowerCase())) return prev;
      return { ...prev, [field]: [...prev[field], name] };
    });
  };

  const removeProvider = (field: "official" | "community", name: string) => {
    setEditing((prev) => ({
      ...prev,
      [field]: prev[field].filter((p) => p !== name),
    }));
  };

  return (
    <div className="space-y-5">
      <Card className="border border-default-200/60 bg-content1/80">
        <CardBody className="p-4 flex flex-col md:flex-row md:items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2 flex-1">
            <Input
              value={search}
              onValueChange={setSearch}
              size="sm"
              placeholder="搜索前缀、备注或平台名..."
              startContent={<Search className="w-4 h-4 text-default-400" />}
              isClearable
              className="max-w-xs"
            />
            {[
              { key: "all", label: `全部 (${config.rules.length})` },
              {
                key: "manual",
                label: `人工 (${config.rules.filter((r) => r.origin === "manual").length})`,
              },
              {
                key: "auto",
                label: `自动入库 (${config.rules.filter((r) => r.origin === "auto").length})`,
              },
              {
                key: "preset",
                label: `预置 (${config.rules.filter((r) => r.origin === "preset").length})`,
              },
            ].map((f) => (
              <Chip
                key={f.key}
                size="sm"
                variant={originFilter === f.key ? "solid" : "flat"}
                color={originFilter === f.key ? "primary" : "default"}
                className="cursor-pointer"
                onClick={() => setOriginFilter(f.key)}
              >
                {f.label}
              </Chip>
            ))}
          </div>

          <div className="flex items-center gap-2">
            {persisted && (
              <Button
                size="sm"
                variant="flat"
                isLoading={reloading}
                startContent={!reloading ? <RefreshCw className="w-4 h-4" /> : undefined}
                onPress={handleReload}
              >
                从磁盘重载
              </Button>
            )}
            <Button
              size="sm"
              color="primary"
              startContent={<Plus className="w-4 h-4" />}
              onPress={openCreate}
            >
              新建路由规则
            </Button>
          </div>
        </CardBody>
      </Card>

      <Card className="border border-default-200/60 bg-content1/90">
        <CardBody className="p-0 overflow-x-auto">
          <table className="w-full text-left text-xs border-collapse">
            <thead>
              <tr className="border-b border-default-200 text-default-500 bg-default-100/40">
                <th className="py-3 px-4">匹配模式</th>
                <th className="py-3 px-3">来源 / 锁定</th>
                <th className="py-3 px-3">官方信源 (有序)</th>
                <th className="py-3 px-3">民间信源 (有序)</th>
                <th className="py-3 px-3">样本 / 命中</th>
                <th className="py-3 px-3">备注</th>
                <th className="py-3 px-4 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-default-100">
              {filteredRules.map((rule) => {
                const om = ORIGIN_META[rule.origin] || {
                  label: rule.origin,
                  color: "default" as const,
                };
                const sampleForTest =
                  rule.sample_numbers?.[0] ||
                  (rule.match_type === "prefix" ? `${rule.pattern}-001` : "");

                return (
                  <tr key={rule.id} className="hover:bg-default-100/40 align-middle">
                    <td className="py-3 px-4">
                      <div className="font-mono font-semibold text-sm">{rule.pattern}</div>
                      <div className="flex flex-wrap items-center gap-1 mt-1">
                        <span className="text-[11px] text-default-400">
                          {rule.match_type === "regex" ? "正则匹配" : "前缀匹配"}
                        </span>
                        {rule.aliases && rule.aliases.length > 0 && (
                          <Chip size="sm" variant="flat" color="warning" className="h-4 text-[10px]">
                            别名: {rule.aliases.join(", ")}
                          </Chip>
                        )}
                      </div>
                      {rule.provider_formats && Object.keys(rule.provider_formats).length > 0 && (
                        <div className="text-[10px] text-default-400 font-mono mt-1">
                          {Object.entries(rule.provider_formats)
                            .map(([k, v]) => {
                              const label =
                                v === "{full}" ? "全称" : v === "{short}" ? "简写" : v;
                              return `${k}→${label}`;
                            })
                            .join(" · ")}
                        </div>
                      )}
                    </td>
                    <td className="py-3 px-3">
                      <div className="flex items-center gap-1.5">
                        <Chip size="sm" variant="flat" color={om.color} className="h-5 text-[11px]">
                          {om.label}
                        </Chip>
                        <Tooltip content={rule.locked ? "已锁定，自动学习不会覆盖" : "未锁定，允许自动补充"}>
                          <Button
                            size="sm"
                            isIconOnly
                            variant="light"
                            onPress={() => handleToggleLock(rule)}
                          >
                            {rule.locked ? (
                              <Lock className="w-3.5 h-3.5 text-warning" />
                            ) : (
                              <Unlock className="w-3.5 h-3.5 text-default-400" />
                            )}
                          </Button>
                        </Tooltip>
                      </div>
                    </td>
                    <td className="py-3 px-3">
                      <div className="flex flex-wrap gap-1">
                        {rule.official?.length ? (
                          rule.official.map((p) => (
                            <Chip key={p} size="sm" color="primary" variant="flat" className="h-5 text-[11px]">
                              {p}
                            </Chip>
                          ))
                        ) : (
                          <span className="text-default-400">-</span>
                        )}
                      </div>
                    </td>
                    <td className="py-3 px-3">
                      <div className="flex flex-wrap gap-1">
                        {rule.community?.length ? (
                          rule.community.map((p) => (
                            <Chip key={p} size="sm" color="secondary" variant="flat" className="h-5 text-[11px]">
                              {p}
                            </Chip>
                          ))
                        ) : (
                          <span className="text-default-400">-</span>
                        )}
                      </div>
                    </td>
                    <td className="py-3 px-3">
                      <div className="text-default-600 font-mono">命中 {rule.hit_count || 0} 次</div>
                      {rule.sample_numbers && rule.sample_numbers.length > 0 && (
                        <div className="text-[11px] text-default-400 truncate max-w-[140px]">
                          {rule.sample_numbers.slice(0, 2).join(", ")}
                        </div>
                      )}
                    </td>
                    <td className="py-3 px-3 text-default-500 max-w-[200px] truncate" title={rule.note}>
                      {rule.note || "-"}
                    </td>
                    <td className="py-3 px-4 text-right whitespace-nowrap">
                      {sampleForTest && (
                        <Tooltip content={`用 ${sampleForTest} 去调试台测试`}>
                          <Button
                            size="sm"
                            isIconOnly
                            variant="light"
                            color="success"
                            onPress={() => onTestQuery(sampleForTest)}
                          >
                            <Play className="w-3.5 h-3.5" />
                          </Button>
                        </Tooltip>
                      )}
                      <Button size="sm" isIconOnly variant="light" onPress={() => openEdit(rule)}>
                        <Pencil className="w-3.5 h-3.5" />
                      </Button>
                      <Button
                        size="sm"
                        isIconOnly
                        variant="light"
                        color="danger"
                        onPress={() => handleDelete(rule)}
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </Button>
                    </td>
                  </tr>
                );
              })}
              {filteredRules.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-10 text-center text-default-400">
                    暂无匹配的路由规则
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </CardBody>
      </Card>

      {/* Create / Edit Rule Modal */}
      <Modal isOpen={isOpen} onClose={onClose} size="2xl" scrollBehavior="inside">
        <ModalContent>
          <ModalHeader>{editing.id ? `编辑规则：${editing.pattern}` : "新建路由规则"}</ModalHeader>
          <ModalBody className="space-y-4">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <Input
                label="主匹配模式（规范全称前缀）"
                placeholder="例如 259LUXU、ABW 或 ^\d{6}[-_]\d{3}$"
                value={editing.pattern}
                onValueChange={(v) => setEditing((prev) => ({ ...prev, pattern: v }))}
                className="sm:col-span-2"
              />
              <Select
                label="匹配类型"
                selectedKeys={[editing.match_type]}
                onSelectionChange={(keys) => {
                  const val = Array.from(keys)[0] as string;
                  if (val) setEditing((prev) => ({ ...prev, match_type: val }));
                }}
              >
                <SelectItem key="prefix">前缀 (prefix)</SelectItem>
                <SelectItem key="regex">正则 (regex)</SelectItem>
              </Select>
            </div>

            <div className="space-y-2.5 p-3.5 rounded-xl border border-default-200 bg-default-50/40">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <div className="text-xs font-semibold text-warning-600 dark:text-warning">
                    {editing.match_type === "regex"
                      ? "别名映射 (简写=全称) & 按平台查询格式"
                      : "等价别名 (Aliases) & 按平台查询格式"}
                  </div>
                  <div className="text-[11px] text-default-400">
                    {editing.match_type === "regex"
                      ? "正则规则默认已内置 18 组常见 MGS 素人映射（如 LUXU=259LUXU）；这里可继续补充自定义 简写=全称 映射，并为各平台指定用全称还是简写"
                      : "例如主前缀填 259LUXU、别名填 LUXU：搜任意一个都会命中本规则并规范输出全称 259LUXU-xxxx"}
                  </div>
                </div>
              </div>
              <div className="flex gap-2">
                <Input
                  size="sm"
                  variant="bordered"
                  placeholder={
                    editing.match_type === "regex"
                      ? "输入 简写=全称（如 LUXU=259LUXU），回车添加"
                      : "输入简写别名（如 LUXU），回车添加"
                  }
                  value={aliasInput}
                  onValueChange={setAliasInput}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      addAlias();
                    }
                  }}
                />
                <Button size="sm" variant="flat" color="warning" onPress={addAlias}>
                  添加别名
                </Button>
              </div>
              {(editing.aliases?.length || 0) > 0 && (
                <div className="flex flex-wrap gap-1.5">
                  {(editing.aliases || []).map((a) => (
                    <Chip
                      key={a}
                      size="sm"
                      color="warning"
                      variant="flat"
                      onClose={() => removeAlias(a)}
                    >
                      {a}
                    </Chip>
                  ))}
                </div>
              )}

              {(editing.official.length > 0 || editing.community.length > 0) && (
                <div className="pt-2 border-t border-default-200/70 space-y-2">
                  <div className="text-[11px] font-medium text-default-600">
                    按平台指定首选查询格式（留“自动”则会依次尝试全称与简写变体）：
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    {[...editing.official, ...editing.community].map((prov) => {
                      const current = editing.provider_formats?.[prov] || "__auto__";
                      const formatChoices =
                        editing.match_type === "regex"
                          ? ["__auto__", "{full}", "{short}"]
                          : Array.from(
                              new Set(
                                [
                                  "__auto__",
                                  "{full}",
                                  "{short}",
                                  editing.pattern.trim().toUpperCase(),
                                  ...(editing.aliases || []).filter((a) => !a.includes("=")),
                                ].filter(Boolean)
                              )
                            );
                      return (
                        <div
                          key={prov}
                          className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg border border-default-200 bg-content1"
                        >
                          <span className="text-xs font-medium truncate">{prov}</span>
                          <Select
                            aria-label={`${prov} preferred prefix`}
                            size="sm"
                            className="w-44"
                            selectedKeys={[current]}
                            onSelectionChange={(keys) => {
                              const val = Array.from(keys)[0] as string;
                              if (val) setProviderFormat(prov, val);
                            }}
                          >
                            {formatChoices.map((fc) => (
                              <SelectItem key={fc}>
                                {fc === "__auto__"
                                  ? "自动双变体回退"
                                  : fc === "{full}"
                                  ? "规范全称 (259LUXU)"
                                  : fc === "{short}"
                                  ? "去数字简写 (LUXU)"
                                  : fc}
                              </SelectItem>
                            ))}
                          </Select>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>

            {/* Official Providers Ordered Editor */}
            <div className="space-y-2 p-3 rounded-xl border border-default-200 bg-default-50/40">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-primary">官方信源（按优先顺序）</span>
                <Select
                  aria-label="添加官方源"
                  size="sm"
                  placeholder="+ 添加官方源"
                  className="max-w-[180px]"
                  selectedKeys={[]}
                  onSelectionChange={(keys) => {
                    const val = Array.from(keys)[0] as string;
                    addProvider("official", val);
                  }}
                >
                  {(officialChoices.length ? officialChoices : allProviderNames).map((p) => (
                    <SelectItem key={p}>{p}</SelectItem>
                  ))}
                </Select>
              </div>
              <div className="flex flex-wrap gap-2">
                {editing.official.map((p, idx) => (
                  <div
                    key={p}
                    className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full bg-primary/15 text-primary text-xs font-medium"
                  >
                    <button
                      type="button"
                      disabled={idx === 0}
                      className="disabled:opacity-30 hover:text-primary-700"
                      onClick={() =>
                        setEditing((prev) => ({
                          ...prev,
                          official: moveItem(prev.official, idx, -1),
                        }))
                      }
                    >
                      <ArrowLeft className="w-3 h-3" />
                    </button>
                    <span>{p}</span>
                    <button
                      type="button"
                      disabled={idx === editing.official.length - 1}
                      className="disabled:opacity-30 hover:text-primary-700"
                      onClick={() =>
                        setEditing((prev) => ({
                          ...prev,
                          official: moveItem(prev.official, idx, 1),
                        }))
                      }
                    >
                      <ArrowRight className="w-3 h-3" />
                    </button>
                    <button
                      type="button"
                      className="ml-0.5 hover:text-danger"
                      onClick={() => removeProvider("official", p)}
                    >
                      <X className="w-3 h-3" />
                    </button>
                  </div>
                ))}
                {editing.official.length === 0 && (
                  <span className="text-xs text-default-400">未选择官方源</span>
                )}
              </div>
            </div>

            {/* Community Providers Ordered Editor */}
            <div className="space-y-2 p-3 rounded-xl border border-default-200 bg-default-50/40">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-secondary">民间信源（按优先顺序）</span>
                <Select
                  aria-label="添加民间源"
                  size="sm"
                  placeholder="+ 添加民间源"
                  className="max-w-[180px]"
                  selectedKeys={[]}
                  onSelectionChange={(keys) => {
                    const val = Array.from(keys)[0] as string;
                    addProvider("community", val);
                  }}
                >
                  {(communityChoices.length ? communityChoices : allProviderNames).map((p) => (
                    <SelectItem key={p}>{p}</SelectItem>
                  ))}
                </Select>
              </div>
              <div className="flex flex-wrap gap-2">
                {editing.community.map((p, idx) => (
                  <div
                    key={p}
                    className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full bg-secondary/15 text-secondary text-xs font-medium"
                  >
                    <button
                      type="button"
                      disabled={idx === 0}
                      className="disabled:opacity-30"
                      onClick={() =>
                        setEditing((prev) => ({
                          ...prev,
                          community: moveItem(prev.community, idx, -1),
                        }))
                      }
                    >
                      <ArrowLeft className="w-3 h-3" />
                    </button>
                    <span>{p}</span>
                    <button
                      type="button"
                      disabled={idx === editing.community.length - 1}
                      className="disabled:opacity-30"
                      onClick={() =>
                        setEditing((prev) => ({
                          ...prev,
                          community: moveItem(prev.community, idx, 1),
                        }))
                      }
                    >
                      <ArrowRight className="w-3 h-3" />
                    </button>
                    <button
                      type="button"
                      className="ml-0.5 hover:text-danger"
                      onClick={() => removeProvider("community", p)}
                    >
                      <X className="w-3 h-3" />
                    </button>
                  </div>
                ))}
                {editing.community.length === 0 && (
                  <span className="text-xs text-default-400">未选择民间源</span>
                )}
              </div>
            </div>

            <Textarea
              label="备注"
              minRows={2}
              placeholder="例如：Prestige 蚊香社，MGS/FANZA 抓剧情，AVBASE/JAVBus 校准演员真名"
              value={editing.note || ""}
              onValueChange={(v) => setEditing((prev) => ({ ...prev, note: v }))}
            />

            <Switch
              size="sm"
              isSelected={editing.locked}
              onValueChange={(v) => setEditing((prev) => ({ ...prev, locked: v }))}
            >
              <span className="text-xs">锁定该规则（防止后续自动学习覆盖你的手动配置）</span>
            </Switch>
          </ModalBody>
          <ModalFooter>
            <Button variant="flat" onPress={onClose}>
              取消
            </Button>
            <Button color="primary" isLoading={saving} onPress={handleSave}>
              保存并落盘
            </Button>
          </ModalFooter>
        </ModalContent>
      </Modal>
    </div>
  );
};
