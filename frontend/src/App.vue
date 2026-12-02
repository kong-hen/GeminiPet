<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import Icons, { type IconName } from './components/Icons.vue';
import {
  GetDashboardSnapshot,
  UpdateConfig,
  formatIpcError,
  isWailsRuntime,
  subscribeWailsEvent,
} from './api/wails';
import {
  WAILS_EVENTS,
  type BrainStatus,
  type CliStatus,
  type ConnectionStatus,
  type ConversationMessage,
  type DashboardSnapshot,
  type DiagnosticLogEntry,
  type DrawingState,
  type MoodSnapshot,
  type RedactedAppConfig,
  type RoutineState,
  type SettingsSection,
  type Sticker,
  type ThemeMode,
} from './types/api';
import ChatView from './views/ChatView.vue';
import StickersView from './views/StickersView.vue';
import SettingsView from './views/SettingsView.vue';
import PersonaView from './views/PersonaView.vue';
import MemoryView from './views/MemoryView.vue';
import AutonomyView from './views/AutonomyView.vue';

type NavTab = 'chat' | 'stickers' | 'persona' | 'memory' | 'autonomy' | 'settings';

const navItems: Array<{ id: Exclude<NavTab, 'settings'>; label: string; icon: IconName }> = [
  { id: 'chat', label: '对话空间', icon: 'chat' },
  { id: 'stickers', label: '表情包', icon: 'smile' },
  { id: 'persona', label: '人格与心情', icon: 'persona' },
  { id: 'memory', label: '记忆档案', icon: 'memory' },
  { id: 'autonomy', label: '自主与日记', icon: 'autonomy' },
];

const activeTab = ref<NavTab>('chat');
const settingsSection = ref<SettingsSection>('connection');

function openSettings(section: SettingsSection = 'connection') {
  settingsSection.value = section;
  activeTab.value = 'settings';
}
const drawingState = ref<DrawingState>({ active: false, prompt: '' });
const loading = ref(true);
const loadError = ref('');
const snapshot = ref<DashboardSnapshot | null>(null);
const previewBannerDismissed = ref(false);
const wailsConnected = ref(isWailsRuntime());

function detectMacOSFromNavigator(): boolean {
  if (typeof navigator === 'undefined') return true;
  const navPlatform = (navigator.platform || '').toLowerCase();
  const ua = (navigator.userAgent || '').toLowerCase();
  return navPlatform.includes('mac') || ua.includes('mac os') || ua.includes('macintosh');
}

const isMacOS = ref(detectMacOSFromNavigator());
const clockNowMs = ref(Date.now());
let clockTimer: number | null = null;

const sidebarClockText = computed(() => {
  const tz = snapshot.value?.config?.autonomy?.timezone?.trim() || 'Asia/Shanghai';
  const d = new Date(clockNowMs.value);
  try {
    return d.toLocaleTimeString('zh-CN', {
      timeZone: tz,
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    });
  } catch {
    return (
      snapshot.value?.routine?.beijingTime ||
      d.toLocaleTimeString('zh-CN', {
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
      })
    );
  }
});

interface ToastItem {
  id: number;
  kind: 'info' | 'success' | 'error';
  text: string;
}

const toasts = ref<ToastItem[]>([]);
let toastSeq = 0;
const toastTimers = new Map<number, number>();

function pushToast(text: string, kind: ToastItem['kind'] = 'info') {
  toastSeq += 1;
  const id = toastSeq;
  toasts.value.push({ id, kind, text });
  const tid = window.setTimeout(() => {
    toastTimers.delete(id);
    toasts.value = toasts.value.filter((item) => item.id !== id);
  }, 3600);
  toastTimers.set(id, tid);
}

function applyThemeToDocument(theme: ThemeMode | string | undefined) {
  const root = document.documentElement;
  if (theme === 'light' || theme === 'dark') {
    root.setAttribute('data-theme', theme);
  } else {
    root.removeAttribute('data-theme');
  }
}

async function refreshSnapshot() {
  loading.value = true;
  loadError.value = '';
  try {
    const data = await GetDashboardSnapshot();
    snapshot.value = data;
    applyThemeToDocument(data.config?.theme);
  } catch (err) {
    loadError.value = formatIpcError(err);
  } finally {
    loading.value = false;
  }
}

