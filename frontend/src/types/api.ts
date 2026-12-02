/**
 * GeminiPet · 星汐 — 前后端 Wails IPC 契约类型定义
 *
 * 所有字段严格使用小写驼峰（camelCase），与 Go 后端各包的 `json:"..."` 标签保持 100% 一致，
 * 供即将装配的 `hub.go` 与 `app.go` 严格对齐。
 */

export type ThemeMode = 'system' | 'light' | 'dark';
export type SettingsSection = 'connection' | 'imageGen' | 'general';

export interface QQConfigRedacted {
  appId: string;
  appSecretConfigured: boolean;
  appSecretMasked: string;
  sandbox: boolean;
  ownerOpenId: string;
  allowC2c: string[];
  allowGroups: string[];
}

export interface AgyConfig {
  binaryPath: string;
  model: string;
  persistentStream: boolean;
  maxTurnsBeforeRotate: number;
  idleRotateMinutes: number;
  turnTimeoutSecs: number;
}

export interface ImageGenConfigRedacted {
  enabled: boolean;
  baseUrl: string;
  apiKeyConfigured: boolean;
  apiKeyMasked: string;
  model: string;
  quality: string;
  style: string;
  responseFormat: string;
  timeoutSecs: number;
}

export interface ChatConfig {
  debounceMs: number;
  maxBubblesC2c: number;
  maxBubblesGroup: number;
  minTypingDelayMs: number;
  maxTypingDelayMs: number;
  recentHistoryLimit: number;
}

export interface MemoryConfig {
  recallLimit: number;
  baseHalfLifeDays: number;
  consolidationThreshold: number;
}

export interface QuietHoursConfig {
  enabled: boolean;
  start: string;
  end: string;
}

export interface AutonomyConfig {
  proactiveEnabled: boolean;
  tickIntervalSecs: number;
  cooldownMinutes: number;
  maxProactivePerDay: number;
  maxProactivePerMonthPerUser: number;
  quietHours: QuietHoursConfig;
  timezone: string;
}

export interface PreferencesConfig {
  petName: string;
  ownerCall: string;
  extraHobbies: string[];
  extraDislikes: string[];
}

export interface RedactedAppConfig {
  enabled: boolean;
  dryRun: boolean;
  closeToTaskbar: boolean;
  persona: string;
  theme: ThemeMode;
  qq: QQConfigRedacted;
  agy: AgyConfig;
  imageGen: ImageGenConfigRedacted;
  chat: ChatConfig;
  memory: MemoryConfig;
  autonomy: AutonomyConfig;
  preferences: PreferencesConfig;
}

export interface CliStatus {
  installed: boolean;
  binaryPath: string;
  version: string;
  authenticated: boolean;
  error: string;
}

export interface ModelInfo {
  id: string;
  displayName: string;
  tier: string;
  recommended: boolean;
}

export interface BrainStatus {
  running: boolean;
  thinking: boolean;
  model: string;
  conversationId: string;
  turnCount: number;
  lastDurationSecs: number;
  lastCacheReadTokens: number;
  lastTotalTokens: number;
  lastError: string;
}

export type QQConnectionState =
  | 'disconnected'
  | 'connecting'
  | 'connected'
  | 'reconnecting'
  | 'error'
  | string;

export interface ConnectionStatus {
  state: QQConnectionState;
  botId: string;
  botUsername: string;
  error: string;
  lastEventAt: string;
  reconnectCount: number;
}

export interface PairingStatus {
  code: string;
  expiresAt: string;
  ownerOpenId: string;
  paired: boolean;
}

export interface PersonaSummary {
  id: string;
  name: string;
  nicknames: string[];
  tags: string[];
  favoriteFood: string;
  hobbies: string[];
  dislikes: string[];
  filePath: string;
}

export interface PersonaCard extends PersonaSummary {
  rawMarkdown: string;
  body: string;
}

/** 六维心情向量，每维范围 0..1 */
export interface MoodVector {
  energy: number;
  warmth: number;
  playfulness: number;
  focus: number;
  fatigue: number;
  closeness: number;
}

export interface MoodSnapshot {
  vector: MoodVector;
  label: string;
  dominant: string;
  updatedAt: string;
}

export type AttachmentKind = 'image' | 'sticker' | 'generated';

export interface MessageAttachment {
  kind: AttachmentKind | string;
  url: string;
  localPath?: string;
  name?: string;
  mimeType?: string;
  width?: number;
  height?: number;
  prompt?: string;
}

