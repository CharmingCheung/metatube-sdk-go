import React, { useCallback, useEffect, useState } from "react";
import {
  Button,
  Chip,
  Input,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
  Navbar,
  NavbarBrand,
  NavbarContent,
  Spinner,
  Tab,
  Tabs,
  Tooltip,
  useDisclosure,
} from "@heroui/react";
import {
  FlaskConical,
  HardDrive,
  KeyRound,
  Moon,
  Route as RouteIcon,
  Sliders,
  Sparkles,
  Sun,
  Users,
} from "lucide-react";
import {
  ApiError,
  getAuthStatus,
  getFusionConfig,
  getStoredToken,
  setStoredToken,
} from "./api";
import { ActorsTab, type ActorSeedQuery } from "./components/ActorsTab";
import { PlaygroundTab } from "./components/PlaygroundTab";
import { PolicyTab } from "./components/PolicyTab";
import { RulesTab } from "./components/RulesTab";
import type { ConfigPayload, FusionConfig } from "./types";

interface ToastState {
  kind: "success" | "danger" | "warning";
  message: string;
}

export default function App() {
  const [dark, setDark] = useState(true);
  const [activeTab, setActiveTab] = useState<string>("playground");
  const [debugSeedQuery, setDebugSeedQuery] = useState<string>("");
  const [actorSeedQuery, setActorSeedQuery] = useState<ActorSeedQuery | null>(null);
  const [authRequired, setAuthRequired] = useState(false);
  const [tokenInput, setTokenInput] = useState(getStoredToken());
  const [payload, setPayload] = useState<ConfigPayload | null>(null);
  const [loading, setLoading] = useState(true);
  const [toast, setToast] = useState<ToastState | null>(null);
  const { isOpen: isAuthOpen, onOpen: onAuthOpen, onClose: onAuthClose } = useDisclosure();

  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
  }, [dark]);

  const showToast = useCallback((kind: ToastState["kind"], message: string) => {
    setToast({ kind, message });
    window.setTimeout(() => {
      setToast((cur) => (cur?.message === message ? null : cur));
    }, 4000);
  }, []);

  const loadConfig = useCallback(async () => {
    setLoading(true);
    try {
      const auth = await getAuthStatus();
      setAuthRequired(auth.auth_required);
      const data = await getFusionConfig();
      setPayload(data);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setAuthRequired(true);
        onAuthOpen();
      } else {
        showToast("danger", `加载配置失败：${err instanceof Error ? err.message : String(err)}`);
      }
    } finally {
      setLoading(false);
    }
  }, [onAuthOpen, showToast]);

  useEffect(() => {
    loadConfig();
  }, [loadConfig]);

  const handleSaveToken = async () => {
    setStoredToken(tokenInput);
    onAuthClose();
    await loadConfig();
  };

  const handleConfigSaved = (next: FusionConfig) => {
    setPayload((prev) => (prev ? { ...prev, config: next } : prev));
  };

  const handleJumpToDebug = (q: string) => {
    setDebugSeedQuery(q);
    setActiveTab("playground");
  };

  const handleJumpToActor = (name: string) => {
    setActorSeedQuery((prev) => ({ text: name, seq: (prev?.seq || 0) + 1 }));
    setActiveTab("actors");
  };

  return (
    <div className="min-h-screen bg-background text-foreground relative">
      <div className="pointer-events-none fixed inset-x-0 top-0 h-72 bg-gradient-to-b from-primary/10 via-secondary/5 to-transparent" />
      <Navbar
        isBordered
        maxWidth="xl"
        className="bg-background/80 backdrop-blur-lg sticky top-0 z-40"
      >
        <NavbarBrand className="gap-2.5">
          <div className="w-8 h-8 rounded-lg bg-gradient-to-br from-primary to-secondary flex items-center justify-center text-white shadow-sm">
            <Sparkles className="w-4 h-4" />
          </div>
          <div>
            <p className="font-bold text-sm leading-tight">MetaTube Fusion Studio</p>
            <p className="text-[11px] text-default-500">多源智能路由 · 字段融合 · 调试台</p>
          </div>
        </NavbarBrand>

        <NavbarContent justify="end" className="gap-2">
          {payload && (
            <div className="hidden md:flex items-center gap-2">
              <Chip
                size="sm"
                variant="flat"
                color={payload.config.enabled ? "success" : "default"}
              >
                Fusion: {payload.config.enabled ? "ON" : "OFF"}
              </Chip>
              {payload.config.auto_use_fusion && payload.config.enabled && (
                <Chip size="sm" variant="flat" color="primary">
                  Auto → Fusion
                </Chip>
              )}
              <Tooltip
                content={
                  payload.persisted
                    ? `挂载落盘路径：${payload.config_path}`
                    : "未设置 --fusion-config / FUSION_CONFIG，当前仅内存生效"
                }
              >
                <Chip
                  size="sm"
                  variant="bordered"
                  color={payload.persisted ? "success" : "warning"}
                  startContent={<HardDrive className="w-3 h-3" />}
                >
                  {payload.persisted ? "已挂载落盘" : "内存模式"}
                </Chip>
              </Tooltip>
            </div>
          )}

          {authRequired && (
            <Button
              size="sm"
              variant="flat"
              startContent={<KeyRound className="w-3.5 h-3.5" />}
              onPress={onAuthOpen}
            >
              Token
            </Button>
          )}

          <Button
            size="sm"
            isIconOnly
            variant="light"
            aria-label="Toggle theme"
            onPress={() => setDark((d) => !d)}
          >
            {dark ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
          </Button>
        </NavbarContent>
      </Navbar>

      {/* Toast Notification */}
      {toast && (
        <div className="fixed bottom-5 right-5 z-50 max-w-md">
          <Chip
            size="lg"
            color={toast.kind}
            variant="solid"
            className="shadow-lg px-3 py-5 text-sm"
            onClose={() => setToast(null)}
          >
            {toast.message}
          </Chip>
        </div>
      )}

      <main className="max-w-7xl mx-auto px-4 sm:px-6 py-6">
        {loading && !payload ? (
          <div className="py-24 flex flex-col items-center gap-3">
            <Spinner size="lg" color="primary" />
            <p className="text-sm text-default-500">正在加载 Fusion 配置...</p>
          </div>
        ) : payload ? (
          <Tabs
            selectedKey={activeTab}
            onSelectionChange={(k) => setActiveTab(String(k))}
            color="primary"
            variant="solid"
            size="md"
            classNames={{
              tabList: "mb-5 bg-content1 border border-default-200/70 p-1",
            }}
          >
            <Tab
              key="playground"
              title={
                <div className="flex items-center gap-1.5">
                  <FlaskConical className="w-4 h-4" />
                  <span>刮削调试台</span>
                </div>
              }
            >
              <PlaygroundTab
                config={payload.config}
                providers={payload.providers}
                initialQuery={debugSeedQuery}
                onConfigChanged={loadConfig}
                onSearchActor={handleJumpToActor}
                onToast={showToast}
              />
            </Tab>

            <Tab
              key="actors"
              title={
                <div className="flex items-center gap-1.5">
                  <Users className="w-4 h-4" />
                  <span>女优查询</span>
                </div>
              }
            >
              <ActorsTab initialQuery={actorSeedQuery} onToast={showToast} />
            </Tab>

            <Tab
              key="rules"
              title={
                <div className="flex items-center gap-1.5">
                  <RouteIcon className="w-4 h-4" />
                  <span>路由规则库 ({payload.config.rules.length})</span>
                </div>
              }
            >
              <RulesTab
                config={payload.config}
                providers={payload.providers}
                persisted={payload.persisted}
                onConfigChanged={loadConfig}
                onTestQuery={handleJumpToDebug}
                onToast={showToast}
              />
            </Tab>

            <Tab
              key="policy"
              title={
                <div className="flex items-center gap-1.5">
                  <Sliders className="w-4 h-4" />
                  <span>全局字段策略</span>
                </div>
              }
            >
              <PolicyTab
                config={payload.config}
                providers={payload.providers}
                onConfigSaved={handleConfigSaved}
                onToast={showToast}
              />
            </Tab>
          </Tabs>
        ) : (
          <div className="py-24 text-center space-y-3">
            <p className="text-default-500">需要访问令牌以管理 Fusion 配置与调试台</p>
            <Button color="primary" onPress={onAuthOpen}>
              输入访问 Token
            </Button>
          </div>
        )}
      </main>

      {/* Token Modal */}
      <Modal isOpen={isAuthOpen} onClose={onAuthClose} backdrop="blur">
        <ModalContent>
          <ModalHeader className="flex items-center gap-2">
            <KeyRound className="w-5 h-5 text-primary" />
            <span>服务端访问认证</span>
          </ModalHeader>
          <ModalBody>
            <p className="text-xs text-default-500">
              当前服务端已启用 <code>--token</code> 认证，请输入对应的 Bearer Token（将保存在浏览器本地存储）。
            </p>
            <Input
              type="password"
              label="Access Token"
              placeholder="输入服务端 TOKEN"
              value={tokenInput}
              onValueChange={setTokenInput}
              onKeyDown={(e) => {
                if (e.key === "Enter") handleSaveToken();
              }}
            />
          </ModalBody>
          <ModalFooter>
            <Button variant="flat" onPress={onAuthClose}>
              取消
            </Button>
            <Button color="primary" onPress={handleSaveToken}>
              保存并连接
            </Button>
          </ModalFooter>
        </ModalContent>
      </Modal>
    </div>
  );
}