function handleConfigUpdated(nextConfig: RedactedAppConfig) {
  if (!snapshot.value) return;
  snapshot.value = {
    ...snapshot.value,
    config: nextConfig,
  };
  applyThemeToDocument(nextConfig.theme);
}

function handleMoodUpdated(nextMood: MoodSnapshot) {
  if (!snapshot.value) return;
  snapshot.value = {
    ...snapshot.value,
    mood: nextMood,
  };
}

function handleMessagesUpdated(nextMessages: ConversationMessage[]) {
  if (!snapshot.value) return;
  snapshot.value = {
    ...snapshot.value,
    messages: nextMessages,
  };
}

function handleStickersUpdated(nextStickers: Sticker[]) {
  if (!snapshot.value) return;
  snapshot.value = {
    ...snapshot.value,
    stickers: nextStickers,
  };
}

async function cycleTheme() {
  const current = snapshot.value?.config.theme ?? 'system';
  const order: ThemeMode[] = ['system', 'light', 'dark'];
  const next = order[(order.indexOf(current) + 1) % order.length];
  applyThemeToDocument(next);
  try {
    const updated = await UpdateConfig(JSON.stringify({ theme: next }));
    handleConfigUpdated(updated);
    const labels: Record<ThemeMode, string> = {
      system: '跟随系统外观',
      light: '浅色主题',
      dark: '深色主题',
    };
    pushToast(`已切换为${labels[next]}`, 'success');
  } catch (err) {
    pushToast(`保存主题失败：${formatIpcError(err)}`, 'error');
  }
}

const themeIcon = computed<IconName>(() => {
  const theme = snapshot.value?.config.theme ?? 'system';
  if (theme === 'light') return 'sun';
  if (theme === 'dark') return 'moon';
  return 'monitor';
});

const themeLabel = computed(() => {
  const theme = snapshot.value?.config.theme ?? 'system';
  if (theme === 'light') return '浅色';
  if (theme === 'dark') return '深色';
  return '跟随系统';
});

const qqBadgeMeta = computed(() => {
  const state = snapshot.value?.qqStatus?.state ?? 'disconnected';
  if (state === 'connected') return { cls: 'badge-success', text: 'QQ 已连接' };
  if (state === 'connecting' || state === 'reconnecting') {
    return { cls: 'badge-warn', text: state === 'connecting' ? 'QQ 连接中' : 'QQ 重连中' };
  }
  if (state === 'error') return { cls: 'badge-danger', text: 'QQ 异常' };
  return { cls: '', text: 'QQ 未连接' };
});

const brainBadgeMeta = computed(() => {
  const brain = snapshot.value?.brainStatus;
  const cli = snapshot.value?.cliStatus;
  if (!cli?.installed) return { cls: 'badge-warn', text: 'CLI 未就绪' };
  if (brain?.thinking) return { cls: 'badge-accent', text: '星汐思考中' };
  if (brain?.running) return { cls: 'badge-success', text: brain.model || '大脑在线' };
  return { cls: 'badge-sky', text: snapshot.value?.config.agy.model || '待命' };
});

const unsubscribers: Array<() => void> = [];

