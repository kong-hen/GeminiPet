<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import Icons, { type IconName } from '../components/Icons.vue';
import {
  CreatePairCode,
  GetDiagnosticLogs,
  ListAgyModels,
  ProbeAgy,
  QQConnect,
  QQDisconnect,
  QuitApp,
  RefreshAgyModels,
  RestartBrain,
  UpdateConfig,
  formatIpcError,
} from '../api/wails';
import type {
  BrainStatus,
  CliStatus,
  ConnectionStatus,
  DashboardSnapshot,
  DiagnosticLogEntry,
  ModelInfo,
  PairingStatus,
  RedactedAppConfig,
  SettingsSection,
  ThemeMode,
} from '../types/api';

const props = withDefaults(
  defineProps<{
    snapshot: DashboardSnapshot;
    section?: SettingsSection;
    isMacOS?: boolean;
  }>(),
  {
    section: 'connection',
    isMacOS: undefined,
  },
);

const platformIsMac = computed(() => {
  if (typeof props.isMacOS === 'boolean') return props.isMacOS;
  if (typeof navigator === 'undefined') return true;
  const navPlatform = (navigator.platform || '').toLowerCase();
  const ua = (navigator.userAgent || '').toLowerCase();
  return navPlatform.includes('mac') || ua.includes('mac os') || ua.includes('macintosh');
});

const emit = defineEmits<{
  (e: 'update:section', section: SettingsSection): void;
  (e: 'update-config', config: RedactedAppConfig): void;
  (e: 'refresh-snapshot'): void;
  (e: 'notify', text: string, kind?: 'info' | 'success' | 'error'): void;
}>();

const sectionTabs: Array<{ id: SettingsSection; label: string; icon: IconName }> = [
  { id: 'connection', label: '连接与模型', icon: 'brain' },
  { id: 'imageGen', label: '外置生图', icon: 'palette' },
  { id: 'general', label: '通用与外观', icon: 'sliders' },
];

const activeSection = ref<SettingsSection>(props.section);

watch(
  () => props.section,
  (next) => {
    if (next) {
      activeSection.value = next;
    }
  },
);

function selectSection(next: SettingsSection) {
  activeSection.value = next;
  emit('update:section', next);
}

// QQ 表单状态
const qqForm = reactive({
  appId: props.snapshot.config.qq.appId,
  appSecret: '',
  sandbox: props.snapshot.config.qq.sandbox,
  ownerOpenId: props.snapshot.config.qq.ownerOpenId,
  allowC2c: [...props.snapshot.config.qq.allowC2c],
  allowGroups: [...props.snapshot.config.qq.allowGroups],
});
const showAppSecret = ref(false);
const appIdTouched = ref(false);
const newC2cInput = ref('');
const newGroupInput = ref('');
const qqSaving = ref(false);
const qqConnecting = ref(false);
const pairingLoading = ref(false);
const qqStatus = ref<ConnectionStatus>(props.snapshot.qqStatus);
const pairing = ref<PairingStatus>(props.snapshot.pairing);
const pairCopied = ref(false);

// AGY 与模型状态
const agyForm = reactive({
  binaryPath: props.snapshot.config.agy.binaryPath,
  model: props.snapshot.config.agy.model,
  persistentStream: props.snapshot.config.agy.persistentStream,
  turnTimeoutSecs: props.snapshot.config.agy.turnTimeoutSecs,
  maxTurnsBeforeRotate: props.snapshot.config.agy.maxTurnsBeforeRotate,
  idleRotateMinutes: props.snapshot.config.agy.idleRotateMinutes,
});
const cliStatus = ref<CliStatus>(props.snapshot.cliStatus);
const brainStatus = ref<BrainStatus>(props.snapshot.brainStatus);
const models = ref<ModelInfo[]>([]);
const probingCli = ref(false);
const loadingModels = ref(false);
const savingAgy = ref(false);
const restartingBrain = ref(false);
const logsDrawerOpen = ref(false);
const logsLoading = ref(false);
const diagnosticLogs = ref<DiagnosticLogEntry[]>(props.snapshot.recentLogs ?? []);

// 外置生图接口（OpenAI 规范，尺寸由 agy-cli 自主控制）
const initialImageGen = props.snapshot.config.imageGen;
const imageGenForm = reactive({
  enabled: initialImageGen?.enabled ?? false,
  baseUrl: initialImageGen?.baseUrl ?? '',
  apiKey: '',
  model: initialImageGen?.model || 'gpt-image-2.6',
  quality: initialImageGen?.quality ?? '',
  style: initialImageGen?.style ?? '',
  responseFormat: initialImageGen?.responseFormat ?? '',
  timeoutSecs: initialImageGen?.timeoutSecs ?? 120,
});
const showImageApiKey = ref(false);
const clearImageApiKey = ref(false);
const imageBaseUrlTouched = ref(false);
const imageTimeoutTouched = ref(false);
const savingImageGen = ref(false);

// 桌面交互与主题
const desktopForm = reactive({
  theme: props.snapshot.config.theme,
  enabled: props.snapshot.config.enabled,
  dryRun: props.snapshot.config.dryRun,
  closeToTaskbar: props.snapshot.config.closeToTaskbar ?? true,
  debounceMs: props.snapshot.config.chat.debounceMs,
  maxBubblesC2c: props.snapshot.config.chat.maxBubblesC2c,
  maxBubblesGroup: props.snapshot.config.chat.maxBubblesGroup,
  minTypingDelayMs: props.snapshot.config.chat.minTypingDelayMs,
  maxTypingDelayMs: props.snapshot.config.chat.maxTypingDelayMs,
  recentHistoryLimit: props.snapshot.config.chat.recentHistoryLimit,
  recallLimit: props.snapshot.config.memory.recallLimit,
  baseHalfLifeDays: props.snapshot.config.memory.baseHalfLifeDays,
  consolidationThreshold: props.snapshot.config.memory.consolidationThreshold,
  tickIntervalSecs: props.snapshot.config.autonomy.tickIntervalSecs,
});
const advancedOpen = ref(false);
const savingDesktop = ref(false);
const timeoutTouched = ref(false);

