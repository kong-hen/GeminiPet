import type {
  AuditEntry,
  AutonomyLogsPayload,
  AutonomyTickResult,
  BrainStatus,
  CliStatus,
  ConnectionStatus,
  ConsolidateResult,
  ConversationMessage,
  DashboardSnapshot,
  DesktopChatResult,
  DiagnosticLogEntry,
  DiaryPage,
  FrontendDiaryEntry,
  GenerateImageResult,
  MemoryFact,
  ModelInfo,
  MoodSnapshot,
  OutboundDecision,
  PairingStatus,
  PersonProfile,
  PersonaCard,
  PersonaSummary,
  PetInteractResult,
  RedactedAppConfig,
  Sticker,
  WailsAppBridge,
  WailsEventName,
} from '../types/api';

/** 判断当前是否运行在 Wails 桌面容器中 */
export function isWailsRuntime(): boolean {
  return typeof window !== 'undefined' && typeof window.go?.main?.App?.GetDashboardSnapshot === 'function';
}

function getBridge(): WailsAppBridge | null {
  const app = window.go?.main?.App;
  if (!app || typeof app.GetDashboardSnapshot !== 'function') {
    return null;
  }
  return app as unknown as WailsAppBridge;
}

/** 规范化错误信息 */
export function formatIpcError(err: unknown): string {
  if (err instanceof Error) return err.message;
  if (typeof err === 'string') return err;
  try {
    return JSON.stringify(err);
  } catch {
    return '未知通信错误';
  }
}

// ---------- 纯浏览器预览降级模拟状态 ----------

function nowIso(): string {
  return new Date().toISOString();
}