onMounted(() => {
  void refreshSnapshot();

  if (typeof window.runtime?.Environment === 'function') {
    void window.runtime
      .Environment()
      .then((env) => {
        if (env?.platform) {
          isMacOS.value = env.platform.toLowerCase() === 'darwin';
        }
      })
      .catch(() => {});
  }

  clockTimer = window.setInterval(() => {
    clockNowMs.value = Date.now();
  }, 30_000);

  unsubscribers.push(
    subscribeWailsEvent<ConversationMessage[]>(WAILS_EVENTS.CHAT_UPDATED, (msgs) => {
      if (Array.isArray(msgs)) {
        handleMessagesUpdated(msgs);
      }
    }),
    subscribeWailsEvent<RedactedAppConfig>(WAILS_EVENTS.CONFIG_UPDATED, (cfg) => {
      if (cfg && cfg.qq) {
        handleConfigUpdated(cfg);
      }
    }),
    subscribeWailsEvent<CliStatus>(WAILS_EVENTS.CLI_STATUS, (cliStatus) => {
      if (!snapshot.value || !cliStatus) return;
      snapshot.value = {
        ...snapshot.value,
        cliStatus,
      };
    }),
    subscribeWailsEvent<BrainStatus>(WAILS_EVENTS.BRAIN_STATUS, (brainStatus) => {
      if (!snapshot.value || !brainStatus) return;
      snapshot.value = {
        ...snapshot.value,
        brainStatus,
      };
    }),
    subscribeWailsEvent<boolean | { thinking?: boolean }>(WAILS_EVENTS.BRAIN_THINKING, (payload) => {
      if (!snapshot.value) return;
      const thinking = typeof payload === 'boolean' ? payload : Boolean(payload?.thinking);
      snapshot.value = {
        ...snapshot.value,
        brainStatus: {
          ...snapshot.value.brainStatus,
          thinking,
        },
      };
    }),
    subscribeWailsEvent<ConnectionStatus>(WAILS_EVENTS.QQ_STATUS, (status) => {
      if (!snapshot.value || !status) return;
      snapshot.value = {
        ...snapshot.value,
        qqStatus: status,
      };
    }),
    subscribeWailsEvent<MoodSnapshot>(WAILS_EVENTS.PET_MOOD, (mood) => {
      if (mood && mood.vector) {
        handleMoodUpdated(mood);
      }
    }),
    subscribeWailsEvent<RoutineState>(WAILS_EVENTS.PET_ACTIVITY, (routine) => {
      if (!snapshot.value || !routine) return;
      snapshot.value = {
        ...snapshot.value,
        routine,
      };
    }),
    subscribeWailsEvent<DiagnosticLogEntry>(WAILS_EVENTS.APP_LOG, (entry) => {
      if (!snapshot.value || !entry) return;
      const logs = [entry, ...(snapshot.value.recentLogs ?? [])].slice(0, 80);
      snapshot.value = {
        ...snapshot.value,
        recentLogs: logs,
      };
    }),
    subscribeWailsEvent<DrawingState>(WAILS_EVENTS.PET_DRAWING, (state) => {
      if (state) {
        drawingState.value = state;
      }
    }),
  );
});

onBeforeUnmount(() => {
  if (clockTimer !== null) {
    window.clearInterval(clockTimer);
    clockTimer = null;
  }
  for (const tid of toastTimers.values()) {
    window.clearTimeout(tid);
  }
  toastTimers.clear();
  while (unsubscribers.length > 0) {
    const off = unsubscribers.pop();
    if (off) off();
  }
});
</script>