const appIdInvalid = computed(() => appIdTouched.value && !qqForm.appId.trim());
const timeoutInvalid = computed(
  () =>
    timeoutTouched.value &&
    (!Number.isFinite(agyForm.turnTimeoutSecs) || agyForm.turnTimeoutSecs < 10 || agyForm.turnTimeoutSecs > 600),
);
const imageBaseUrlInvalid = computed(() => {
  if (!imageBaseUrlTouched.value) return false;
  const raw = imageGenForm.baseUrl.trim();
  if (!raw) return false;
  return !/^https?:\/\/\S+/i.test(raw);
});
const imageTimeoutInvalid = computed(
  () =>
    imageTimeoutTouched.value &&
    (!Number.isFinite(imageGenForm.timeoutSecs) || imageGenForm.timeoutSecs < 15 || imageGenForm.timeoutSecs > 600),
);
const imageGenStatusMeta = computed(() => {
  if (!imageGenForm.enabled) {
    return { cls: '', text: '当前使用 agy-cli' };
  }
  const hasBase = /^https?:\/\/\S+/i.test(imageGenForm.baseUrl.trim());
  const hasModel = imageGenForm.model.trim().length > 0;
  if (hasBase && hasModel) {
    return { cls: 'badge-success', text: '外置接口生效中' };
  }
  return { cls: 'badge-warn', text: '配置不完整 · 回退 agy-cli' };
});

let lastSyncedOwner = props.snapshot.config.qq.ownerOpenId;
let lastSyncedC2CJson = JSON.stringify(props.snapshot.config.qq.allowC2c);
let lastSyncedTheme = props.snapshot.config.theme;
let lastSyncedTickInterval = props.snapshot.config.autonomy.tickIntervalSecs;

watch(
  () => props.snapshot.qqStatus,
  (next) => {
    if (next) qqStatus.value = next;
  },
);
watch(
  () => props.snapshot.pairing,
  (next) => {
    if (next) pairing.value = next;
  },
);
watch(
  () => props.snapshot.cliStatus,
  (next) => {
    if (next) cliStatus.value = next;
  },
);
watch(
  () => props.snapshot.brainStatus,
  (next) => {
    if (next) brainStatus.value = next;
  },
);
watch(
  () => props.snapshot.recentLogs,
  (next) => {
    if (!logsLoading.value && next?.length) {
      diagnosticLogs.value = next;
    }
  },
);
watch(
  () => props.snapshot.config,
  (cfg) => {
    if (!cfg) return;
    const nextOwner = cfg.qq?.ownerOpenId ?? '';
    if (nextOwner !== lastSyncedOwner) {
      qqForm.ownerOpenId = nextOwner;
      lastSyncedOwner = nextOwner;
    }
    const nextC2CJson = JSON.stringify(cfg.qq?.allowC2c ?? []);
    if (nextC2CJson !== lastSyncedC2CJson) {
      qqForm.allowC2c = [...(cfg.qq?.allowC2c ?? [])];
      lastSyncedC2CJson = nextC2CJson;
    }
    const nextTheme = cfg.theme;
    if (nextTheme && nextTheme !== lastSyncedTheme) {
      desktopForm.theme = nextTheme;
      lastSyncedTheme = nextTheme;
    }
    const nextTick = cfg.autonomy?.tickIntervalSecs;
    if (typeof nextTick === 'number' && nextTick !== lastSyncedTickInterval) {
      desktopForm.tickIntervalSecs = nextTick;
      lastSyncedTickInterval = nextTick;
    }
  },
);

const qqCanDisconnect = computed(() =>
  ['connected', 'connecting', 'reconnecting'].includes(qqStatus.value.state),
);

const qqStateMeta = computed(() => {
  const s = qqStatus.value.state;
  if (s === 'connected') return { cls: 'badge-success', text: '已连接' };
  if (s === 'connecting') return { cls: 'badge-warn', text: '连接中' };
  if (s === 'reconnecting') return { cls: 'badge-warn', text: '重连中' };
  if (s === 'error') return { cls: 'badge-danger', text: '连接异常' };
  return { cls: '', text: '未连接' };
});

function addWhitelistItem(list: string[], value: string, clearFn: () => void) {
  const trimmed = value.trim();
  if (!trimmed) return;
  if (!list.includes(trimmed)) {
    list.push(trimmed);
  }
  clearFn();
}

function handleTagKeydown(e: KeyboardEvent, list: string[], getValue: () => string, clearFn: () => void) {
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === 'Enter') {
    e.preventDefault();
    addWhitelistItem(list, getValue(), clearFn);
  }
}

function removeWhitelistItem(list: string[], idx: number) {
  list.splice(idx, 1);
}

async function saveQQConfig(): Promise<boolean> {
  qqSaving.value = true;
  try {
    const qqPatch: Record<string, unknown> = {
      appId: qqForm.appId.trim(),
      sandbox: qqForm.sandbox,
      ownerOpenId: qqForm.ownerOpenId.trim(),
      allowC2c: qqForm.allowC2c,
      allowGroups: qqForm.allowGroups,
    };
    // 若留空表示保留已有密钥
    if (qqForm.appSecret.trim()) {
      qqPatch.appSecret = qqForm.appSecret.trim();
    }
    const updated = await UpdateConfig(JSON.stringify({ qq: qqPatch }));
    qqForm.appSecret = '';
    lastSyncedOwner = updated.qq.ownerOpenId;
    lastSyncedC2CJson = JSON.stringify(updated.qq.allowC2c);
    emit('update-config', updated);
    emit('notify', 'QQ 接入配置已保存', 'success');
    return true;
  } catch (err) {
    emit('notify', `保存 QQ 配置失败：${formatIpcError(err)}`, 'error');
    return false;
  } finally {
    qqSaving.value = false;
  }
}

async function toggleQQConnection() {
  if (qqCanDisconnect.value) {
    qqConnecting.value = true;
    try {
      qqStatus.value = await QQDisconnect();
      emit('notify', '已断开 QQ 机器人连接', 'info');
    } catch (err) {
      emit('notify', `断开失败：${formatIpcError(err)}`, 'error');
    } finally {
      qqConnecting.value = false;
    }
    return;
  }

  appIdTouched.value = true;
  if (!qqForm.appId.trim()) {
    emit('notify', '请先填写 QQ AppID', 'error');
    return;
  }

  qqConnecting.value = true;
  try {
    const savedOk = await saveQQConfig();
    if (!savedOk) return;
    qqStatus.value = await QQConnect();
    emit('notify', '已发起 QQ 机器人连接', 'success');
  } catch (err) {
    emit('notify', `连接 QQ 失败：${formatIpcError(err)}`, 'error');
  } finally {
    qqConnecting.value = false;
  }
}

async function handleCreatePairCode() {
  pairingLoading.value = true;
  pairCopied.value = false;
  try {
    pairing.value = await CreatePairCode();
    emit('notify', `已生成配对指令：pair ${pairing.value.code}`, 'success');
  } catch (err) {
    emit('notify', `生成配对码失败：${formatIpcError(err)}`, 'error');
  } finally {
    pairingLoading.value = false;
  }
}

async function copyPairCommand() {
  if (!pairing.value.code) return;
  const text = `pair ${pairing.value.code}`;
  try {
    await navigator.clipboard.writeText(text);
    pairCopied.value = true;
    emit('notify', `已复制「${text}」`, 'success');
    window.setTimeout(() => {
      pairCopied.value = false;
    }, 2200);
  } catch {
    emit('notify', `请手动复制：${text}`, 'info');
  }
}