const mockState: {
  config: RedactedAppConfig;
  cliStatus: CliStatus;
  brainStatus: BrainStatus;
  qqStatus: ConnectionStatus;
  pairing: PairingStatus;
  personas: PersonaCard[];
  mood: MoodSnapshot;
  messages: ConversationMessage[];
  memories: MemoryFact[];
  profiles: PersonProfile[];
  diary: FrontendDiaryEntry[];
  audit: AuditEntry[];
  logs: DiagnosticLogEntry[];
  stickers: Sticker[];
} = {
  config: {
    enabled: true,
    dryRun: false,
    closeToTaskbar: true,
    persona: 'xingxi',
    theme: 'system',
    qq: {
      appId: '',
      appSecretConfigured: false,
      appSecretMasked: '',
      sandbox: true,
      ownerOpenId: '',
      allowC2c: [],
      allowGroups: [],
    },
    agy: {
      binaryPath: '',
      model: 'gemini-4-neon-xhigh',
      persistentStream: true,
      maxTurnsBeforeRotate: 40,
      idleRotateMinutes: 120,
      turnTimeoutSecs: 90,
    },
    imageGen: {
      enabled: false,
      baseUrl: '',
      apiKeyConfigured: false,
      apiKeyMasked: '',
      model: 'gpt-image-2.6',
      quality: '',
      style: '',
      responseFormat: '',
      timeoutSecs: 120,
    },
    chat: {
      debounceMs: 2200,
      maxBubblesC2c: 4,
      maxBubblesGroup: 5,
      minTypingDelayMs: 350,
      maxTypingDelayMs: 1800,
      recentHistoryLimit: 20,
    },
    memory: {
      recallLimit: 8,
      baseHalfLifeDays: 14,
      consolidationThreshold: 12,
    },
    autonomy: {
      proactiveEnabled: false,
      tickIntervalSecs: 300,
      cooldownMinutes: 90,
      maxProactivePerDay: 4,
      maxProactivePerMonthPerUser: 4,
      quietHours: { enabled: true, start: '23:30', end: '08:00' },
      timezone: 'Asia/Shanghai',
    },
    preferences: {
      petName: '星汐',
      ownerCall: '',
      extraHobbies: [],
      extraDislikes: [],
    },
  },
  cliStatus: {
    installed: false,
    binaryPath: 'agy',
    version: '预览模式（未接入 Wails 内核）',
    authenticated: false,
    error: '当前运行于浏览器预览模式，请通过 Wails 桌面客户端连接真实 Antigravity CLI。',
  },
  brainStatus: {
    running: false,
    thinking: false,
    model: 'gemini-4-neon-xhigh',
    conversationId: 'preview-session',
    turnCount: 0,
    lastDurationSecs: 0,
    lastCacheReadTokens: 0,
    lastTotalTokens: 0,
    lastError: '',
  },
  qqStatus: {
    state: 'disconnected',
    botId: '',
    botUsername: '星汐预览态',
    error: '',
    lastEventAt: '',
    reconnectCount: 0,
  },
  pairing: {
    code: '',
    expiresAt: '',
    ownerOpenId: '',
    paired: false,
  },
  personas: [
    {
      id: 'xingxi',
      name: '星汐',
      nicknames: ['汐汐', '小汐'],
      tags: ['灵动', '护短', '爱碎碎念', '夜猫子'],
      favoriteFood: '溏心蛋拌面',
      hobbies: ['收集复古耳机', '深夜听 City Pop', '追新番推理作', '路边喂流浪猫'],
      dislikes: ['熬夜不喝水', '敷衍的句号', '没味道的鸡胸肉'],
      filePath: 'personas/xingxi.md',
      body: '右耳侧藏了一缕银蓝挑染的女生，脖子上挂着银灰色复古头戴式耳机。',
      rawMarkdown: `---\nid: xingxi\nname: 星汐\nnicknames: [汐汐, 小汐]\ntags: [灵动, 护短, 爱碎碎念, 夜猫子]\nfavoriteFood: 溏心蛋拌面\nhobbies: [收集复古耳机, 深夜听 City Pop, 追新番推理作, 路边喂流浪猫]\ndislikes: [熬夜不喝水, 敷衍的句号, 没味道的鸡胸肉]\n---\n\n# 星汐（Xingxi）角色设定\n\n浏览器预览占位人格卡；在 Wails 客户端启动后将自动加载本地完整人格卡。`,
    },
  ],
  mood: {
    vector: {
      energy: 0.78,
      warmth: 0.84,
      playfulness: 0.65,
      focus: 0.7,
      fatigue: 0.18,
      closeness: 0.72,
    },
    label: '惬意微甜',
    dominant: 'warmth',
    updatedAt: nowIso(),
  },
  messages: [
    {
      id: 'preview-1',
      channel: 'desktop',
      peerId: 'owner',
      senderId: 'xingxi',
      senderName: '星汐',
      direction: 'out',
      text: '唔，桌面的灯亮起来啦。我在呢，今天有什么想聊的吗？',
      timestamp: nowIso(),
      moodLabel: '惬意微甜',
    },
  ],
  memories: [
    {
      id: 'mem-preview-1',
      personId: 'owner',
      kind: 'preference',
      content: '喜欢在工作台边听 City Pop 边整理思路',
      keywords: ['City Pop', '音乐', '习惯'],
      importance: 0.82,
      stabilityDays: 14,
      recallCount: 2,
      status: 'active',
      supersededBy: '',
      createdAt: nowIso(),
      lastRecalledAt: nowIso(),
      updatedAt: nowIso(),
      source: 'preview',
    },
    {
      id: 'mem-preview-2',
      personId: '',
      kind: 'fact',
      content: '深夜敲代码超过十一点会提醒对方喝一口温水',
      keywords: ['作息', '喝水', '关怀'],
      importance: 0.76,
      stabilityDays: 21,
      recallCount: 1,
      status: 'active',
      supersededBy: '',
      createdAt: nowIso(),
      lastRecalledAt: nowIso(),
      updatedAt: nowIso(),
      source: 'preview',
    },
  ],
  profiles: [
    {
      personId: 'owner',
      role: 'owner',
      displayName: '主人',
      nickname: '',
      relationship: '最信任的伙伴',
      traits: ['细致', '夜猫子'],
      preferences: ['极简桌面风'],
      notes: '浏览器预览档案',
      affinity: 60,
      attitudeLabel: '很喜欢',
      affinityReason: '一直陪在桌面旁边',
      affinityUpdatedAt: nowIso(),
      lastInteractionAt: nowIso(),
      messageCount: 1,
    },
  ],
  diary: [
    {
      id: 'diary-preview-1',
      timestamp: nowIso(),
      content: '耳机线今天乖乖绕好了，等主人一起开始工作。',
      tags: ['日常', '桌面'],
      moodLabel: '惬意微甜',
    },
    {
      id: 'diary-preview-2',
      timestamp: new Date(Date.now() - 86400_000).toISOString(),
      content: '傍晚楼下的三花猫蹭了蹭裤脚，回去的路上风也很舒服。',
      tags: ['evening_walk', '小猫'],
      moodLabel: '温柔松弛',
    },
    {
      id: 'diary-preview-3',
      timestamp: new Date(Date.now() - 86400_000 - 3600_000 * 4).toISOString(),
      content: '午饭后晒着窗边微光听了一会儿 City Pop。',
      tags: ['afternoon', '音乐'],
      moodLabel: '慵懒微醺',
    },
  ],
  audit: [
    {
      id: 'audit-preview-1',
      timestamp: nowIso(),
      kind: 'runtime_init',
      detail: '浏览器预览模式已就绪',
      allowed: true,
      reason: 'preview',
    },
  ],
  logs: [
    {
      id: 'log-1',
      timestamp: nowIso(),
      level: 'info',
      source: 'preview',
      message: '未检测到 Wails 原生宿主，已自动切换到纯浏览器预览模式。',
    },
  ],
  stickers: [
    {
      id: 'happy',
      name: '开心贴贴',
      tags: ['开心', '比心'],
      fileName: 'happy.jpg',
      url: '/media/stickers/happy.jpg',
      builtin: true,
      createdAt: nowIso(),
    },
  ],
};