export interface Sticker {
  id: string;
  name: string;
  tags: string[];
  fileName: string;
  url: string;
  builtin: boolean;
  createdAt: string;
}

export interface DrawingState {
  active: boolean;
  prompt: string;
}

export interface GenerateImageResult {
  attachment: MessageAttachment;
  messages: ConversationMessage[];
  sentToQQ: boolean;
  error: string;
}

export interface ConversationMessage {
  id: string;
  channel: string;
  peerId: string;
  senderId: string;
  senderName: string;
  direction: 'in' | 'out' | string;
  text: string;
  attachments?: MessageAttachment[];
  timestamp: string;
  moodLabel: string;
}

export interface RoutineState {
  period: string;
  label: string;
  activity: string;
  hint: string;
  beijingTime: string;
  dateStr?: string;
  weekday?: string;
  isWeekend?: boolean;
  dailyVibe?: string;
}

export interface ProactiveQuotaStatus {
  proactiveEnabled: boolean;
  inQuietHours: boolean;
  cooldownRemainingMinutes: number;
  dailyUsed: number;
  dailyLimit: number;
  monthlyC2cUsed: number;
  monthlyC2cLimit: number;
  passiveWindowActive: boolean;
}

export interface DiagnosticLogEntry {
  id?: string;
  timestamp: string;
  level: 'info' | 'warn' | 'error' | 'debug' | string;
  source?: string;
  message: string;
}

/**
 * GetDashboardSnapshot() 返回的完整控制台聚合快照
 */
export interface DashboardSnapshot {
  config: RedactedAppConfig;
  cliStatus: CliStatus;
  brainStatus: BrainStatus;
  qqStatus: ConnectionStatus;
  pairing: PairingStatus;
  persona: PersonaSummary;
  mood: MoodSnapshot;
  messages: ConversationMessage[];
  stickers: Sticker[];
  routine: RoutineState;
  quota: ProactiveQuotaStatus;
  recentLogs: DiagnosticLogEntry[];
}

export interface ReplyBubble {
  text: string;
  typingDelayMs: number;
}

/**
 * SendDesktopChat / SimulateQQMessage 返回结构
 * replyBubbles 兼容 string[] 或 ReplyBubble[]
 */
export interface DesktopChatResult {
  replyBubbles: Array<string | ReplyBubble>;
  silence: boolean;
  silenceReason?: string;
  mood: MoodSnapshot;
  messages: ConversationMessage[];
  error: string;
}

export type PetInteractKind = 'pat' | 'feed' | 'praise' | 'rest' | string;

export interface PetInteractResult {
  kind: string;
  reaction: string;
  mood: MoodSnapshot;
  messages?: ConversationMessage[];
}

export type MemoryKind = 'preference' | 'fact' | 'event' | 'relation' | 'boundary';
export type MemoryStatus = 'active' | 'obsolete' | 'forgotten';

export interface MemoryFact {
  id: string;
  personId?: string;
  kind: MemoryKind | string;
  content: string;
  keywords: string[];
  importance: number;
  stabilityDays: number;
  recallCount: number;
  status: MemoryStatus | string;
  supersededBy: string;
  createdAt: string;
  lastRecalledAt: string;
  updatedAt: string;
  source: string;
}

export interface PersonProfile {
  personId: string;
  role: string;
  displayName: string;
  nickname: string;
  relationship: string;
  traits: string[];
  preferences: string[];
  notes: string;
  affinity: number;
  attitudeLabel: string;
  affinityReason: string;
  affinityUpdatedAt: string;
  lastAffinityDelta?: number;
  lastInteractionAt: string;
  messageCount: number;
}

export interface ConsolidateResult {
  consolidatedCount: number;
  newFacts: MemoryFact[];
  summary: string;
}

export interface FrontendDiaryEntry {
  id: string;
  timestamp: string;
  content: string;
  tags: string[];
  moodLabel: string;
}

export interface AuditEntry {
  id: string;
  timestamp: string;
  kind: string;
  detail: string;
  allowed: boolean;
  reason: string;
}

export interface AutonomyLogsPayload {
  diary: FrontendDiaryEntry[];
  audit: AuditEntry[];
  diaryTotal?: number;
  auditTotal?: number;
  quota: ProactiveQuotaStatus;
  routine: RoutineState;
}

export interface DiaryPage {
  items: FrontendDiaryEntry[];
  total: number;
  page: number;
  pageSize: number;
  totalPages: number;
}

export interface AutonomyTickResult {
  triggered: boolean;
  action: string;
  reason: string;
  diary?: FrontendDiaryEntry;
  outbound?: OutboundDecision;
  routine?: RoutineState;
  quota?: ProactiveQuotaStatus;
}