async function handleProbeCli() {
  probingCli.value = true;
  try {
    cliStatus.value = await ProbeAgy(agyForm.binaryPath.trim());
    emit('notify', cliStatus.value.installed ? 'CLI 探测正常' : '未检测到可用 CLI', cliStatus.value.installed ? 'success' : 'error');
  } catch (err) {
    emit('notify', `探测失败：${formatIpcError(err)}`, 'error');
  } finally {
    probingCli.value = false;
  }
}

async function handleFetchModels(forceRefresh = false) {
  loadingModels.value = true;
  try {
    const customPath = agyForm.binaryPath.trim();
    models.value = forceRefresh ? await RefreshAgyModels(customPath) : await ListAgyModels(customPath);
    if (forceRefresh) {
      emit('notify', `已刷新模型列表（共 ${models.value.length} 个）`, 'success');
    }
  } catch (err) {
    emit('notify', `拉取模型列表失败：${formatIpcError(err)}`, 'error');
  } finally {
    loadingModels.value = false;
  }
}

async function selectModel(modelId: string) {
  agyForm.model = modelId;
  try {
    const updated = await UpdateConfig(
      JSON.stringify({
        agy: { model: modelId },
      }),
    );
    emit('update-config', updated);
    emit('notify', `已切换模型为 ${modelId}，运行中的常驻大脑会自动重启生效`, 'success');
  } catch (err) {
    emit('notify', `切换模型失败：${formatIpcError(err)}`, 'error');
  }
}