function deepClone<T>(val: T): T {
  return JSON.parse(JSON.stringify(val)) as T;
}

function getPreviewModels(): ModelInfo[] {
  return [
    { id: 'gemini-4-neon-xhigh', displayName: 'Gemini 4 Neon XHigh', tier: '推荐旗舰', recommended: true },
    { id: 'gemini-4-neon-high', displayName: 'Gemini 4 Neon High', tier: '推荐均衡', recommended: true },
    { id: 'gemini-4-hydrogen-high', displayName: 'Gemini 4 Hydrogen High', tier: '高速轻量', recommended: true },
    { id: 'gemini-4-carbon-high', displayName: 'Gemini 4 Carbon High', tier: '标准模型', recommended: false },
  ];
}

function buildPreviewRoutine() {
  const now = new Date();
  const day = now.getDay();
  const weekdays = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, '0');
  const d = String(now.getDate()).padStart(2, '0');
  return {
    period: 'evening',
    label: '傍晚散步期',
    activity: '听着复古耳机看桌面微光',
    hint: '适合轻松聊天与工作复盘',
    beijingTime: now.toLocaleTimeString('zh-CN', { hour12: false }),
    dateStr: `${y}-${m}-${d}`,
    weekday: weekdays[day] ?? '周一',
    isWeekend: day === 0 || day === 6,
    dailyVibe: '楼下小猫晒完太阳正蜷在台阶边打盹，风里飘着淡淡烤栗子香',
  };
}

// ---------- 严格对齐 app.go 的 IPC 封装 ----------

export async function GetDashboardSnapshot(): Promise<DashboardSnapshot> {
  const bridge = getBridge();
  if (bridge) return bridge.GetDashboardSnapshot();
  return deepClone({
    config: mockState.config,
    cliStatus: mockState.cliStatus,
    brainStatus: mockState.brainStatus,
    qqStatus: mockState.qqStatus,
    pairing: mockState.pairing,
    persona: mockState.personas[0],
    mood: mockState.mood,
    messages: mockState.messages,
    stickers: mockState.stickers,
    routine: buildPreviewRoutine(),
    quota: {
      proactiveEnabled: mockState.config.autonomy.proactiveEnabled,
      inQuietHours: false,
      cooldownRemainingMinutes: 0,
      dailyUsed: 0,
      dailyLimit: mockState.config.autonomy.maxProactivePerDay,
      monthlyC2cUsed: 0,
      monthlyC2cLimit: mockState.config.autonomy.maxProactivePerMonthPerUser,
      passiveWindowActive: false,
    },
    recentLogs: mockState.logs,
  });
}

