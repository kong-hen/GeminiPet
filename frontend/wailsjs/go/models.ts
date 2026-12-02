export namespace autonomy {
	
	export class AuditEntry {
	    id: string;
	    timestamp: string;
	    kind: string;
	    detail: string;
	    allowed: boolean;
	    reason: string;
	    scope?: string;
	    targetOpenId?: string;
	    quotaConsumed?: boolean;
	    usePassiveWindow?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AuditEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.kind = source["kind"];
	        this.detail = source["detail"];
	        this.allowed = source["allowed"];
	        this.reason = source["reason"];
	        this.scope = source["scope"];
	        this.targetOpenId = source["targetOpenId"];
	        this.quotaConsumed = source["quotaConsumed"];
	        this.usePassiveWindow = source["usePassiveWindow"];
	    }
	}
	export class DiaryEntry {
	    id: string;
	    timestamp: string;
	    content: string;
	    tags: string[];
	    moodLabel: string;
	
	    static createFrom(source: any = {}) {
	        return new DiaryEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.content = source["content"];
	        this.tags = source["tags"];
	        this.moodLabel = source["moodLabel"];
	    }
	}
	export class DiaryPage {
	    items: DiaryEntry[];
	    total: number;
	    page: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new DiaryPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], DiaryEntry);
	        this.total = source["total"];
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RoutineState {
	    period: string;
	    label: string;
	    activity: string;
	    hint: string;
	    proactiveBias: number;
	    localTime: string;
	    beijingTime: string;
	    dateStr: string;
	    weekday: string;
	    isWeekend: boolean;
	    dailyVibe: string;
	
	    static createFrom(source: any = {}) {
	        return new RoutineState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.period = source["period"];
	        this.label = source["label"];
	        this.activity = source["activity"];
	        this.hint = source["hint"];
	        this.proactiveBias = source["proactiveBias"];
	        this.localTime = source["localTime"];
	        this.beijingTime = source["beijingTime"];
	        this.dateStr = source["dateStr"];
	        this.weekday = source["weekday"];
	        this.isWeekend = source["isWeekend"];
	        this.dailyVibe = source["dailyVibe"];
	    }
	}

}

export namespace brain {
	
	export class BrainStatus {
	    running: boolean;
	    thinking: boolean;
	    model: string;
	    conversationId: string;
	    turnCount: number;
	    lastDurationSecs: number;
	    lastCacheReadTokens: number;
	    lastTotalTokens: number;
	    lastError: string;
	
	    static createFrom(source: any = {}) {
	        return new BrainStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.thinking = source["thinking"];
	        this.model = source["model"];
	        this.conversationId = source["conversationId"];
	        this.turnCount = source["turnCount"];
	        this.lastDurationSecs = source["lastDurationSecs"];
	        this.lastCacheReadTokens = source["lastCacheReadTokens"];
	        this.lastTotalTokens = source["lastTotalTokens"];
	        this.lastError = source["lastError"];
	    }
	}
	export class CliStatus {
	    installed: boolean;
	    binaryPath: string;
	    version: string;
	    authenticated: boolean;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new CliStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.binaryPath = source["binaryPath"];
	        this.version = source["version"];
	        this.authenticated = source["authenticated"];
	        this.error = source["error"];
	    }
	}
	export class ModelInfo {
	    id: string;
	    displayName: string;
	    tier: string;
	    recommended: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ModelInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.displayName = source["displayName"];
	        this.tier = source["tier"];
	        this.recommended = source["recommended"];
	    }
	}

}

export namespace config {
	
	export class AgyConfig {
	    binaryPath: string;
	    model: string;
	    persistentStream: boolean;
	    maxTurnsBeforeRotate: number;
	    idleRotateMinutes: number;
	    turnTimeoutSecs: number;
	
	    static createFrom(source: any = {}) {
	        return new AgyConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.binaryPath = source["binaryPath"];
	        this.model = source["model"];
	        this.persistentStream = source["persistentStream"];
	        this.maxTurnsBeforeRotate = source["maxTurnsBeforeRotate"];
	        this.idleRotateMinutes = source["idleRotateMinutes"];
	        this.turnTimeoutSecs = source["turnTimeoutSecs"];
	    }
	}
	export class QuietHoursConfig {
	    enabled: boolean;
	    start: string;
	    end: string;
	
	    static createFrom(source: any = {}) {
	        return new QuietHoursConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.start = source["start"];
	        this.end = source["end"];
	    }
	}
	export class AutonomyConfig {
	    proactiveEnabled: boolean;
	    tickIntervalSecs: number;
	    cooldownMinutes: number;
	    maxProactivePerDay: number;
	    maxProactivePerMonthPerUser: number;
	    quietHours: QuietHoursConfig;
	    timezone: string;
	