async function saveAgyConfig() {
  timeoutTouched.value = true;
  if (timeoutInvalid.value) {
    emit('notify', '单轮超时需介于 10 至 600 秒之间', 'error');
    return;
  }
  savingAgy.value = true;
  try {
    const updated = await UpdateConfig(
      JSON.stringify({
        agy: {
          binaryPath: agyForm.binaryPath.trim(),
          model: agyForm.model,
          persistentStream: agyForm.persistentStream,
          turnTimeoutSecs: Number(agyForm.turnTimeoutSecs),
          maxTurnsBeforeRotate: Number(agyForm.maxTurnsBeforeRotate),
          idleRotateMinutes: Number(agyForm.idleRotateMinutes),
        },
      }),
    );
    emit('update-config', updated);
    emit('notify', 'Antigravity CLI 配置已保存，常驻大脑将自动按新配置重启', 'success');
  } catch (err) {
    emit('notify', `保存 CLI 配置失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingAgy.value = false;
  }
}

async function handleRestartBrain() {
  restartingBrain.value = true;
  try {
    brainStatus.value = await RestartBrain();
    emit('notify', '已重启常驻大脑流式会话', 'success');
    emit('refresh-snapshot');
  } catch (err) {
    emit('notify', `重启大脑失败：${formatIpcError(err)}`, 'error');
  } finally {
    restartingBrain.value = false;
  }
}

async function toggleDiagnosticLogs() {
  logsDrawerOpen.value = !logsDrawerOpen.value;
  if (logsDrawerOpen.value) {
    logsLoading.value = true;
    try {
      diagnosticLogs.value = await GetDiagnosticLogs(60);
    } catch (err) {
      emit('notify', `读取日志失败：${formatIpcError(err)}`, 'error');
    } finally {
      logsLoading.value = false;
    }
  }
}

async function handleThemeChange(theme: ThemeMode) {
  desktopForm.theme = theme;
  if (theme === 'system') {
    document.documentElement.removeAttribute('data-theme');
  } else {
    document.documentElement.setAttribute('data-theme', theme);
  }
  try {
    const updated = await UpdateConfig(JSON.stringify({ theme }));
    emit('update-config', updated);
  } catch (err) {
    emit('notify', `保存主题失败：${formatIpcError(err)}`, 'error');
  }
}

async function saveDesktopConfig() {
  const minDelay = Math.max(0, Number(desktopForm.minTypingDelayMs) || 0);
  const maxDelay = Math.max(minDelay, Number(desktopForm.maxTypingDelayMs) || minDelay);
  desktopForm.minTypingDelayMs = minDelay;
  desktopForm.maxTypingDelayMs = maxDelay;

  savingDesktop.value = true;
  try {
    const updated = await UpdateConfig(
      JSON.stringify({
        enabled: desktopForm.enabled,
        dryRun: desktopForm.dryRun,
        closeToTaskbar: desktopForm.closeToTaskbar,
        theme: desktopForm.theme,
        chat: {
          debounceMs: Number(desktopForm.debounceMs),
          maxBubblesC2c: Number(desktopForm.maxBubblesC2c),
          maxBubblesGroup: Number(desktopForm.maxBubblesGroup),
          minTypingDelayMs: minDelay,
          maxTypingDelayMs: maxDelay,
          recentHistoryLimit: Number(desktopForm.recentHistoryLimit),
        },
        memory: {
          recallLimit: Number(desktopForm.recallLimit),
          baseHalfLifeDays: Number(desktopForm.baseHalfLifeDays),
          consolidationThreshold: Number(desktopForm.consolidationThreshold),
        },
        autonomy: {
          tickIntervalSecs: Number(desktopForm.tickIntervalSecs),
        },
      }),
    );
    lastSyncedTickInterval = updated.autonomy.tickIntervalSecs;
    emit('update-config', updated);
    emit('notify', '桌面、对话与记忆配置已保存（关闭窗口行为在重启应用后生效）', 'success');
  } catch (err) {
    emit('notify', `保存桌面配置失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingDesktop.value = false;
  }
}

async function handleQuitApp() {
  try {
    await QuitApp();
  } catch (err) {
    emit('notify', `退出应用失败：${formatIpcError(err)}`, 'error');
  }
}

function handleClearImageApiKey() {
  imageGenForm.apiKey = '';
  clearImageApiKey.value = true;
}

async function saveImageGenConfig() {
  imageBaseUrlTouched.value = true;
  imageTimeoutTouched.value = true;
  if (imageBaseUrlInvalid.value) {
    emit('notify', 'Base URL 需以 http:// 或 https:// 开头', 'error');
    return;
  }
  if (imageTimeoutInvalid.value) {
    emit('notify', '请求超时需介于 15 至 600 秒之间', 'error');
    return;
  }

  savingImageGen.value = true;
  try {
    const patch: Record<string, unknown> = {
      enabled: imageGenForm.enabled,
      baseUrl: imageGenForm.baseUrl.trim(),
      model: imageGenForm.model.trim(),
      quality: imageGenForm.quality.trim(),
      style: imageGenForm.style.trim(),
      responseFormat: imageGenForm.responseFormat.trim(),
      timeoutSecs: Number(imageGenForm.timeoutSecs),
    };
    if (clearImageApiKey.value) {
      patch.clearApiKey = true;
    } else if (imageGenForm.apiKey.trim()) {
      patch.apiKey = imageGenForm.apiKey.trim();
    }

    const updated = await UpdateConfig(JSON.stringify({ imageGen: patch }));
    imageGenForm.apiKey = '';
    clearImageApiKey.value = false;
    imageBaseUrlTouched.value = false;
    imageTimeoutTouched.value = false;
    emit('update-config', updated);

    if (updated.imageGen.enabled && updated.imageGen.baseUrl && updated.imageGen.model) {
      emit('notify', `已保存并启用外置生图接口（${updated.imageGen.model}），即时生效`, 'success');
    } else if (updated.imageGen.enabled) {
      emit('notify', '外置生图配置已保存，因地址或模型未填完整将自动使用 agy-cli', 'info');
    } else {
      emit('notify', '生图配置已保存，当前使用 agy-cli 生图', 'success');
    }
  } catch (err) {
    emit('notify', `保存生图配置失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingImageGen.value = false;
  }
}

onMounted(() => {
  void handleFetchModels();
});
</script>

<template>
  <div class="settings-view">
    <div class="settings-inner">
      <header class="settings-header">
        <div>
          <h1 class="settings-title">设置</h1>
          <p class="settings-sub">管理 Antigravity CLI、QQ 机器人接入、外置生图服务与桌面交互偏好</p>
        </div>

        <div class="settings-tabs" role="tablist" aria-label="设置分区">
          <button
            v-for="tab in sectionTabs"
            :key="tab.id"
            type="button"
            role="tab"
            class="settings-tab"
            :class="{ active: activeSection === tab.id }"
            :aria-selected="activeSection === tab.id"
            @click="selectSection(tab.id)"
          >
            <Icons :name="tab.icon" :size="15" />
            <span>{{ tab.label }}</span>
          </button>
        </div>
      </header>

      <!-- 分区一：连接与模型（使用 v-show 保留未保存草稿） -->
      <div v-show="activeSection === 'connection'" class="settings-section-panel">
        <section class="panel-card">
          <div class="section-header">
            <h2 class="section-title">
              <Icons name="brain" :size="17" />
              <span>Antigravity CLI 与模型</span>
            </h2>
            <div class="header-actions">
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                :disabled="probingCli"
                @click="handleProbeCli"
              >
                <Icons name="refresh" :size="13" :class="{ spin: probingCli }" />
                <span>重新探测</span>
              </button>
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                :disabled="loadingModels"
                @click="handleFetchModels(true)"
              >
                <Icons name="spark" :size="13" :class="{ spin: loadingModels }" />
                <span>刷新模型</span>
              </button>
              <button
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="restartingBrain"
                @click="handleRestartBrain"
              >
                <Icons v-if="restartingBrain" name="refresh" :size="13" class="spin" />
                <span>重启常驻大脑</span>
              </button>
            </div>
          </div>

          <!-- CLI 探测状态条 -->
          <div class="cli-status-grid">
            <div class="cli-kv">
              <span class="kv-label">安装状态</span>
              <span class="badge" :class="cliStatus.installed ? 'badge-success' : 'badge-danger'">
                {{ cliStatus.installed ? '已安装' : '未找到' }}
              </span>
            </div>
            <div class="cli-kv">
              <span class="kv-label">登录鉴权</span>
              <span class="badge" :class="cliStatus.authenticated ? 'badge-success' : 'badge-warn'">
                {{ cliStatus.authenticated ? '已登录' : '未验证' }}
              </span>
            </div>
            <div class="cli-kv">
              <span class="kv-label">版本</span>
              <span class="kv-val mono">{{ cliStatus.version || '-' }}</span>
            </div>
            <div class="cli-kv">
              <span class="kv-label">轮次 / 缓存</span>
              <span class="kv-val mono">
                {{ brainStatus.turnCount }} 轮 · {{ brainStatus.lastCacheReadTokens }} tokens
              </span>
            </div>
          </div>

          <div v-if="cliStatus.error" class="inline-alert warn">
            <Icons name="alert" :size="14" />
            <span>{{ cliStatus.error }}</span>
          </div>

          <!-- 对话模型下拉选择 -->
          <div class="models-block">
            <label class="field-label" for="agy-model-select">对话模型</label>
            <select
              id="agy-model-select"
              :value="agyForm.model"
              class="field-select"
              :disabled="loadingModels"
              @change="selectModel(($event.target as HTMLSelectElement).value)"
            >
              <option v-for="m in models" :key="m.id" :value="m.id">
                {{ m.recommended ? '[推荐] ' : '' }}{{ m.displayName || m.id }} ({{ m.id }})
              </option>
              <option v-if="!models.some((m) => m.id === agyForm.model)" :value="agyForm.model">
                {{ agyForm.model }}
              </option>
            </select>
            <p class="field-hint">切换模型或保存会话参数后，后台运行中的常驻大脑会自动重启生效；也可随时点击右上角手动重启。</p>
          </div>

          <div class="form-grid-2">
            <div>
              <label class="field-label" for="agy-binary-path">自定义 CLI 路径（留空自动探测）</label>
              <input
                id="agy-binary-path"
                v-model="agyForm.binaryPath"
                type="text"
                class="field-input mono"
                placeholder="/Users/.../.local/bin/agy"
              />
            </div>

            <div>
              <label class="field-label" for="agy-timeout">单轮超时（秒，10–600）</label>
              <input
                id="agy-timeout"
                v-model.number="agyForm.turnTimeoutSecs"
                type="number"
                min="10"
                max="600"
                class="field-input"
                :aria-invalid="timeoutInvalid"
                @blur="timeoutTouched = true"
              />
              <p v-if="timeoutInvalid" class="field-error">请输入 10 到 600 之间的秒数</p>
            </div>
          </div>

          <div class="form-grid-2">
            <div>
              <label class="field-label" for="agy-max-turns">自动轮转轮次（maxTurnsBeforeRotate）</label>
              <input
                id="agy-max-turns"
                v-model.number="agyForm.maxTurnsBeforeRotate"
                type="number"
                min="5"
                max="200"
                class="field-input"
              />
            </div>

            <div>
              <label class="field-label" for="agy-idle-rotate">空闲自动轮转（分钟，idleRotateMinutes）</label>
              <input
                id="agy-idle-rotate"
                v-model.number="agyForm.idleRotateMinutes"
                type="number"
                min="5"
                max="1440"
                class="field-input"
              />
            </div>
          </div>

          <div class="switch-row">
            <div>
              <div class="switch-title">常驻流式会话（persistentStream）</div>
              <div class="switch-sub">保持 `agy` 子进程常驻并复用上下文缓存，显著降低连续对话耗时</div>
            </div>
            <button
              type="button"
              role="switch"
              class="switch-control"
              :aria-checked="agyForm.persistentStream"
              @click="agyForm.persistentStream = !agyForm.persistentStream"
            >
              <span class="switch-thumb" />
            </button>
          </div>

          <!-- 实时诊断日志抽屉 -->
          <div class="diag-drawer">
            <button type="button" class="btn btn-ghost btn-sm" @click="toggleDiagnosticLogs">
              <Icons :name="logsDrawerOpen ? 'chevron-down' : 'chevron-right'" :size="14" />
              <Icons name="terminal" :size="14" />
              <span>实时诊断日志（{{ diagnosticLogs.length }}）</span>
            </button>

            <div v-if="logsDrawerOpen" class="diag-list">
              <div v-if="logsLoading" class="diag-empty">正在读取日志...</div>
              <div v-else-if="diagnosticLogs.length === 0" class="diag-empty">暂无诊断日志</div>
              <div
                v-for="(entry, idx) in diagnosticLogs"
                :key="entry.id || idx"
                class="diag-row"
                :class="`level-${entry.level}`"
              >
                <span class="diag-time mono">{{ entry.timestamp.slice(11, 19) || entry.timestamp }}</span>
                <span class="diag-level mono">{{ entry.level.toUpperCase() }}</span>
                <span class="diag-msg">{{ entry.message }}</span>
              </div>
            </div>
          </div>

          <div class="card-footer">
            <button type="button" class="btn btn-primary" :disabled="savingAgy" @click="saveAgyConfig">
              <Icons v-if="savingAgy" name="refresh" :size="14" class="spin" />
              <span>保存 CLI 配置</span>
            </button>
          </div>
        </section>

        <section class="panel-card">
          <div class="section-header">
            <h2 class="section-title">
              <Icons name="bot" :size="17" />
              <span>QQ 官方机器人接入</span>
            </h2>
            <div class="header-actions">
              <span class="badge" :class="qqStateMeta.cls">
                {{ qqStateMeta.text }}
                <template v-if="qqStatus.botUsername">· {{ qqStatus.botUsername }}</template>
              </span>
              <button
                type="button"
                class="btn btn-sm"
                :class="qqCanDisconnect ? 'btn-danger' : 'btn-primary'"
                :disabled="qqConnecting"
                @click="toggleQQConnection"
              >
                <Icons v-if="qqConnecting" name="refresh" :size="13" class="spin" />
                <span>{{ qqCanDisconnect ? '断开连接' : '连接 QQ' }}</span>
              </button>
            </div>
          </div>

          <div v-if="qqStatus.error" class="inline-alert error">
            <Icons name="alert" :size="14" />
            <span>{{ qqStatus.error }}</span>
          </div>

          <div class="form-grid-2">
            <div>
              <label class="field-label" for="qq-app-id">AppID</label>
              <input
                id="qq-app-id"
                v-model="qqForm.appId"
                type="text"
                class="field-input"
                placeholder="输入 QQ 开放平台机器人 AppID"
                :aria-invalid="appIdInvalid"
                @blur="appIdTouched = true"
              />
              <p v-if="appIdInvalid" class="field-error">连接前请填写 AppID</p>
            </div>

            <div>
              <label class="field-label" for="qq-app-secret">AppSecret</label>
              <div class="secret-wrap">
                <input
                  id="qq-app-secret"
                  v-model="qqForm.appSecret"
                  :type="showAppSecret ? 'text' : 'password'"
                  class="field-input"
                  :placeholder="
                    snapshot.config.qq.appSecretConfigured
                      ? `已配置（${snapshot.config.qq.appSecretMasked || '已脱敏'}），留空表示保留`
                      : '输入机器人 AppSecret'
                  "
                />
                <button
                  type="button"
                  class="btn-icon secret-toggle"
                  :aria-pressed="showAppSecret"
                  :aria-label="showAppSecret ? '隐藏密钥' : '显示密钥'"
                  @click="showAppSecret = !showAppSecret"
                >
                  <Icons :name="showAppSecret ? 'eye-off' : 'eye'" :size="15" />
                </button>
              </div>
              <p v-if="snapshot.config.qq.appSecretConfigured" class="field-hint">
                已保存密钥 {{ snapshot.config.qq.appSecretMasked }}，留空保存将保留原密钥。
              </p>
            </div>
          </div>

          <div class="switch-row">
            <div>
              <div class="switch-title">沙箱测试环境（Sandbox）</div>
              <div class="switch-sub">开启后连接 `sandbox.api.sgroup.qq.com` 测试节点</div>
            </div>
            <button
              type="button"
              role="switch"
              class="switch-control"
              :aria-checked="qqForm.sandbox"
              @click="qqForm.sandbox = !qqForm.sandbox"
            >
              <span class="switch-thumb" />
            </button>
          </div>

          <!-- 一键认主配对 -->
          <div class="pairing-box">
            <div class="pairing-info">
              <div class="pairing-title">
                <Icons name="shield" :size="15" />
                <span>认主配对与权限</span>
              </div>
              <p class="pairing-sub">
                已绑定主人 OpenID：
                <code class="mono-tag">{{ qqForm.ownerOpenId || '尚未绑定' }}</code>
              </p>
            </div>

            <div class="pairing-controls">
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                :disabled="pairingLoading"
                @click="handleCreatePairCode"
              >
                <Icons v-if="pairingLoading" name="refresh" :size="13" class="spin" />
                <span>生成 6 位配对码</span>
              </button>

              <div v-if="pairing.code" class="pair-code-chip">
                <code>pair {{ pairing.code }}</code>
                <button
                  type="button"
                  class="btn-icon"
                  title="复制配对指令"
                  @click="copyPairCommand"
                >
                  <Icons :name="pairCopied ? 'check' : 'copy'" :size="13" />
                </button>
              </div>
            </div>
          </div>

          <!-- 主人 OpenID 与白名单 -->
          <div class="form-grid-2">
            <div>
              <label class="field-label" for="qq-owner-openid">主人 OpenID（手动微调）</label>
              <input
                id="qq-owner-openid"
                v-model="qqForm.ownerOpenId"
                type="text"
                class="field-input"
                placeholder="配对后自动写入，也可手动输入"
              />
            </div>
          </div>

          <div class="form-grid-2 whitelist-grid">
            <div>
              <label class="field-label">允许私聊白名单（allowC2c）</label>
              <div class="tag-input-row">
                <input
                  v-model="newC2cInput"
                  type="text"
                  class="field-input"
                  placeholder="输入 OpenID 后回车添加"
                  @keydown="handleTagKeydown($event, qqForm.allowC2c, () => newC2cInput, () => (newC2cInput = ''))"
                />
                <button
                  type="button"
                  class="btn btn-secondary btn-sm"
                  @click="addWhitelistItem(qqForm.allowC2c, newC2cInput, () => (newC2cInput = ''))"
                >
                  <Icons name="plus" :size="13" />
                  <span>添加</span>
                </button>
              </div>
              <div v-if="qqForm.allowC2c.length" class="chip-list">
                <span v-for="(id, idx) in qqForm.allowC2c" :key="id" class="chip">
                  <span>{{ id }}</span>
                  <button type="button" class="chip-del" @click="removeWhitelistItem(qqForm.allowC2c, idx)">
                    <Icons name="x" :size="11" />
                  </button>
                </span>
              </div>
            </div>

            <div>
              <label class="field-label">允许群聊白名单（allowGroups）</label>
              <div class="tag-input-row">
                <input
                  v-model="newGroupInput"
                  type="text"
                  class="field-input"
                  placeholder="输入 GroupOpenID 后回车添加"
                  @keydown="handleTagKeydown($event, qqForm.allowGroups, () => newGroupInput, () => (newGroupInput = ''))"
                />
                <button
                  type="button"
                  class="btn btn-secondary btn-sm"
                  @click="addWhitelistItem(qqForm.allowGroups, newGroupInput, () => (newGroupInput = ''))"
                >
                  <Icons name="plus" :size="13" />
                  <span>添加</span>
                </button>
              </div>
              <div v-if="qqForm.allowGroups.length" class="chip-list">
                <span v-for="(gid, idx) in qqForm.allowGroups" :key="gid" class="chip">
                  <span>{{ gid }}</span>
                  <button type="button" class="chip-del" @click="removeWhitelistItem(qqForm.allowGroups, idx)">
                    <Icons name="x" :size="11" />
                  </button>
                </span>
              </div>
            </div>
          </div>

          <div class="card-footer">
            <button type="button" class="btn btn-primary" :disabled="qqSaving" @click="saveQQConfig">
              <Icons v-if="qqSaving" name="refresh" :size="14" class="spin" />
              <span>保存 QQ 配置</span>
            </button>
          </div>
        </section>
      </div>

      <!-- 分区二：外置生图接口（OpenAI 规范） -->
      <section v-show="activeSection === 'imageGen'" class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="palette" :size="17" />
            <span>外置生图接口（OpenAI 规范）</span>
          </h2>
          <div class="header-actions">
            <span class="badge" :class="imageGenStatusMeta.cls">{{ imageGenStatusMeta.text }}</span>
          </div>
        </div>

        <div class="switch-row">
          <div>
            <div class="switch-title">启用外置生图接口</div>
            <div class="switch-sub">开启且填妥 Base URL 与模型后优先调用 OpenAI 规范 /v1/images/generations，否则自动使用 agy-cli 生图（保存后即时生效）</div>
          </div>
          <button
            type="button"
            role="switch"
            class="switch-control"
            :aria-checked="imageGenForm.enabled"
            @click="imageGenForm.enabled = !imageGenForm.enabled"
          >
            <span class="switch-thumb" />
          </button>
        </div>

        <div class="form-grid-2">
          <div>
            <label class="field-label" for="imagegen-base-url">接口 Base URL</label>
            <input
              id="imagegen-base-url"
              v-model="imageGenForm.baseUrl"
              type="text"
              class="field-input mono"
              placeholder="https://api.openai.com/v1"
              :aria-invalid="imageBaseUrlInvalid"
              @blur="imageBaseUrlTouched = true"
            />
            <p v-if="imageBaseUrlInvalid" class="field-error">需填写有效的 http:// 或 https:// 地址</p>
            <p v-else class="field-hint">支持填写根地址（自动补全 /v1/images/generations）或完整端点地址。</p>
          </div>

          <div>
            <label class="field-label" for="imagegen-api-key">API Key（可选，无鉴权本地服务可留空）</label>
            <div class="secret-wrap">
              <input
                id="imagegen-api-key"
                v-model="imageGenForm.apiKey"
                :type="showImageApiKey ? 'text' : 'password'"
                class="field-input"
                :placeholder="
                  clearImageApiKey
                    ? '保存后将清空已存密钥'
                    : snapshot.config.imageGen?.apiKeyConfigured
                      ? `已配置（${snapshot.config.imageGen.apiKeyMasked || '已脱敏'}），留空保留`
                      : '输入 Bearer API Key'
                "
                @input="clearImageApiKey = false"
              />
              <button
                type="button"
                class="btn-icon secret-toggle"
                :aria-pressed="showImageApiKey"
                :aria-label="showImageApiKey ? '隐藏 API Key' : '显示 API Key'"
                @click="showImageApiKey = !showImageApiKey"
              >
                <Icons :name="showImageApiKey ? 'eye-off' : 'eye'" :size="15" />
              </button>
            </div>
            <div v-if="snapshot.config.imageGen?.apiKeyConfigured || clearImageApiKey" class="secret-actions-row">
              <span class="field-hint">
                <template v-if="clearImageApiKey">已标记清空密钥，点击保存后生效。</template>
                <template v-else>已保存密钥 {{ snapshot.config.imageGen.apiKeyMasked }}，留空保存将保留原密钥。</template>
              </span>
              <button
                v-if="snapshot.config.imageGen?.apiKeyConfigured && !clearImageApiKey"
                type="button"
                class="btn-link"
                @click="handleClearImageApiKey"
              >
                清空已保存密钥
              </button>
            </div>
          </div>
        </div>

        <div class="form-grid-2">
          <div>
            <label class="field-label" for="imagegen-model">生图模型（Model）</label>
            <input
              id="imagegen-model"
              v-model="imageGenForm.model"
              type="text"
              list="imagegen-model-presets"
              class="field-input mono"
              placeholder="gpt-image-2.6 / dall-e-3"
            />
            <datalist id="imagegen-model-presets">
              <option value="gpt-image-2.6" />
              <option value="gpt-image-1" />
              <option value="dall-e-3" />
              <option value="dall-e-2" />
              <option value="flux-1.1-pro" />
              <option value="black-forest-labs/FLUX.1-schnell" />
            </datalist>
            <p class="field-hint">图片尺寸由 agy-cli 根据画面构图与对话需求自主控制。</p>
          </div>

          <div>
            <label class="field-label" for="imagegen-timeout">请求超时（秒，15–600）</label>
            <input
              id="imagegen-timeout"
              v-model.number="imageGenForm.timeoutSecs"
              type="number"
              min="15"
              max="600"
              class="field-input"
              :aria-invalid="imageTimeoutInvalid"
              @blur="imageTimeoutTouched = true"
            />
            <p v-if="imageTimeoutInvalid" class="field-error">请输入 15 到 600 之间的秒数</p>
          </div>
        </div>

        <div class="form-grid-3">
          <div>
            <label class="field-label" for="imagegen-response-format">响应格式（Response Format）</label>
            <select
              id="imagegen-response-format"
              v-model="imageGenForm.responseFormat"
              class="field-select"
            >
              <option value="">自动（推荐，兼容 gpt-image-2.6）</option>
              <option value="b64_json">b64_json（内联 Base64）</option>
              <option value="url">url（服务端临时链接下载）</option>
            </select>
          </div>

          <div>
            <label class="field-label" for="imagegen-quality">画质（Quality，可选）</label>
            <select id="imagegen-quality" v-model="imageGenForm.quality" class="field-select">
              <option value="">自动（不传）</option>
              <option value="auto">auto</option>
              <option value="high">high</option>
              <option value="medium">medium</option>
              <option value="low">low</option>
              <option value="standard">standard</option>
              <option value="hd">hd</option>
            </select>
          </div>

          <div>
            <label class="field-label" for="imagegen-style">风格（Style，可选）</label>
            <select id="imagegen-style" v-model="imageGenForm.style" class="field-select">
              <option value="">不指定（默认）</option>
              <option value="vivid">vivid（鲜明丰富）</option>
              <option value="natural">natural（自然写实）</option>
            </select>
          </div>
        </div>

        <div class="card-footer">
          <button type="button" class="btn btn-primary" :disabled="savingImageGen" @click="saveImageGenConfig">
            <Icons v-if="savingImageGen" name="refresh" :size="14" class="spin" />
            <span>保存外置生图配置</span>
          </button>
        </div>
      </section>

      <!-- 分区三：通用与外观 -->
      <section v-show="activeSection === 'general'" class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="sliders" :size="17" />
            <span>桌面交互与外观</span>
          </h2>
        </div>

        <div class="theme-picker">
          <span class="field-label">外观主题（即时生效）</span>
          <div class="theme-options">
            <button
              type="button"
              class="theme-option"
              :class="{ active: desktopForm.theme === 'system' }"
              @click="handleThemeChange('system')"
            >
              <Icons name="monitor" :size="15" />
              <span>跟随系统</span>
            </button>
            <button
              type="button"
              class="theme-option"
              :class="{ active: desktopForm.theme === 'light' }"
              @click="handleThemeChange('light')"
            >
              <Icons name="sun" :size="15" />
              <span>温润浅色</span>
            </button>
            <button
              type="button"
              class="theme-option"
              :class="{ active: desktopForm.theme === 'dark' }"
              @click="handleThemeChange('dark')"
            >
              <Icons name="moon" :size="15" />
              <span>深海暗色</span>
            </button>
          </div>
        </div>

        <div class="switch-row">
          <div>
            <div class="switch-title">启用伴侣响应</div>
            <div class="switch-sub">关闭后将暂停所有 QQ 消息与自动回应</div>
          </div>
          <button
            type="button"
            role="switch"
            class="switch-control"
            :aria-checked="desktopForm.enabled"
            @click="desktopForm.enabled = !desktopForm.enabled"
          >
            <span class="switch-thumb" />
          </button>
        </div>

        <div class="switch-row">
          <div>
            <div class="switch-title">演练模式（dryRun）</div>
            <div class="switch-sub">生成回复但不向 QQ 外发真实消息，适合联调人格与记忆</div>
          </div>
          <button
            type="button"
            role="switch"
            class="switch-control"
            :aria-checked="desktopForm.dryRun"
            @click="desktopForm.dryRun = !desktopForm.dryRun"
          >
            <span class="switch-thumb" />
          </button>
        </div>

        <div class="switch-row">
          <div>
            <div class="switch-title">
              {{ platformIsMac ? '关闭窗口时保留在程序坞后台运行' : '关闭窗口时最小化到系统托盘 / 任务栏' }}
            </div>
            <div class="switch-sub">
              {{
                platformIsMac
                  ? '默认开启：点击左上角关闭按钮隐藏窗口并保留后台运行与 QQ 响应；可按 Cmd+Q、右键程序坞图标或点击下方按钮彻底退出（修改后重启生效）'
                  : '默认开启：点击右上角关闭按钮将应用收起到任务栏后台运行并继续响应 QQ；可通过下方「彻底退出应用」结束进程（修改后重启生效）'
              }}
            </div>
          </div>
          <button
            type="button"
            role="switch"
            class="switch-control"
            :aria-checked="desktopForm.closeToTaskbar"
            @click="desktopForm.closeToTaskbar = !desktopForm.closeToTaskbar"
          >
            <span class="switch-thumb" />
          </button>
        </div>

        <div class="form-grid-2">
          <div>
            <label class="field-label" for="chat-debounce">QQ 连发防抖等待（毫秒）</label>
            <input
              id="chat-debounce"
              v-model.number="desktopForm.debounceMs"
              type="number"
              min="0"
              max="15000"
              class="field-input"
            />
          </div>
          <div>
            <label class="field-label" for="chat-max-bubbles">单轮最大气泡数（C2C）</label>
            <input
              id="chat-max-bubbles"
              v-model.number="desktopForm.maxBubblesC2c"
              type="number"
              min="1"
              max="10"
              class="field-input"
            />
          </div>
        </div>

        <!-- 可折叠：高级对话与记忆参数 -->
        <div class="advanced-drawer">
          <button
            type="button"
            class="btn btn-ghost btn-sm advanced-toggle"
            :aria-expanded="advancedOpen"
            @click="advancedOpen = !advancedOpen"
          >
            <Icons :name="advancedOpen ? 'chevron-down' : 'chevron-right'" :size="14" />
            <Icons name="sliders" :size="14" />
            <span>高级对话与记忆参数</span>
          </button>

          <div v-show="advancedOpen" class="advanced-panel">
            <div class="form-grid-2">
              <div>
                <label class="field-label" for="chat-max-bubbles-group">群聊单轮最大气泡数（maxBubblesGroup）</label>
                <input
                  id="chat-max-bubbles-group"
                  v-model.number="desktopForm.maxBubblesGroup"
                  type="number"
                  min="1"
                  max="12"
                  class="field-input"
                />
              </div>
              <div>
                <label class="field-label" for="chat-recent-limit">上下文记忆条数（recentHistoryLimit）</label>
                <input
                  id="chat-recent-limit"
                  v-model.number="desktopForm.recentHistoryLimit"
                  type="number"
                  min="4"
                  max="100"
                  class="field-input"
                />
              </div>
              <div>
                <label class="field-label" for="chat-min-delay">最小气泡间隔（毫秒，minTypingDelayMs）</label>
                <input
                  id="chat-min-delay"
                  v-model.number="desktopForm.minTypingDelayMs"
                  type="number"
                  min="0"
                  max="5000"
                  class="field-input"
                />
              </div>
              <div>
                <label class="field-label" for="chat-max-delay">最大气泡间隔（毫秒，maxTypingDelayMs）</label>
                <input
                  id="chat-max-delay"
                  v-model.number="desktopForm.maxTypingDelayMs"
                  type="number"
                  min="100"
                  max="10000"
                  class="field-input"
                />
              </div>
              <div>
                <label class="field-label" for="memory-recall-limit">单轮记忆召回上限（recallLimit）</label>
                <input
                  id="memory-recall-limit"
                  v-model.number="desktopForm.recallLimit"
                  type="number"
                  min="1"
                  max="30"
                  class="field-input"
                />
              </div>
              <div>
                <label class="field-label" for="memory-half-life">记忆遗忘基础半衰期（天，baseHalfLifeDays）</label>
                <input
                  id="memory-half-life"
                  v-model.number="desktopForm.baseHalfLifeDays"
                  type="number"
                  min="1"
                  max="365"
                  class="field-input"
                />
              </div>
              <div>
                <label class="field-label" for="memory-consolidation-threshold">自动归档消息阈值（consolidationThreshold）</label>
                <input
                  id="memory-consolidation-threshold"
                  v-model.number="desktopForm.consolidationThreshold"
                  type="number"
                  min="4"
                  max="100"
                  class="field-input"
                />
              </div>
              <div>
                <label class="field-label" for="autonomy-tick-interval">自主节拍巡检间隔（秒，tickIntervalSecs）</label>
                <input
                  id="autonomy-tick-interval"
                  v-model.number="desktopForm.tickIntervalSecs"
                  type="number"
                  min="30"
                  max="3600"
                  class="field-input"
                />
              </div>
            </div>
          </div>
        </div>

        <div class="card-footer">
          <button type="button" class="btn btn-secondary" @click="handleQuitApp">
            <Icons name="x" :size="14" />
            <span>彻底退出应用</span>
          </button>
          <button type="button" class="btn btn-primary" :disabled="savingDesktop" @click="saveDesktopConfig">
            <Icons v-if="savingDesktop" name="refresh" :size="14" class="spin" />
            <span>保存桌面与对话配置</span>
          </button>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.settings-view {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 20px 24px 32px;
}

.settings-inner {
  max-width: 920px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.settings-section-panel {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.advanced-drawer {
  margin-top: 6px;
}

.advanced-toggle {
  padding-left: 4px;
}

.advanced-panel {
  margin-top: 10px;
  padding: 14px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.advanced-panel .form-grid-2:last-child {
  margin-bottom: 0;
}

.settings-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 14px;
}

.settings-title {
  margin: 0;
  font-size: 20px;
  font-weight: 600;
  color: var(--text-primary);
}

.settings-sub {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--text-muted);
}

.settings-tabs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px;
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.settings-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 13px;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 500;
  transition: background-color var(--transition-fast), color var(--transition-fast);
}

.settings-tab:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.settings-tab.active {
  background: var(--bg-active);
  color: var(--accent-primary);
  font-weight: 600;
}

.header-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.form-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 12px;
}

.form-grid-3 {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 12px;
}

.secret-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.secret-wrap .field-input {
  padding-right: 38px;
}

.secret-toggle {
  position: absolute;
  right: 6px;
}

.secret-actions-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.btn-link {
  border: none;
  background: transparent;
  padding: 0;
  font-size: 12px;
  color: var(--status-danger);
  cursor: pointer;
}

.btn-link:hover {
  text-decoration: underline;
}

.switch-title {
  font-size: 13.5px;
  font-weight: 500;
  color: var(--text-primary);
}

.switch-sub {
  font-size: 12px;
  color: var(--text-muted);
}

.pairing-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin: 12px 0;
  padding: 12px 14px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.pairing-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 600;
}

.pairing-sub {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--text-secondary);
}

.mono-tag,
.mono {
  font-family: var(--font-mono);
}

.pairing-controls {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pair-code-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: var(--radius-sm);
  background: var(--accent-soft);
  color: var(--accent-primary);
  font-family: var(--font-mono);
  font-weight: 600;
}

.whitelist-grid {
  margin-top: 6px;
}

.tag-input-row {
  display: flex;
  gap: 8px;
}

.chip-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}

.chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 8px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  font-size: 12px;
  font-family: var(--font-mono);
}

.chip-del {
  border: none;
  background: transparent;
  padding: 2px;
  display: inline-flex;
  color: var(--text-muted);
}

.chip-del:hover {
  color: var(--status-danger);
}

.inline-alert {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  border-radius: var(--radius-sm);
  font-size: 12.5px;
  margin-bottom: 12px;
}

.inline-alert.error {
  background: var(--status-danger-soft);
  color: var(--status-danger);
}

.inline-alert.warn {
  background: var(--status-warn-soft);
  color: var(--status-warn);
}

.inline-alert.info {
  background: var(--accent-soft);
  color: var(--accent-primary);
}

.cli-status-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin-bottom: 14px;
  padding: 12px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.cli-kv {
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-items: flex-start;
}

.kv-label {
  font-size: 11.5px;
  color: var(--text-muted);
}

.kv-val {
  font-size: 12.5px;
  color: var(--text-primary);
}

.models-block {
  margin-bottom: 14px;
}

.diag-drawer {
  margin-top: 8px;
}

.diag-list {
  margin-top: 8px;
  max-height: 220px;
  overflow-y: auto;
  padding: 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.diag-empty {
  font-size: 12px;
  color: var(--text-muted);
}

.diag-row {
  display: flex;
  align-items: baseline;
  gap: 8px;
  font-size: 12px;
}

.diag-time {
  color: var(--text-muted);
  flex-shrink: 0;
}

.diag-level {
  font-size: 11px;
  min-width: 44px;
  color: var(--accent-sky);
}

.level-error .diag-level {
  color: var(--status-danger);
}

.level-warn .diag-level {
  color: var(--status-warn);
}

.diag-msg {
  color: var(--text-primary);
  word-break: break-word;
}

.theme-picker {
  margin-bottom: 12px;
}

.theme-options {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.theme-option {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 10px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-elevated);
  color: var(--text-secondary);
  font-weight: 500;
}

.theme-option:hover {
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.theme-option.active {
  border-color: var(--accent-primary);
  background: var(--accent-soft);
  color: var(--accent-primary);
}

.card-footer {
  margin-top: 14px;
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}

@media (max-width: 780px) {
  .form-grid-2,
  .form-grid-3,
  .cli-status-grid,
  .theme-options {
    grid-template-columns: 1fr;
  }
}
</style>