export async function UpdateConfig(patchJson: string): Promise<RedactedAppConfig> {
  const bridge = getBridge();
  if (bridge) return bridge.UpdateConfig(patchJson);
  const patch = JSON.parse(patchJson) as Record<string, unknown>;
  if (typeof patch.theme === 'string') {
    mockState.config.theme = patch.theme as RedactedAppConfig['theme'];
  }
  if (typeof patch.persona === 'string') {
    mockState.config.persona = patch.persona;
  }
  if (typeof patch.enabled === 'boolean') {
    mockState.config.enabled = patch.enabled;
  }
  if (typeof patch.dryRun === 'boolean') {
    mockState.config.dryRun = patch.dryRun;
  }
  if (typeof patch.closeToTaskbar === 'boolean') {
    mockState.config.closeToTaskbar = patch.closeToTaskbar;
  }
  if (patch.qq && typeof patch.qq === 'object') {
    const q = patch.qq as Record<string, unknown>;
    if (typeof q.appId === 'string') mockState.config.qq.appId = q.appId;
    if (typeof q.appSecret === 'string' && q.appSecret.length > 0) {
      mockState.config.qq.appSecretConfigured = true;
      mockState.config.qq.appSecretMasked = `****${q.appSecret.slice(-4)}`;
    }
    if (typeof q.sandbox === 'boolean') mockState.config.qq.sandbox = q.sandbox;
    if (typeof q.ownerOpenId === 'string') mockState.config.qq.ownerOpenId = q.ownerOpenId;
    if (Array.isArray(q.allowC2c)) mockState.config.qq.allowC2c = q.allowC2c.map(String);
    if (Array.isArray(q.allowGroups)) mockState.config.qq.allowGroups = q.allowGroups.map(String);
  }
  if (patch.agy && typeof patch.agy === 'object') {
    Object.assign(mockState.config.agy, patch.agy);
    mockState.brainStatus.model = mockState.config.agy.model;
  }
  if (patch.imageGen && typeof patch.imageGen === 'object') {
    const g = patch.imageGen as Record<string, unknown>;
    if (typeof g.enabled === 'boolean') mockState.config.imageGen.enabled = g.enabled;
    if (typeof g.baseUrl === 'string') mockState.config.imageGen.baseUrl = g.baseUrl.trim();
    if (typeof g.model === 'string') mockState.config.imageGen.model = g.model.trim();
    if (typeof g.quality === 'string') mockState.config.imageGen.quality = g.quality.trim();
    if (typeof g.style === 'string') mockState.config.imageGen.style = g.style.trim();
    if (typeof g.responseFormat === 'string') mockState.config.imageGen.responseFormat = g.responseFormat.trim();
    if (typeof g.timeoutSecs === 'number' && Number.isFinite(g.timeoutSecs)) {
      mockState.config.imageGen.timeoutSecs = g.timeoutSecs;
    }
    if (g.clearApiKey === true) {
      mockState.config.imageGen.apiKeyConfigured = false;
      mockState.config.imageGen.apiKeyMasked = '';
    } else if (typeof g.apiKey === 'string' && g.apiKey.trim().length > 0) {
      const k = g.apiKey.trim();
      mockState.config.imageGen.apiKeyConfigured = true;
      mockState.config.imageGen.apiKeyMasked = k.length <= 4 ? '****' : `${k.slice(0, 2)}****${k.slice(-2)}`;
    }
  }
  if (patch.preferences && typeof patch.preferences === 'object') {
    Object.assign(mockState.config.preferences, patch.preferences);
  }
  if (patch.chat && typeof patch.chat === 'object') {
    Object.assign(mockState.config.chat, patch.chat);
  }
  if (patch.memory && typeof patch.memory === 'object') {
    Object.assign(mockState.config.memory, patch.memory);
  }
  if (patch.autonomy && typeof patch.autonomy === 'object') {
    const a = patch.autonomy as Record<string, unknown>;
    if (a.quietHours && typeof a.quietHours === 'object') {
      Object.assign(mockState.config.autonomy.quietHours, a.quietHours);
    }
    Object.assign(mockState.config.autonomy, {
      ...a,
      quietHours: mockState.config.autonomy.quietHours,
    });
  }
  return deepClone(mockState.config);
}

export async function ProbeAgy(customPath: string): Promise<CliStatus> {
  const bridge = getBridge();
  if (bridge) return bridge.ProbeAgy(customPath);
  if (customPath) mockState.cliStatus.binaryPath = customPath;
  return deepClone(mockState.cliStatus);
}

export async function ListAgyModels(customPath: string): Promise<ModelInfo[]> {
  const bridge = getBridge();
  if (bridge) return bridge.ListAgyModels(customPath);
  return getPreviewModels();
}

export async function RefreshAgyModels(customPath: string): Promise<ModelInfo[]> {
  const bridge = getBridge();
  if (bridge && typeof bridge.RefreshAgyModels === 'function') {
    return bridge.RefreshAgyModels(customPath);
  }
  if (bridge) return bridge.ListAgyModels(customPath);
  return getPreviewModels();
}

export async function RestartBrain(): Promise<BrainStatus> {
  const bridge = getBridge();
  if (bridge) return bridge.RestartBrain();
  mockState.brainStatus.turnCount = 0;
  mockState.brainStatus.model = mockState.config.agy.model;
  mockState.logs.unshift({
    id: `log-${Date.now()}`,
    timestamp: nowIso(),
    level: 'info',
    source: 'brain',
    message: '预览模式已重置模拟会话上下文。',
  });
  return deepClone(mockState.brainStatus);
}

export async function GetDiagnosticLogs(limit: number): Promise<DiagnosticLogEntry[]> {
  const bridge = getBridge();
  if (bridge) return bridge.GetDiagnosticLogs(limit);
  return deepClone(mockState.logs.slice(0, limit));
}

export async function QQConnect(): Promise<ConnectionStatus> {
  const bridge = getBridge();
  if (bridge) return bridge.QQConnect();
  mockState.qqStatus.state = 'connected';
  mockState.qqStatus.lastEventAt = nowIso();
  return deepClone(mockState.qqStatus);
}

export async function QQDisconnect(): Promise<ConnectionStatus> {
  const bridge = getBridge();
  if (bridge) return bridge.QQDisconnect();
  mockState.qqStatus.state = 'disconnected';
  return deepClone(mockState.qqStatus);
}