<template>
  <div class="app-frame">
    <!-- 顶部极简桌面标题栏（支持 Wails 窗口拖拽，按系统适配红绿灯留白） -->
    <header class="titlebar" :class="isMacOS ? 'titlebar-mac' : 'titlebar-compact'">
      <div class="titlebar-brand">
        <span class="brand-mark">
          <Icons name="spark" :size="15" />
        </span>
        <span class="brand-name">{{ snapshot?.config.preferences.petName || '星汐' }}</span>
        <span class="brand-sub">GeminiPet 控制台</span>
      </div>

      <div class="titlebar-actions">
        <button
          type="button"
          class="status-pill"
          :class="brainBadgeMeta.cls"
          title="前往设置 · 连接与模型"
          @click="openSettings('connection')"
        >
          <Icons name="brain" :size="13" />
          <span>{{ brainBadgeMeta.text }}</span>
        </button>

        <button
          type="button"
          class="status-pill"
          :class="qqBadgeMeta.cls"
          title="前往设置 · 连接与模型"
          @click="openSettings('connection')"
        >
          <Icons :name="snapshot?.qqStatus.state === 'connected' ? 'wifi' : 'wifi-off'" :size="13" />
          <span>{{ qqBadgeMeta.text }}</span>
        </button>

        <button
          type="button"
          class="btn-icon theme-btn"
          :title="`切换外观（当前：${themeLabel}）`"
          @click="cycleTheme"
        >
          <Icons :name="themeIcon" :size="15" />
        </button>
      </div>
    </header>

    <!-- 非 Wails 浏览器预览模式提示条 -->
    <div v-if="!wailsConnected && !previewBannerDismissed" class="preview-banner">
      <div class="preview-banner-text">
        <Icons name="alert" :size="14" />
        <span>当前处于浏览器预览模式，界面展示本地模拟数据；在 Wails 客户端运行将自动接入真实 Go 内核。</span>
      </div>
      <button
        type="button"
        class="btn-icon"
        aria-label="关闭预览提示"
        @click="previewBannerDismissed = true"
      >
        <Icons name="x" :size="14" />
      </button>
    </div>

    <div class="app-body">
      <!-- 左侧导航栏 -->
      <aside class="sidebar">
        <nav class="nav-list" aria-label="主功能导航">
          <button
            v-for="item in navItems"
            :key="item.id"
            type="button"
            class="nav-item"
            :class="{ active: activeTab === item.id }"
            @click="activeTab = item.id"
          >
            <Icons :name="item.icon" :size="17" />
            <span>{{ item.label }}</span>
          </button>
        </nav>

        <div class="sidebar-bottom">
          <div class="sidebar-settings-wrap">
            <button
              type="button"
              class="nav-item"
              :class="{ active: activeTab === 'settings' }"
              @click="openSettings(settingsSection)"
            >
              <Icons name="setup" :size="17" />
              <span>设置</span>
            </button>
          </div>

          <div v-if="snapshot" class="sidebar-footer">
          <div class="routine-card">
            <div class="routine-head">
              <Icons name="headphones" :size="14" />
              <span>{{ snapshot.routine?.label || '伴随模式' }}</span>
            </div>
            <p class="routine-desc">{{ snapshot.routine?.activity || '正在桌面上安静陪伴' }}</p>
            <div class="routine-meta">
              <span>心情：{{ snapshot.mood?.label || '平稳' }}</span>
              <span>{{ sidebarClockText }}</span>
            </div>
          </div>
        </div>
        </div>
      </aside>

      <!-- 右侧主体工作区 -->
      <main class="main-stage">
        <div v-if="loading && !snapshot" class="stage-state">
          <Icons name="refresh" :size="22" class="spin" />
          <span>正在唤醒星汐控制台...</span>
        </div>

        <div v-else-if="loadError && !snapshot" class="stage-state">
          <Icons name="alert" :size="24" />
          <p class="state-title">无法获取控制台快照</p>
          <p class="state-desc">{{ loadError }}</p>
          <button type="button" class="btn btn-primary" @click="refreshSnapshot">
            <Icons name="refresh" :size="14" />
            <span>重试加载</span>
          </button>
        </div>

        <template v-else-if="snapshot">
          <KeepAlive>
            <ChatView
              v-if="activeTab === 'chat'"
              :snapshot="snapshot"
              :drawing-state="drawingState"
              @update-messages="handleMessagesUpdated"
              @update-stickers="handleStickersUpdated"
              @update-mood="handleMoodUpdated"
              @notify="pushToast"
            />
            <StickersView
              v-else-if="activeTab === 'stickers'"
              :snapshot="snapshot"
              @update-stickers="handleStickersUpdated"
              @update-messages="handleMessagesUpdated"
              @open-chat="activeTab = 'chat'"
              @notify="pushToast"
            />
            <SettingsView
              v-else-if="activeTab === 'settings'"
              v-model:section="settingsSection"
              :snapshot="snapshot"
              :is-mac-os="isMacOS"
              @update-config="handleConfigUpdated"
              @refresh-snapshot="refreshSnapshot"
              @notify="pushToast"
            />
            <PersonaView
              v-else-if="activeTab === 'persona'"
              :snapshot="snapshot"
              @update-config="handleConfigUpdated"
              @update-mood="handleMoodUpdated"
              @refresh-snapshot="refreshSnapshot"
              @notify="pushToast"
            />
            <MemoryView
              v-else-if="activeTab === 'memory'"
              @notify="pushToast"
            />
            <AutonomyView
              v-else-if="activeTab === 'autonomy'"
              :snapshot="snapshot"
              @update-config="handleConfigUpdated"
              @notify="pushToast"
            />
          </KeepAlive>
        </template>
      </main>
    </div>

    <!-- 轻量全局 Toast 提示 -->
    <div class="toast-stack" aria-live="polite">
      <div
        v-for="item in toasts"
        :key="item.id"
        class="toast-item"
        :class="`toast-${item.kind}`"
      >
        <Icons
          :name="item.kind === 'error' ? 'alert' : item.kind === 'success' ? 'check' : 'spark'"
          :size="15"
        />
        <span>{{ item.text }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.app-frame {
  display: flex;
  flex-direction: column;
  height: 100vh;
  width: 100vw;
  background: var(--bg-canvas);
  overflow: hidden;
}

.titlebar {
  height: 46px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 16px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-sidebar);
  --wails-draggable: drag;
  user-select: none;
}