export interface OutboundDecision {
  allowed: boolean;
  mode: string;
  reason: string;
  usedPassiveWindow?: boolean;
  sent?: boolean;
  quota?: ProactiveQuotaStatus;
}

/** Wails 后端推送事件名称常量 */
export const WAILS_EVENTS = {
  CHAT_UPDATED: 'chat:updated',
  CONFIG_UPDATED: 'config:updated',
  CLI_STATUS: 'cli:status',
  BRAIN_STATUS: 'brain:status',
  BRAIN_THINKING: 'brain:thinking',
  QQ_STATUS: 'qq:status',
  PET_MOOD: 'pet:mood',
  PET_ACTIVITY: 'pet:activity',
  PET_DRAWING: 'pet:drawing',
  PROFILES_UPDATED: 'memory:profiles',
  APP_LOG: 'app:log',
} as const;

export type WailsEventName = (typeof WAILS_EVENTS)[keyof typeof WAILS_EVENTS];

/** Wails App 绑定接口签名（与 app.go 方法名与参数位置完全一致） */
export interface WailsAppBridge {
  GetDashboardSnapshot(): Promise<DashboardSnapshot>;
  UpdateConfig(patchJson: string): Promise<RedactedAppConfig>;
  ProbeAgy(customPath: string): Promise<CliStatus>;
  ListAgyModels(customPath: string): Promise<ModelInfo[]>;
  RefreshAgyModels?(customPath: string): Promise<ModelInfo[]>;
  RestartBrain(): Promise<BrainStatus>;
  GetDiagnosticLogs(limit: number): Promise<DiagnosticLogEntry[]>;
  QQConnect(): Promise<ConnectionStatus>;
  QQDisconnect(): Promise<ConnectionStatus>;
  CreatePairCode(): Promise<PairingStatus>;
  SendDesktopChat(text: string): Promise<DesktopChatResult>;
  SendDesktopChatWithImage(text: string, imageDataUrl: string, fileName: string): Promise<DesktopChatResult>;
  SimulateQQMessage(scope: string, senderId: string, text: string): Promise<DesktopChatResult>;
  GetTimelineMessages(channel: string, limit: number): Promise<ConversationMessage[]>;
  ListPersonas(): Promise<PersonaSummary[]>;
  LoadPersonaDetail(id: string): Promise<PersonaCard>;
  SavePersonaCard(id: string, markdown: string): Promise<PersonaCard>;
  ShiftMood(deltaJson: string): Promise<MoodSnapshot>;
  InteractPet(kind: string): Promise<PetInteractResult>;
  MemoryList(status: string, query: string, limit: number): Promise<MemoryFact[]>;
  MemoryListByPerson(status: string, personId: string, query: string, limit: number): Promise<MemoryFact[]>;
  MemoryRemember(inputJson: string): Promise<MemoryFact>;
  MemoryForget(id: string): Promise<MemoryFact>;
  MemoryRestore(id: string): Promise<MemoryFact>;
  MemoryListProfiles(): Promise<PersonProfile[]>;
  MemoryUpdateProfile(
    personId: string,
    displayName: string,
    nickname: string,
    notes: string,
    traits: string[],
  ): Promise<PersonProfile>;
  MemoryAdjustProfileAffinity(personId: string, delta: number, reason: string): Promise<PersonProfile>;
  MemoryConsolidateNow(): Promise<ConsolidateResult>;
  AutonomyGetLogs(limit: number): Promise<AutonomyLogsPayload>;
  AutonomyListDiaries(page: number, pageSize: number): Promise<DiaryPage>;
  AutonomyTriggerTick(): Promise<AutonomyTickResult>;
  AutonomyAddDiary(text: string, tags: string[]): Promise<FrontendDiaryEntry>;
  AutonomySendProactive(
    scope: string,
    targetOpenId: string,
    text: string,
    bypassQuietHours: boolean,
  ): Promise<OutboundDecision>;
  ListStickers(): Promise<Sticker[]>;
  AddSticker(name: string, tags: string[], imageDataUrl: string, fileName: string): Promise<Sticker>;
  SaveMediaAsSticker(mediaUrl: string, name: string, tags: string[]): Promise<Sticker>;
  DeleteSticker(id: string): Promise<void>;
  SendSticker(stickerId: string, sendToQQ: boolean): Promise<DesktopChatResult>;
  GenerateImageNow(prompt: string, sendToQQ: boolean): Promise<GenerateImageResult>;
  QuitApp(): Promise<void>;
}