export async function CreatePairCode(): Promise<PairingStatus> {
  const bridge = getBridge();
  if (bridge) return bridge.CreatePairCode();
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
  let code = '';
  for (let i = 0; i < 6; i += 1) {
    code += chars[Math.floor(Math.random() * chars.length)];
  }
  mockState.pairing = {
    code,
    expiresAt: new Date(Date.now() + 10 * 60 * 1000).toISOString(),
    ownerOpenId: mockState.config.qq.ownerOpenId,
    paired: Boolean(mockState.config.qq.ownerOpenId),
  };
  return deepClone(mockState.pairing);
}

export async function SendDesktopChatWithImage(
  text: string,
  imageDataUrl: string,
  fileName: string,
): Promise<DesktopChatResult> {
  const bridge = getBridge();
  if (bridge) return bridge.SendDesktopChatWithImage(text, imageDataUrl, fileName);
  const now = nowIso();
  mockState.messages.push({
    id: `in-${Date.now()}`,
    channel: 'desktop',
    peerId: 'owner',
    senderId: 'owner',
    senderName: mockState.config.preferences.ownerCall || '主人',
    direction: 'in',
    text: text || '[发来一张图片]',
    attachments: imageDataUrl ? [{ kind: 'image', url: imageDataUrl, name: fileName || 'image.png' }] : undefined,
    timestamp: now,
    moodLabel: mockState.mood.label,
  });
  const reply = '收到啦，不过我现在是纯浏览器预览模式，等进到 Wails 客户端里就能用真大脑陪你聊天和看图了。';
  mockState.messages.push({
    id: `out-${Date.now() + 1}`,
    channel: 'desktop',
    peerId: 'owner',
    senderId: 'xingxi',
    senderName: mockState.config.preferences.petName || '星汐',
    direction: 'out',
    text: reply,
    timestamp: nowIso(),
    moodLabel: mockState.mood.label,
  });
  return {
    replyBubbles: [{ text: reply, typingDelayMs: 420 }],
    silence: false,
    mood: deepClone(mockState.mood),
    messages: deepClone(mockState.messages),
    error: '',
  };
}

export async function SimulateQQMessage(
  scope: string,
  senderId: string,
  text: string,
): Promise<DesktopChatResult> {
  const bridge = getBridge();
  if (bridge) return bridge.SimulateQQMessage(scope, senderId, text);
  const now = nowIso();
  mockState.messages.push({
    id: `sim-in-${Date.now()}`,
    channel: scope === 'group' ? 'qq_group' : 'qq_c2c',
    peerId: senderId,
    senderId,
    senderName: senderId,
    direction: 'in',
    text,
    timestamp: now,
    moodLabel: mockState.mood.label,
  });
  const reply = `模拟收到来自 ${scope} (${senderId}) 的消息：${text}`;
  mockState.messages.push({
    id: `sim-out-${Date.now() + 1}`,
    channel: scope === 'group' ? 'qq_group' : 'qq_c2c',
    peerId: senderId,
    senderId: 'xingxi',
    senderName: mockState.config.preferences.petName || '星汐',
    direction: 'out',
    text: reply,
    timestamp: nowIso(),
    moodLabel: mockState.mood.label,
  });
  return {
    replyBubbles: [{ text: reply, typingDelayMs: 360 }],
    silence: false,
    mood: deepClone(mockState.mood),
    messages: deepClone(mockState.messages),
    error: '',
  };
}

function normalizeChannelFilter(channel: string): string {
  const c = channel.trim().toLowerCase();
  if (!c || c === 'all') return 'all';
  if (c === 'c2c') return 'qq_c2c';
  if (c === 'group') return 'qq_group';
  return c;
}

export async function GetTimelineMessages(
  channel: string,
  limit: number,
): Promise<ConversationMessage[]> {
  const bridge = getBridge();
  if (bridge && typeof bridge.GetTimelineMessages === 'function') {
    return bridge.GetTimelineMessages(channel, limit);
  }
  const normalized = normalizeChannelFilter(channel);
  const maxItems = limit > 0 ? limit : 50;
  if (bridge) {
    // 兼容旧版内核：回退读取快照中的最近消息并在前端按渠道过滤
    const snap = await bridge.GetDashboardSnapshot();
    const list = snap.messages ?? [];
    const filtered =
      normalized === 'all'
        ? list
        : list.filter((m) => normalizeChannelFilter(m.channel) === normalized);
    return filtered.slice(-maxItems);
  }
  const filtered =
    normalized === 'all'
      ? mockState.messages
      : mockState.messages.filter((m) => normalizeChannelFilter(m.channel) === normalized);
  return deepClone(filtered.slice(-maxItems));
}

export async function ListPersonas(): Promise<PersonaSummary[]> {
  const bridge = getBridge();
  if (bridge) return bridge.ListPersonas();
  return deepClone(mockState.personas);
}

