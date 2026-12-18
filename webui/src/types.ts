export interface ProviderGroups {
  official: string[];
  community: string[];
  disabled: string[];
}

export interface ProbePoolConfig {
  official: string[];
  community: string[];
}

export interface ImageFallbackConfig {
  enabled: boolean;
  min_width: number;
  min_height: number;
  min_bytes: number;
  detect_placeholder: boolean;
}

export interface FieldRule {
  order: string[];
  mode: "first_non_empty" | "merge_unique" | "longest" | string;
}

export interface RoutingRule {
  id: string;
  pattern: string;
  match_type: "prefix" | "regex" | string;
  aliases?: string[];
  provider_formats?: Record<string, string>;
  origin: "preset" | "auto" | "manual" | string;
  locked: boolean;
  official: string[];
  community: string[];
  field_overrides?: Record<string, FieldRule>;
  note?: string;
  hit_count?: number;
  sample_numbers?: string[];
  updated_at?: string;
}

export interface FusionConfig {
  version: number;
  enabled: boolean;
  auto_use_fusion: boolean;
  auto_learn: boolean;
  fallback_probe_on_miss: boolean;
  groups: ProviderGroups;
  probe_pool: ProbePoolConfig;
  image_fallback: ImageFallbackConfig;
  field_policy: Record<string, FieldRule>;
  rules: RoutingRule[];
}

export interface ProviderMeta {
  name: string;
  url: string;
  priority: number;
  group: string;
  supports_search: boolean;
  supports_review: boolean;
}

export interface ConfigPayload {
  config: FusionConfig;
  config_path: string;
  persisted: boolean;
  providers: ProviderMeta[];
}

export interface MovieInfo {
  id: string;
  number: string;
  title: string;
  summary: string;
  provider: string;
  homepage: string;
  director: string;
  actors: string[];
  thumb_url: string;
  big_thumb_url: string;
  cover_url: string;
  big_cover_url: string;
  preview_video_url: string;
  preview_video_hls_url: string;
  preview_images: string[];
  maker: string;
  label: string;
  series: string;
  genres: string[];
  score: number;
  runtime: number;
  release_date: string;
}

export interface RoutingKey {
  canonical_number: string;
  raw_number?: string;
  key: string;
  suffix?: string;
  match_type: string;
  variants?: string[];
}

export interface ProviderTrace {
  provider: string;
  group: string;
  status:
    | "hit"
    | "miss"
    | "error"
    | "cooldown"
    | "skipped_rule"
    | "skipped_format"
    | "disabled"
    | string;
  reason?: string;
  duration_ms: number;
  retry_after?: string;
  query_used?: string;
  matched_id?: string;
  matched_number?: string;
  info?: MovieInfo;
}

export interface FieldCandidate {
  provider: string;
  value: unknown;
}

export interface FieldTrace {
  field: string;
  mode: string;
  winner: string;
  winners?: string[];
  value: unknown;
  candidates?: FieldCandidate[];
}

export interface ImageProbeResult {
  target: "cover" | "thumb" | string;
  kind: string;
  provider: string;
  url: string;
  status: "ok" | "http_error" | "decode_error" | "too_small" | "placeholder" | string;
  http_status?: number;
  width?: number;
  height?: number;
  bytes?: number;
  selected: boolean;
  error?: string;
  duration_ms: number;
}

export interface FusionTrace {
  query: string;
  routing_key: RoutingKey;
  matched_rule?: RoutingRule;
  used_cold_start_probe: boolean;
  used_fallback_probe: boolean;
  rule_action: string;
  providers: ProviderTrace[];
  merged?: MovieInfo;
  field_traces?: Record<string, FieldTrace>;
  image_probes?: ImageProbeResult[];
  total_duration_ms: number;
}

export interface DebugRequest {
  query: string;
  skip_cache: boolean;
  probe_images: boolean;
  apply_auto_learn: boolean;
  draft_config?: FusionConfig;
}

export interface ScheduledProvider {
  provider: string;
  group: string;
}

export interface ProgressEvent {
  type:
    | "start"
    | "routing"
    | "provider_done"
    | "fallback_start"
    | "merged"
    | "image_probe"
    | "complete"
    | "error"
    | string;
  elapsed_ms: number;
  phase?: string;
  message?: string;
  completed?: number;
  total?: number;
  routing_key?: RoutingKey;
  matched_rule?: RoutingRule;
  used_cold_start_probe?: boolean;
  rule_action?: string;
  scheduled?: ScheduledProvider[];
  skipped?: ProviderTrace[];
  provider?: ProviderTrace;
  merged?: MovieInfo;
  field_traces?: Record<string, FieldTrace>;
  image_probe?: ImageProbeResult;
  trace?: FusionTrace;
}

export interface ProvidersPayload {
  actor_providers: Record<string, string>;
  movie_providers: Record<string, string>;
}

export interface ActorSearchResult {
  id: string;
  name: string;
  provider: string;
  homepage: string;
  aliases?: string[];
  images?: string[];
}

export interface ActorInfo {
  id: string;
  name: string;
  provider: string;
  homepage: string;
  summary?: string;
  hobby?: string;
  skill?: string;
  blood_type?: string;
  cup_size?: string;
  measurements?: string;
  nationality?: string;
  height?: number;
  aliases?: string[];
  images?: string[];
  birthday?: string;
  debut_date?: string;
}