.titlebar-mac {
  padding-left: 84px;
}

.titlebar-compact {
  padding-left: 16px;
}

.titlebar-brand {
  display: flex;
  align-items: center;
  gap: 8px;
}

.brand-mark {
  width: 24px;
  height: 24px;
  border-radius: 7px;
  background: linear-gradient(135deg, var(--accent-primary), var(--accent-sky));
  color: #ffffff;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.brand-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.brand-sub {
  font-size: 12px;
  color: var(--text-muted);
}

.titlebar-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  --wails-draggable: no-drag;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 500;
  transition: border-color var(--transition-fast), background-color var(--transition-fast);
}

.status-pill:hover {
  border-color: var(--border-strong);
}

.status-pill.badge-success {
  background: var(--status-success-soft);
  color: var(--status-success);
  border-color: transparent;
}

.status-pill.badge-warn {
  background: var(--status-warn-soft);
  color: var(--status-warn);
  border-color: transparent;
}

.status-pill.badge-danger {
  background: var(--status-danger-soft);
  color: var(--status-danger);
  border-color: transparent;
}

.status-pill.badge-accent {
  background: var(--accent-soft);
  color: var(--accent-primary);
  border-color: transparent;
}

.status-pill.badge-sky {
  background: var(--accent-sky-soft);
  color: var(--accent-sky);
  border-color: transparent;
}

.theme-btn {
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}

.preview-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 16px;
  font-size: 12px;
  background: var(--accent-sky-soft);
  color: var(--text-primary);
  border-bottom: 1px solid var(--border-subtle);
}

.preview-banner-text {
  display: flex;
  align-items: center;
  gap: 8px;
}

.app-body {
  display: flex;
  flex: 1;
  min-height: 0;
}

.sidebar {
  width: 214px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  padding: 14px 12px;
  background: var(--bg-sidebar);
  border-right: 1px solid var(--border-subtle);
}

.nav-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.nav-item {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 9px 12px;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-secondary);
  font-size: 13.5px;
  font-weight: 500;
  text-align: left;
  transition: background-color var(--transition-fast), color var(--transition-fast);
}

.nav-item:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.nav-item.active {
  background: var(--bg-active);
  color: var(--accent-primary);
  font-weight: 600;
}

.sidebar-bottom {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.sidebar-settings-wrap {
  padding-top: 10px;
  border-top: 1px solid var(--border-subtle);
}

.sidebar-footer {
  padding-top: 2px;
}

.routine-card {
  padding: 12px;
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.routine-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--accent-primary);
}

.routine-desc {
  margin: 6px 0 8px;
  font-size: 12px;
  color: var(--text-secondary);
  line-height: 1.45;
}

.routine-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  color: var(--text-muted);
}

.main-stage {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.stage-state {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: var(--text-secondary);
}

.state-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--text-primary);
}

.state-desc {
  margin: 0;
  font-size: 13px;
  color: var(--text-muted);
}

.toast-stack {
  position: fixed;
  right: 20px;
  bottom: 20px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  z-index: 60;
  pointer-events: none;
}

.toast-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
  box-shadow: var(--shadow-md);
  font-size: 13px;
  color: var(--text-primary);
  pointer-events: auto;
}

.toast-success {
  border-color: rgba(16, 185, 129, 0.4);
}

.toast-error {
  border-color: rgba(239, 68, 68, 0.45);
  color: var(--status-danger);
}
</style>