export async function LoadPersonaDetail(id: string): Promise<PersonaCard> {
  const bridge = getBridge();
  if (bridge) return bridge.LoadPersonaDetail(id);
  const found = mockState.personas.find((p) => p.id === id) ?? mockState.personas[0];
  return deepClone(found);
}

export async function SavePersonaCard(id: string, markdown: string): Promise<PersonaCard> {
  const bridge = getBridge();
  if (bridge) return bridge.SavePersonaCard(id, markdown);
  const found = mockState.personas.find((p) => p.id === id) ?? mockState.personas[0];
  found.rawMarkdown = markdown;
  return deepClone(found);
}

export async function ShiftMood(deltaJson: string): Promise<MoodSnapshot> {
  const bridge = getBridge();
  if (bridge) return bridge.ShiftMood(deltaJson);
  const delta = JSON.parse(deltaJson) as Partial<MoodSnapshot['vector']>;
  for (const [k, v] of Object.entries(delta)) {
    const key = k as keyof MoodSnapshot['vector'];
    if (typeof v === 'number' && key in mockState.mood.vector) {
      mockState.mood.vector[key] = Math.min(1, Math.max(0, mockState.mood.vector[key] + v));
    }
  }
  mockState.mood.updatedAt = nowIso();
  return deepClone(mockState.mood);
}

export async function InteractPet(kind: string): Promise<PetInteractResult> {
  const bridge = getBridge();
  if (bridge) return bridge.InteractPet(kind);
  const reactions: Record<string, string> = {
    pat: '晃了晃脑袋，把耳机稍微往下拉了一点点。',
    feed: '眼睛一亮，把刚端过来的那碗溏心蛋拌面抱住。',
    praise: '嘴角藏不住笑，还故意装作在认真看屏幕。',
    rest: '把下巴枕在手臂上，呼吸慢慢轻了下来。',
  };
  const reaction = reactions[kind] ?? '朝你轻轻点了点头。';
  mockState.mood.vector.warmth = Math.min(1, mockState.mood.vector.warmth + 0.04);
  mockState.mood.vector.closeness = Math.min(1, mockState.mood.vector.closeness + 0.03);
  mockState.mood.updatedAt = nowIso();
  return {
    kind,
    reaction,
    mood: deepClone(mockState.mood),
    messages: deepClone(mockState.messages),
  };
}

export async function MemoryListByPerson(
  status: string,
  personId: string,
  query: string,
  limit: number,
): Promise<MemoryFact[]> {
  const bridge = getBridge();
  if (bridge && typeof bridge.MemoryListByPerson === 'function') {
    return bridge.MemoryListByPerson(status, personId, query, limit);
  }
  const matchPerson = (m: MemoryFact) => {
    if (!personId) return true;
    if (personId === '__global__') return !m.personId;
    return m.personId === personId;
  };
  if (bridge) {
    const all = await bridge.MemoryList(status, query, Math.max(limit || 50, 200));
    return all.filter(matchPerson).slice(0, limit || 50);
  }
  const q = query.trim().toLowerCase();
  return deepClone(
    mockState.memories
      .filter((m) => (!status || status === 'all' ? true : m.status === status))
      .filter(matchPerson)
      .filter(
        (m) =>
          !q ||
          m.content.toLowerCase().includes(q) ||
          m.keywords.some((kw) => kw.toLowerCase().includes(q)),
      )
      .slice(0, limit || 50),
  );
}

export async function MemoryRemember(inputJson: string): Promise<MemoryFact> {
  const bridge = getBridge();
  if (bridge) return bridge.MemoryRemember(inputJson);
  const input = JSON.parse(inputJson) as {
    personId?: string;
    kind?: string;
    content: string;
    keywords?: string[];
    importance?: number;
  };
  const fact: MemoryFact = {
    id: `mem-${Date.now()}`,
    personId: input.personId ?? '',
    kind: input.kind || 'fact',
    content: input.content,
    keywords: input.keywords || [],
    importance: input.importance ?? 0.75,
    stabilityDays: 14,
    recallCount: 0,
    status: 'active',
    supersededBy: '',
    createdAt: nowIso(),
    lastRecalledAt: '',
    updatedAt: nowIso(),
    source: 'manual',
  };
  mockState.memories.unshift(fact);
  return deepClone(fact);
}

export async function MemoryForget(id: string): Promise<MemoryFact> {
  const bridge = getBridge();
  if (bridge) return bridge.MemoryForget(id);
  const found = mockState.memories.find((m) => m.id === id);
  if (!found) throw new Error('未找到指定记忆条目');
  found.status = 'forgotten';
  found.updatedAt = nowIso();
  return deepClone(found);
}

export async function MemoryRestore(id: string): Promise<MemoryFact> {
  const bridge = getBridge();
  if (bridge) return bridge.MemoryRestore(id);
  const found = mockState.memories.find((m) => m.id === id);
  if (!found) throw new Error('未找到指定记忆条目');
  found.status = 'active';
  found.updatedAt = nowIso();
  return deepClone(found);
}