	    static createFrom(source: any = {}) {
	        return new AutonomyConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.proactiveEnabled = source["proactiveEnabled"];
	        this.tickIntervalSecs = source["tickIntervalSecs"];
	        this.cooldownMinutes = source["cooldownMinutes"];
	        this.maxProactivePerDay = source["maxProactivePerDay"];
	        this.maxProactivePerMonthPerUser = source["maxProactivePerMonthPerUser"];
	        this.quietHours = this.convertValues(source["quietHours"], QuietHoursConfig);
	        this.timezone = source["timezone"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChatConfig {
	    debounceMs: number;
	    maxBubblesC2c: number;
	    maxBubblesGroup: number;
	    minTypingDelayMs: number;
	    maxTypingDelayMs: number;
	    recentHistoryLimit: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.debounceMs = source["debounceMs"];
	        this.maxBubblesC2c = source["maxBubblesC2c"];
	        this.maxBubblesGroup = source["maxBubblesGroup"];
	        this.minTypingDelayMs = source["minTypingDelayMs"];
	        this.maxTypingDelayMs = source["maxTypingDelayMs"];
	        this.recentHistoryLimit = source["recentHistoryLimit"];
	    }
	}
	export class MemoryConfig {
	    recallLimit: number;
	    baseHalfLifeDays: number;
	    consolidationThreshold: number;
	
	    static createFrom(source: any = {}) {
	        return new MemoryConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.recallLimit = source["recallLimit"];
	        this.baseHalfLifeDays = source["baseHalfLifeDays"];
	        this.consolidationThreshold = source["consolidationThreshold"];
	    }
	}
	export class PreferencesConfig {
	    petName: string;
	    ownerCall: string;
	    extraHobbies: string[];
	    extraDislikes: string[];
	
	    static createFrom(source: any = {}) {
	        return new PreferencesConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.petName = source["petName"];
	        this.ownerCall = source["ownerCall"];
	        this.extraHobbies = source["extraHobbies"];
	        this.extraDislikes = source["extraDislikes"];
	    }
	}
	
	export class RedactedImageGenConfig {
	    enabled: boolean;
	    baseUrl: string;
	    apiKeyConfigured: boolean;
	    apiKeyMasked: string;
	    model: string;
	    quality: string;
	    style: string;
	    responseFormat: string;
	    timeoutSecs: number;
	
	    static createFrom(source: any = {}) {
	        return new RedactedImageGenConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.baseUrl = source["baseUrl"];
	        this.apiKeyConfigured = source["apiKeyConfigured"];
	        this.apiKeyMasked = source["apiKeyMasked"];
	        this.model = source["model"];
	        this.quality = source["quality"];
	        this.style = source["style"];
	        this.responseFormat = source["responseFormat"];
	        this.timeoutSecs = source["timeoutSecs"];
	    }
	}
	export class RedactedQQConfig {
	    appId: string;
	    appSecretConfigured: boolean;
	    appSecretMasked: string;
	    sandbox: boolean;
	    ownerOpenId: string;
	    allowC2c: string[];
	    allowGroups: string[];
	
	    static createFrom(source: any = {}) {
	        return new RedactedQQConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appId = source["appId"];
	        this.appSecretConfigured = source["appSecretConfigured"];
	        this.appSecretMasked = source["appSecretMasked"];
	        this.sandbox = source["sandbox"];
	        this.ownerOpenId = source["ownerOpenId"];
	        this.allowC2c = source["allowC2c"];
	        this.allowGroups = source["allowGroups"];
	    }
	}
	export class RedactedAppConfig {
	    enabled: boolean;
	    dryRun: boolean;
	    closeToTaskbar: boolean;
	    persona: string;
	    theme: string;
	    qq: RedactedQQConfig;
	    agy: AgyConfig;
	    imageGen: RedactedImageGenConfig;
	    chat: ChatConfig;
	    memory: MemoryConfig;
	    autonomy: AutonomyConfig;
	    preferences: PreferencesConfig;
	
	    static createFrom(source: any = {}) {
	        return new RedactedAppConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.dryRun = source["dryRun"];
	        this.closeToTaskbar = source["closeToTaskbar"];
	        this.persona = source["persona"];
	        this.theme = source["theme"];
	        this.qq = this.convertValues(source["qq"], RedactedQQConfig);
	        this.agy = this.convertValues(source["agy"], AgyConfig);
	        this.imageGen = this.convertValues(source["imageGen"], RedactedImageGenConfig);
	        this.chat = this.convertValues(source["chat"], ChatConfig);
	        this.memory = this.convertValues(source["memory"], MemoryConfig);
	        this.autonomy = this.convertValues(source["autonomy"], AutonomyConfig);
	        this.preferences = this.convertValues(source["preferences"], PreferencesConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace hub {
	
	export class ProactiveQuotaStatus {
	    proactiveEnabled: boolean;
	    inQuietHours: boolean;
	    cooldownRemainingMinutes: number;
	    dailyUsed: number;
	    dailyLimit: number;
	    monthlyC2cUsed: number;
	    monthlyC2cLimit: number;
	    passiveWindowActive: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProactiveQuotaStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.proactiveEnabled = source["proactiveEnabled"];
	        this.inQuietHours = source["inQuietHours"];
	        this.cooldownRemainingMinutes = source["cooldownRemainingMinutes"];
	        this.dailyUsed = source["dailyUsed"];
	        this.dailyLimit = source["dailyLimit"];
	        this.monthlyC2cUsed = source["monthlyC2cUsed"];
	        this.monthlyC2cLimit = source["monthlyC2cLimit"];
	        this.passiveWindowActive = source["passiveWindowActive"];
	    }
	}
	export class AutonomyLogsPayload {
	    diary: autonomy.DiaryEntry[];
	    audit: autonomy.AuditEntry[];
	    diaryTotal: number;
	    auditTotal: number;
	    quota: ProactiveQuotaStatus;
	    routine: autonomy.RoutineState;
	
	    static createFrom(source: any = {}) {
	        return new AutonomyLogsPayload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.diary = this.convertValues(source["diary"], autonomy.DiaryEntry);
	        this.audit = this.convertValues(source["audit"], autonomy.AuditEntry);
	        this.diaryTotal = source["diaryTotal"];
	        this.auditTotal = source["auditTotal"];
	        this.quota = this.convertValues(source["quota"], ProactiveQuotaStatus);
	        this.routine = this.convertValues(source["routine"], autonomy.RoutineState);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OutboundDecisionDTO {
	    allowed: boolean;
	    mode: string;
	    reason: string;
	    usedPassiveWindow: boolean;
	    sent: boolean;
	    quota: ProactiveQuotaStatus;
	
	    static createFrom(source: any = {}) {
	        return new OutboundDecisionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.allowed = source["allowed"];
	        this.mode = source["mode"];
	        this.reason = source["reason"];
	        this.usedPassiveWindow = source["usedPassiveWindow"];
	        this.sent = source["sent"];
	        this.quota = this.convertValues(source["quota"], ProactiveQuotaStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AutonomyTickResult {
	    triggered: boolean;
	    action: string;
	    reason: string;
	    diary?: autonomy.DiaryEntry;
	    outbound?: OutboundDecisionDTO;
	    routine: autonomy.RoutineState;
	    quota: ProactiveQuotaStatus;
	
	    static createFrom(source: any = {}) {
	        return new AutonomyTickResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.triggered = source["triggered"];
	        this.action = source["action"];
	        this.reason = source["reason"];
	        this.diary = this.convertValues(source["diary"], autonomy.DiaryEntry);
	        this.outbound = this.convertValues(source["outbound"], OutboundDecisionDTO);
	        this.routine = this.convertValues(source["routine"], autonomy.RoutineState);
	        this.quota = this.convertValues(source["quota"], ProactiveQuotaStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConsolidateResultDTO {
	    consolidatedCount: number;
	    newFacts: memory.MemoryFact[];
	    summary: string;
	
	    static createFrom(source: any = {}) {
	        return new ConsolidateResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.consolidatedCount = source["consolidatedCount"];
	        this.newFacts = this.convertValues(source["newFacts"], memory.MemoryFact);
	        this.summary = source["summary"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DiagnosticLogEntry {
	    id: string;
	    timestamp: string;
	    level: string;
	    source: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticLogEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.level = source["level"];
	        this.source = source["source"];
	        this.message = source["message"];
	    }
	}
	export class DashboardSnapshot {
	    config: config.RedactedAppConfig;
	    cliStatus: brain.CliStatus;
	    brainStatus: brain.BrainStatus;
	    qqStatus: qq.ConnectionStatus;
	    pairing: qq.PairingStatus;
	    persona: persona.PersonaSummary;
	    mood: persona.MoodSnapshot;
	    messages: memory.ConversationMessage[];
	    stickers: media.Sticker[];
	    routine: autonomy.RoutineState;
	    quota: ProactiveQuotaStatus;
	    recentLogs: DiagnosticLogEntry[];
	
	    static createFrom(source: any = {}) {
	        return new DashboardSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.config = this.convertValues(source["config"], config.RedactedAppConfig);
	        this.cliStatus = this.convertValues(source["cliStatus"], brain.CliStatus);
	        this.brainStatus = this.convertValues(source["brainStatus"], brain.BrainStatus);
	        this.qqStatus = this.convertValues(source["qqStatus"], qq.ConnectionStatus);
	        this.pairing = this.convertValues(source["pairing"], qq.PairingStatus);
	        this.persona = this.convertValues(source["persona"], persona.PersonaSummary);
	        this.mood = this.convertValues(source["mood"], persona.MoodSnapshot);
	        this.messages = this.convertValues(source["messages"], memory.ConversationMessage);
	        this.stickers = this.convertValues(source["stickers"], media.Sticker);
	        this.routine = this.convertValues(source["routine"], autonomy.RoutineState);
	        this.quota = this.convertValues(source["quota"], ProactiveQuotaStatus);
	        this.recentLogs = this.convertValues(source["recentLogs"], DiagnosticLogEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DesktopChatResult {
	    replyBubbles: humanizer.ReplyBubble[];
	    silence: boolean;
	    silenceReason?: string;
	    mood: persona.MoodSnapshot;
	    messages: memory.ConversationMessage[];
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new DesktopChatResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.replyBubbles = this.convertValues(source["replyBubbles"], humanizer.ReplyBubble);
	        this.silence = source["silence"];
	        this.silenceReason = source["silenceReason"];
	        this.mood = this.convertValues(source["mood"], persona.MoodSnapshot);
	        this.messages = this.convertValues(source["messages"], memory.ConversationMessage);
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class GenerateImageResult {
	    attachment: memory.MessageAttachment;
	    messages: memory.ConversationMessage[];
	    sentToQQ: boolean;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new GenerateImageResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.attachment = this.convertValues(source["attachment"], memory.MessageAttachment);
	        this.messages = this.convertValues(source["messages"], memory.ConversationMessage);
	        this.sentToQQ = source["sentToQQ"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PetInteractResult {
	    kind: string;
	    reaction: string;
	    mood: persona.MoodSnapshot;
	    messages?: memory.ConversationMessage[];
	
	    static createFrom(source: any = {}) {
	        return new PetInteractResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.reaction = source["reaction"];
	        this.mood = this.convertValues(source["mood"], persona.MoodSnapshot);
	        this.messages = this.convertValues(source["messages"], memory.ConversationMessage);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace humanizer {
	
	export class ReplyBubble {
	    text: string;
	    typingDelayMs: number;
	
	    static createFrom(source: any = {}) {
	        return new ReplyBubble(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.typingDelayMs = source["typingDelayMs"];
	    }
	}

}

export namespace media {
	
	export class Sticker {
	    id: string;
	    name: string;
	    tags: string[];
	    fileName: string;
	    url: string;
	    builtin: boolean;
	    createdAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Sticker(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.tags = source["tags"];
	        this.fileName = source["fileName"];
	        this.url = source["url"];
	        this.builtin = source["builtin"];
	        this.createdAt = source["createdAt"];
	    }
	}

}

export namespace memory {
	
	export class MessageAttachment {
	    kind: string;
	    url: string;
	    localPath?: string;
	    name?: string;
	    mimeType?: string;
	    width?: number;
	    height?: number;
	    prompt?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageAttachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.url = source["url"];
	        this.localPath = source["localPath"];
	        this.name = source["name"];
	        this.mimeType = source["mimeType"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.prompt = source["prompt"];
	    }
	}
	export class ConversationMessage {
	    id: string;
	    channel: string;
	    peerId: string;
	    senderId: string;
	    senderName: string;
	    direction: string;
	    text: string;
	    attachments?: MessageAttachment[];
	    timestamp: string;
	    moodLabel: string;
	
	    static createFrom(source: any = {}) {
	        return new ConversationMessage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.channel = source["channel"];
	        this.peerId = source["peerId"];
	        this.senderId = source["senderId"];
	        this.senderName = source["senderName"];
	        this.direction = source["direction"];
	        this.text = source["text"];
	        this.attachments = this.convertValues(source["attachments"], MessageAttachment);
	        this.timestamp = source["timestamp"];
	        this.moodLabel = source["moodLabel"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MemoryFact {
	    id: string;
	    personId?: string;
	    kind: string;
	    content: string;
	    keywords: string[];
	    importance: number;
	    stabilityDays: number;
	    recallCount: number;
	    status: string;
	    supersededBy: string;
	    createdAt: string;
	    lastRecalledAt: string;
	    updatedAt: string;
	    source: string;
	
	    static createFrom(source: any = {}) {
	        return new MemoryFact(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.personId = source["personId"];
	        this.kind = source["kind"];
	        this.content = source["content"];
	        this.keywords = source["keywords"];
	        this.importance = source["importance"];
	        this.stabilityDays = source["stabilityDays"];
	        this.recallCount = source["recallCount"];
	        this.status = source["status"];
	        this.supersededBy = source["supersededBy"];
	        this.createdAt = source["createdAt"];
	        this.lastRecalledAt = source["lastRecalledAt"];
	        this.updatedAt = source["updatedAt"];
	        this.source = source["source"];
	    }
	}
	
	export class PersonProfile {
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
	
	    static createFrom(source: any = {}) {
	        return new PersonProfile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.personId = source["personId"];
	        this.role = source["role"];
	        this.displayName = source["displayName"];
	        this.nickname = source["nickname"];
	        this.relationship = source["relationship"];
	        this.traits = source["traits"];
	        this.preferences = source["preferences"];
	        this.notes = source["notes"];
	        this.affinity = source["affinity"];
	        this.attitudeLabel = source["attitudeLabel"];
	        this.affinityReason = source["affinityReason"];
	        this.affinityUpdatedAt = source["affinityUpdatedAt"];
	        this.lastAffinityDelta = source["lastAffinityDelta"];
	        this.lastInteractionAt = source["lastInteractionAt"];
	        this.messageCount = source["messageCount"];
	    }
	}

}

export namespace persona {
	
	export class MoodVector {
	    energy: number;
	    warmth: number;
	    playfulness: number;
	    focus: number;
	    fatigue: number;
	    closeness: number;
	
	    static createFrom(source: any = {}) {
	        return new MoodVector(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.energy = source["energy"];
	        this.warmth = source["warmth"];
	        this.playfulness = source["playfulness"];
	        this.focus = source["focus"];
	        this.fatigue = source["fatigue"];
	        this.closeness = source["closeness"];
	    }
	}
	export class MoodSnapshot {
	    vector: MoodVector;
	    label: string;
	    dominant: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new MoodSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vector = this.convertValues(source["vector"], MoodVector);
	        this.label = source["label"];
	        this.dominant = source["dominant"];
	        this.updatedAt = source["updatedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PersonaCard {
	    id: string;
	    name: string;
	    nicknames: string[];
	    tags: string[];
	    favoriteFood: string;
	    hobbies: string[];
	    dislikes: string[];
	    filePath: string;
	    rawMarkdown: string;
	    body: string;
	
	    static createFrom(source: any = {}) {
	        return new PersonaCard(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.nicknames = source["nicknames"];
	        this.tags = source["tags"];
	        this.favoriteFood = source["favoriteFood"];
	        this.hobbies = source["hobbies"];
	        this.dislikes = source["dislikes"];
	        this.filePath = source["filePath"];
	        this.rawMarkdown = source["rawMarkdown"];
	        this.body = source["body"];
	    }
	}
	export class PersonaSummary {
	    id: string;
	    name: string;
	    nicknames: string[];
	    tags: string[];
	    favoriteFood: string;
	    hobbies: string[];
	    dislikes: string[];
	    filePath: string;
	
	    static createFrom(source: any = {}) {
	        return new PersonaSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.nicknames = source["nicknames"];
	        this.tags = source["tags"];
	        this.favoriteFood = source["favoriteFood"];
	        this.hobbies = source["hobbies"];
	        this.dislikes = source["dislikes"];
	        this.filePath = source["filePath"];
	    }
	}

}

export namespace qq {
	
	export class ConnectionStatus {
	    state: string;
	    botId: string;
	    botUsername: string;
	    error: string;
	    lastEventAt: string;
	    reconnectCount: number;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.botId = source["botId"];
	        this.botUsername = source["botUsername"];
	        this.error = source["error"];
	        this.lastEventAt = source["lastEventAt"];
	        this.reconnectCount = source["reconnectCount"];
	    }
	}
	export class PairingStatus {
	    code: string;
	    expiresAt: string;
	    ownerOpenId: string;
	    paired: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PairingStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.expiresAt = source["expiresAt"];
	        this.ownerOpenId = source["ownerOpenId"];
	        this.paired = source["paired"];
	    }
	}

}