export async function MemoryListProfiles(): Promise<PersonProfile[]> {
  const bridge = getBridge();
  if (bridge) return bridge.MemoryListProfiles();
  return deepClone(mockState.profiles);
}

export async function MemoryUpdateProfile(
  personId: string,
  displayName: string,
  nickname: string,
  notes: string,
  traits: string[],
): Promise<PersonProfile> {
  const bridge = getBridge();
  if (bridge && typeof bridge.MemoryUpdateProfile === 'function') {
    return bridge.MemoryUpdateProfile(personId, displayName, nickname, notes, traits);
  }
  if (bridge) {
    throw new Error('当前内核版本暂不支持直接编辑人物档案');
  }
  const found = mockState.profiles.find((p) => p.personId === personId);
  if (!found) throw new Error('未找到指定人物档案');
  found.displayName = displayName.trim() || found.displayName;
  found.nickname = nickname.trim();
  found.notes = notes.trim();
  found.traits = traits.map((t) => t.trim()).filter(Boolean);
  return deepClone(found);
}

function previewAttitudeLabel(score: number): string {
  if (score <= -60) return '非常讨厌';
  if (score <= -25) return '有点反感';
  if (score < -5) return '保持距离';
  if (score <= 15) return '平淡礼貌';
  if (score <= 45) return '挺有好感';
  if (score <= 75) return '很喜欢';
  return '超级喜欢';
}

export async function MemoryAdjustProfileAffinity(
  personId: string,
  delta: number,
  reason: string,
): Promise<PersonProfile> {
  const bridge = getBridge();
  if (bridge) return bridge.MemoryAdjustProfileAffinity(personId, delta, reason);
  const found = mockState.profiles.find((p) => p.personId === personId);
  if (!found) throw new Error('未找到指定人物档案');
  found.affinity = Math.max(-100, Math.min(100, Math.round((found.affinity + delta) * 10) / 10));
  found.attitudeLabel = previewAttitudeLabel(found.affinity);
  if (reason.trim()) found.affinityReason = reason.trim();
  found.affinityUpdatedAt = nowIso();
  return deepClone(found);
}

export async function MemoryConsolidateNow(): Promise<ConsolidateResult> {
  const bridge = getBridge();
  if (bridge) return bridge.MemoryConsolidateNow();
  return {
    consolidatedCount: 1,
    newFacts: [],
    summary: '预览模式已整理当前对话记录。',
  };
}

export async function AutonomyGetLogs(limit: number): Promise<AutonomyLogsPayload> {
  const bridge = getBridge();
  if (bridge) return bridge.AutonomyGetLogs(limit);
  return deepClone({
    diary: mockState.diary.slice(0, limit),
    audit: mockState.audit.slice(0, limit),
    diaryTotal: mockState.diary.length,
    auditTotal: mockState.audit.length,
    quota: {
      proactiveEnabled: mockState.config.autonomy.proactiveEnabled,
      inQuietHours: false,
      cooldownRemainingMinutes: 0,
      dailyUsed: 0,
      dailyLimit: mockState.config.autonomy.maxProactivePerDay,
      monthlyC2cUsed: 0,
      monthlyC2cLimit: mockState.config.autonomy.maxProactivePerMonthPerUser,
      passiveWindowActive: false,
    },
    routine: buildPreviewRoutine(),
  });
}

export async function AutonomyListDiaries(page: number, pageSize: number): Promise<DiaryPage> {
  const bridge = getBridge();
  if (bridge && typeof bridge.AutonomyListDiaries === 'function') {
    return bridge.AutonomyListDiaries(page, pageSize);
  }
  const normalizedSize = pageSize <= 0 ? 20 : Math.min(100, Math.floor(pageSize));
  const total = mockState.diary.length;
  if (total === 0) {
    return {
      items: [],
      total: 0,
      page: 1,
      pageSize: normalizedSize,
      totalPages: 0,
    };
  }
  const totalPages = Math.ceil(total / normalizedSize);
  const clampedPage = Math.max(1, Math.min(totalPages, Math.floor(page) || 1));
  const start = (clampedPage - 1) * normalizedSize;
  const items = mockState.diary.slice(start, start + normalizedSize);
  return deepClone({
    items,
    total,
    page: clampedPage,
    pageSize: normalizedSize,
    totalPages,
  });
}

export async function AutonomyTriggerTick(): Promise<AutonomyTickResult> {
  const bridge = getBridge();
  if (bridge) return bridge.AutonomyTriggerTick();
  const entry: AuditEntry = {
    id: `audit-${Date.now()}`,
    timestamp: nowIso(),
    kind: 'manual_tick',
    detail: '手动触发自主节拍（预览模式）',
    allowed: true,
    reason: 'preview',
  };
  mockState.audit.unshift(entry);
  return {
    triggered: true,
    action: 'diary_note',
    reason: '预览模式完成一次作息巡检',
  };
}

export async function AutonomyAddDiary(
  text: string,
  tags: string[],
): Promise<FrontendDiaryEntry> {
  const bridge = getBridge();
  if (bridge) return bridge.AutonomyAddDiary(text, tags);
  const entry: FrontendDiaryEntry = {
    id: `diary-${Date.now()}`,
    timestamp: nowIso(),
    content: text,
    tags,
    moodLabel: mockState.mood.label,
  };
  mockState.diary.unshift(entry);
  return deepClone(entry);
}

export async function AutonomySendProactive(
  scope: string,
  targetOpenId: string,
  text: string,
  bypassQuietHours: boolean,
): Promise<OutboundDecision> {
  const bridge = getBridge();
  if (bridge) return bridge.AutonomySendProactive(scope, targetOpenId, text, bypassQuietHours);
  return {
    allowed: false,
    mode: 'blocked',
    reason: '当前为浏览器预览模式，真实主动发送需在 Wails 桌面客户端执行。',
    sent: false,
  };
}

export async function ListStickers(): Promise<Sticker[]> {
  const bridge = getBridge();
  if (bridge) return bridge.ListStickers();
  return deepClone(mockState.stickers);
}

export async function AddSticker(
  name: string,
  tags: string[],
  imageDataUrl: string,
  fileName: string,
): Promise<Sticker> {
  const bridge = getBridge();
  if (bridge) return bridge.AddSticker(name, tags, imageDataUrl, fileName);
  const item: Sticker = {
    id: `stk-${Date.now()}`,
    name,
    tags,
    fileName: fileName || 'sticker.png',
    url: imageDataUrl,
    builtin: false,
    createdAt: nowIso(),
  };
  mockState.stickers.push(item);
  return deepClone(item);
}

export async function SaveMediaAsSticker(
  mediaUrl: string,
  name: string,
  tags: string[],
): Promise<Sticker> {
  const bridge = getBridge();
  if (bridge) return bridge.SaveMediaAsSticker(mediaUrl, name, tags);
  return AddSticker(name || '星汐收藏贴纸', tags, mediaUrl, 'collected.png');
}

export async function DeleteSticker(id: string): Promise<void> {
  const bridge = getBridge();
  if (bridge) return bridge.DeleteSticker(id);
  mockState.stickers = mockState.stickers.filter((s) => s.id !== id);
}

export async function SendSticker(stickerId: string, sendToQQ: boolean): Promise<DesktopChatResult> {
  const bridge = getBridge();
  if (bridge) return bridge.SendSticker(stickerId, sendToQQ);
  const st = mockState.stickers.find((s) => s.id === stickerId);
  mockState.messages.push({
    id: `stk-msg-${Date.now()}`,
    channel: sendToQQ ? 'qq_c2c' : 'desktop',
    peerId: 'owner',
    senderId: sendToQQ ? 'pet' : 'owner',
    senderName: sendToQQ ? '星汐' : '主人',
    direction: sendToQQ ? 'out' : 'in',
    text: `[表情包：${st?.name || stickerId}]`,
    attachments: st ? [{ kind: 'sticker', url: st.url, name: st.name }] : undefined,
    timestamp: nowIso(),
    moodLabel: mockState.mood.label,
  });
  return {
    replyBubbles: [],
    silence: false,
    mood: deepClone(mockState.mood),
    messages: deepClone(mockState.messages),
    error: '',
  };
}

export async function GenerateImageNow(
  prompt: string,
  sendToQQ: boolean,
): Promise<GenerateImageResult> {
  const bridge = getBridge();
  if (bridge) return bridge.GenerateImageNow(prompt, sendToQQ);
  return {
    attachment: { kind: 'generated', url: '', name: 'preview.png', prompt },
    messages: deepClone(mockState.messages),
    sentToQQ: false,
    error: '浏览器预览模式无法调用本地 agy 生图，请在 Wails 桌面应用中操作。',
  };
}

export async function QuitApp(): Promise<void> {
  const bridge = getBridge();
  if (bridge) return bridge.QuitApp();
}

/** 订阅 Wails 后端实时事件，非 Wails 环境返回空注销函数 */
export function subscribeWailsEvent<T = unknown>(
  eventName: WailsEventName,
  handler: (payload: T) => void,
): () => void {
  const eventsOn = window.runtime?.EventsOn;
  if (typeof eventsOn !== 'function') {
    return () => {};
  }
  return eventsOn(eventName, (payload: unknown) => {
    handler(payload as T);
  });
}
