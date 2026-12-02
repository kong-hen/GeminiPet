<script setup lang="ts">
import { computed, onActivated, onMounted, reactive, ref, watch } from 'vue';
import Icons from '../components/Icons.vue';
import {
  AutonomyAddDiary,
  AutonomyGetLogs,
  AutonomyListDiaries,
  AutonomySendProactive,
  AutonomyTriggerTick,
  UpdateConfig,
  formatIpcError,
} from '../api/wails';
import type {
  AuditEntry,
  DashboardSnapshot,
  FrontendDiaryEntry,
  ProactiveQuotaStatus,
  RedactedAppConfig,
  RoutineState,
} from '../types/api';

const props = defineProps<{
  snapshot: DashboardSnapshot;
}>();

const emit = defineEmits<{
  (e: 'update-config', config: RedactedAppConfig): void;
  (e: 'notify', text: string, kind?: 'info' | 'success' | 'error'): void;
}>();

const form = reactive({
  proactiveEnabled: props.snapshot.config.autonomy.proactiveEnabled,
  quietEnabled: props.snapshot.config.autonomy.quietHours.enabled,
  quietStart: props.snapshot.config.autonomy.quietHours.start,
  quietEnd: props.snapshot.config.autonomy.quietHours.end,
  cooldownMinutes: props.snapshot.config.autonomy.cooldownMinutes,
  maxProactivePerDay: props.snapshot.config.autonomy.maxProactivePerDay,
});

const savingConfig = ref(false);
const ticking = ref(false);
const loadingLogs = ref(false);
const quota = ref<ProactiveQuotaStatus>(props.snapshot.quota);
const routine = ref<RoutineState>(props.snapshot.routine);
const diaryList = ref<FrontendDiaryEntry[]>([]);
const diaryTotal = ref(0);
const diaryPage = ref(1);
const diaryPageSize = ref(20);
const diaryTotalPages = ref(0);
const loadingDiaries = ref(false);
const expandedDays = ref<Set<string>>(new Set());
const diarySectionRef = ref<HTMLElement | null>(null);
let diaryRequestSeq = 0;

const auditList = ref<AuditEntry[]>([]);
const auditFilter = ref<'all' | 'allowed' | 'blocked'>('all');

// 主观日记撰写
const diaryText = ref('');
const diaryTagsText = ref('');
const savingDiary = ref(false);
const diaryTouched = ref(false);
const diaryInvalid = computed(() => diaryTouched.value && !diaryText.value.trim());

// 主动消息测试条
const proactiveOpen = ref(false);
const proactiveForm = reactive({
  scope: 'c2c',
  targetOpenId: props.snapshot.config.qq.ownerOpenId || '',
  text: '',
  bypassQuietHours: false,
});
const sendingProactive = ref(false);
let lastSyncedOwner = props.snapshot.config.qq.ownerOpenId || '';

watch(
  () => props.snapshot.routine,
  (next) => {
    if (next) routine.value = next;
  },
);

watch(
  () => props.snapshot.quota,
  (next) => {
    if (next) quota.value = next;
  },
);

watch(
  () => props.snapshot.config.autonomy,
  (next) => {
    if (!next) return;
    form.proactiveEnabled = next.proactiveEnabled;
    form.quietEnabled = next.quietHours?.enabled ?? form.quietEnabled;
    form.quietStart = next.quietHours?.start ?? form.quietStart;
    form.quietEnd = next.quietHours?.end ?? form.quietEnd;
    form.cooldownMinutes = next.cooldownMinutes;
    form.maxProactivePerDay = next.maxProactivePerDay;
  },
  { deep: true },
);

watch(
  () => props.snapshot.config.qq.ownerOpenId,
  (nextOwner) => {
    const val = nextOwner || '';
    if (val !== lastSyncedOwner) {
      if (!proactiveForm.targetOpenId || proactiveForm.targetOpenId === lastSyncedOwner) {
        proactiveForm.targetOpenId = val;
      }
      lastSyncedOwner = val;
    }
  },
);

const filteredAudit = computed(() => {
  if (auditFilter.value === 'allowed') return auditList.value.filter((a) => a.allowed);
  if (auditFilter.value === 'blocked') return auditList.value.filter((a) => !a.allowed);
  return auditList.value;
});

function formatCalendarKey(d: Date): string {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

function toDateKey(iso: string): string {
  if (!iso) return 'unknown';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return 'unknown';
  return formatCalendarKey(d);
}

const weekdayFormatter = new Intl.DateTimeFormat('zh-CN', { weekday: 'short' });

function formatDayLabel(dateKey: string): string {
  if (dateKey === 'unknown') return '未知日期';
  const now = new Date();
  const todayKey = formatCalendarKey(now);
  if (dateKey === todayKey) return `今天 · ${dateKey}`;
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (dateKey === formatCalendarKey(yesterday)) return `昨天 · ${dateKey}`;
  const [y, m, d] = dateKey.split('-').map(Number);
  const dateObj = new Date(y, (m || 1) - 1, d || 1);
  if (Number.isNaN(dateObj.getTime())) return dateKey;
  return `${dateKey} · ${weekdayFormatter.format(dateObj)}`;
}

function formatClock(iso: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString('zh-CN', {
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  });
}

const diaryGroups = computed(() => {
  const groups: Array<{ dateKey: string; label: string; entries: FrontendDiaryEntry[] }> = [];
  const map = new Map<string, { dateKey: string; label: string; entries: FrontendDiaryEntry[] }>();
  for (const entry of diaryList.value) {
    const dateKey = toDateKey(entry.timestamp);
    let group = map.get(dateKey);
    if (!group) {
      group = {
        dateKey,
        label: formatDayLabel(dateKey),
        entries: [],
      };
      map.set(dateKey, group);
      groups.push(group);
    }
    group.entries.push(entry);
  }
  return groups;
});

const allGroupsExpanded = computed(
  () => diaryGroups.value.length > 0 && diaryGroups.value.every((g) => expandedDays.value.has(g.dateKey)),
);

const paginationItems = computed<Array<number | 'ellipsis'>>(() => {
  const total = diaryTotalPages.value;
  const current = diaryPage.value;
  if (total <= 1) return [];
  if (total <= 7) {
    return Array.from({ length: total }, (_, idx) => idx + 1);
  }
  let start = Math.max(2, current - 1);
  let end = Math.min(total - 1, current + 1);
  if (current <= 3) end = Math.max(end, 4);
  if (current >= total - 2) start = Math.min(start, total - 3);

  const items: Array<number | 'ellipsis'> = [1];
  if (start > 2) items.push('ellipsis');
  for (let p = start; p <= end; p++) {
    items.push(p);
  }
  if (end < total - 1) items.push('ellipsis');
  items.push(total);
  return items;
});

function onDayToggle(dateKey: string, event: Event) {
  const target = event.target as HTMLDetailsElement | null;
  if (!target) return;
  const nextOpen = target.open;
  if (expandedDays.value.has(dateKey) === nextOpen) return;
  const next = new Set(expandedDays.value);
  if (nextOpen) {
    next.add(dateKey);
  } else {
    next.delete(dateKey);
  }
  expandedDays.value = next;
}

function toggleAllDays() {
  if (allGroupsExpanded.value) {
    expandedDays.value = new Set();
  } else {
    expandedDays.value = new Set(diaryGroups.value.map((g) => g.dateKey));
  }
}

async function loadDiaryPage(targetPage = diaryPage.value, options?: { scrollToTop?: boolean }) {
  const seq = ++diaryRequestSeq;
  loadingDiaries.value = true;
  try {
    const res = await AutonomyListDiaries(targetPage, diaryPageSize.value);
    if (seq !== diaryRequestSeq) return;
    diaryList.value = res.items ?? [];
    diaryTotal.value = res.total;
    diaryPage.value = res.page;
    diaryTotalPages.value = res.totalPages;
    const firstKey = diaryList.value.length > 0 ? toDateKey(diaryList.value[0].timestamp) : '';
    expandedDays.value = firstKey ? new Set([firstKey]) : new Set();

    if (options?.scrollToTop && diarySectionRef.value) {
      const rect = diarySectionRef.value.getBoundingClientRect();
      if (rect.top < 0) {
        const reduced =
          typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
        diarySectionRef.value.scrollIntoView({
          behavior: reduced ? 'auto' : 'smooth',
          block: 'nearest',
        });
      }
    }
  } catch (err) {
    if (seq !== diaryRequestSeq) return;
    emit('notify', `加载主观日记失败：${formatIpcError(err)}`, 'error');
  } finally {
    if (seq === diaryRequestSeq) {
      loadingDiaries.value = false;
    }
  }
}

function goToDiaryPage(page: number) {
  if (loadingDiaries.value || page < 1 || page > diaryTotalPages.value || page === diaryPage.value) {
    return;
  }
  void loadDiaryPage(page, { scrollToTop: true });
}

function handleDiaryPageSizeChange() {
  diaryPage.value = 1;
  void loadDiaryPage(1);
}

async function refreshAutonomyStatus() {
  loadingLogs.value = true;
  try {
    const payload = await AutonomyGetLogs(50);
    auditList.value = payload.audit ?? [];
    if (typeof payload.diaryTotal === 'number') {
      diaryTotal.value = payload.diaryTotal;
    }
    if (payload.quota) quota.value = payload.quota;
    if (payload.routine) routine.value = payload.routine;
  } catch (err) {
    emit('notify', `加载自主记录失败：${formatIpcError(err)}`, 'error');
  } finally {
    loadingLogs.value = false;
  }
}

async function refreshAll() {
  await Promise.all([refreshAutonomyStatus(), loadDiaryPage(diaryPage.value)]);
}

async function saveAutonomyConfig() {
  savingConfig.value = true;
  try {
    const updated = await UpdateConfig(
      JSON.stringify({
        autonomy: {
          proactiveEnabled: form.proactiveEnabled,
          cooldownMinutes: Number(form.cooldownMinutes),
          maxProactivePerDay: Number(form.maxProactivePerDay),
          quietHours: {
            enabled: form.quietEnabled,
            start: form.quietStart,
            end: form.quietEnd,
          },
        },
      }),
    );
    emit('update-config', updated);
    emit('notify', '自主节拍与安静时段配置已保存', 'success');
  } catch (err) {
    emit('notify', `保存配置失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingConfig.value = false;
  }
}

async function handleTriggerTick() {
  ticking.value = true;
  try {
    const res = await AutonomyTriggerTick();
    if (res.quota) quota.value = res.quota;
    if (res.routine) routine.value = res.routine;
    emit('notify', res.reason || `自主节拍已执行（${res.action}）`, 'success');
    await Promise.all([refreshAutonomyStatus(), loadDiaryPage(res.diary ? 1 : diaryPage.value)]);
  } catch (err) {
    emit('notify', `触发节拍失败：${formatIpcError(err)}`, 'error');
  } finally {
    ticking.value = false;
  }
}

async function handleAddDiary() {
  diaryTouched.value = true;
  if (!diaryText.value.trim() || savingDiary.value) return;
  savingDiary.value = true;
  try {
    const tags = diaryTagsText.value
      .split(/[,，\s]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    await AutonomyAddDiary(diaryText.value.trim(), tags);
    diaryText.value = '';
    diaryTagsText.value = '';
    diaryTouched.value = false;
    emit('notify', '已记录一条新日记', 'success');
    await loadDiaryPage(1);
  } catch (err) {
    emit('notify', `写日记失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingDiary.value = false;
  }
}

function handleDiaryKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
    e.preventDefault();
    void handleAddDiary();
  }
}

async function handleSendProactive() {
  if (sendingProactive.value) return;
  if (!proactiveForm.targetOpenId.trim() || !proactiveForm.text.trim()) {
    emit('notify', '请填写目标 OpenID 与消息文本', 'error');
    return;
  }
  sendingProactive.value = true;
  try {
    const decision = await AutonomySendProactive(
      proactiveForm.scope,
      proactiveForm.targetOpenId.trim(),
      proactiveForm.text.trim(),
      proactiveForm.bypassQuietHours,
    );
    if (decision.quota) quota.value = decision.quota;
    if (decision.allowed) {
      emit(
        'notify',
        decision.usedPassiveWindow ? '已复用被动窗口发出消息（不扣月度主动额度）' : '主动消息已发送',
        'success',
      );
      proactiveForm.text = '';
    } else {
      emit('notify', `出站门闸已拦截：${decision.reason}`, 'error');
    }
    await refreshAutonomyStatus();
  } catch (err) {
    emit('notify', `发送失败：${formatIpcError(err)}`, 'error');
  } finally {
    sendingProactive.value = false;
  }
}

function formatTime(iso: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  });
}

onMounted(() => {
  void refreshAll();
});

onActivated(() => {
  void refreshAll();
});
</script>

<template>
  <div class="autonomy-view">
    <div class="autonomy-inner">
      <!-- 配额、冷却与节拍控制 -->
      <section class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="autonomy" :size="17" />
            <span>自主节拍与出站配额</span>
          </h2>
          <div class="header-actions">
            <button type="button" class="btn btn-secondary btn-sm" @click="proactiveOpen = !proactiveOpen">
              <Icons name="send" :size="13" />
              <span>{{ proactiveOpen ? '收起主动发信' : '手动发信验证' }}</span>
            </button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="ticking" @click="handleTriggerTick">
              <Icons name="spark" :size="13" :class="{ spin: ticking }" />
              <span>触发自主节拍</span>
            </button>
          </div>
        </div>

        <div class="quota-grid">
          <div class="quota-card">
            <span class="quota-label">本月 QQ C2C 主动配额</span>
            <strong class="quota-val">
              {{ quota.monthlyC2cUsed }} / {{ quota.monthlyC2cLimit || 4 }}
            </strong>
            <span class="quota-sub">
              {{ quota.passiveWindowActive ? '当前存在 55 分钟被动窗口（可免额复用）' : '遵循每月 4 次自然月限制' }}
            </span>
          </div>

          <div class="quota-card">
            <span class="quota-label">今日主动次数与冷却</span>
            <strong class="quota-val">{{ quota.dailyUsed }} / {{ quota.dailyLimit || 4 }}</strong>
            <span class="quota-sub">
              {{
                quota.cooldownRemainingMinutes > 0
                  ? `冷却剩余 ${quota.cooldownRemainingMinutes} 分钟`
                  : '冷却已就绪'
              }}
            </span>
          </div>

          <div class="quota-card">
            <div class="routine-card-top">
              <span class="quota-label">
                当前作息（{{ snapshot.config.autonomy.timezone || 'Asia/Shanghai' }}）
              </span>
              <span v-if="routine.dateStr || routine.weekday" class="routine-date-pill">
                {{ [routine.dateStr, routine.weekday].filter(Boolean).join(' · ') }}
              </span>
            </div>
            <strong class="quota-val">{{ routine.label || '伴随中' }}</strong>
            <span class="quota-sub">{{ routine.activity }}</span>
            <span v-if="routine.dailyVibe" class="routine-vibe">
              <Icons name="spark" :size="12" />
              <span>{{ routine.dailyVibe }}</span>
            </span>
          </div>
        </div>

        <!-- 主动开关与安静时段设置 -->
        <div class="switch-row">
          <div>
            <div class="switch-title">允许自主作息巡检与陪伴日记（proactiveEnabled）</div>
            <div class="switch-sub">开启后按作息时段自动巡检并记录内心日记（同时段同日不重复）；向 QQ 主动发信均受每日/月度配额门闸管控</div>
          </div>
          <button
            type="button"
            role="switch"
            class="switch-control"
            :aria-checked="form.proactiveEnabled"
            @click="form.proactiveEnabled = !form.proactiveEnabled"
          >
            <span class="switch-thumb" />
          </button>
        </div>

        <div class="switch-row">
          <div>
            <div class="switch-title">
              夜间安静时段免打扰
              <span v-if="quota.inQuietHours" class="badge badge-warn">当前处于安静时段</span>
            </div>
            <div class="switch-sub">在设定的起止时间内阻止自动主动外发</div>
          </div>
          <button
            type="button"
            role="switch"
            class="switch-control"
            :aria-checked="form.quietEnabled"
            @click="form.quietEnabled = !form.quietEnabled"
          >
            <span class="switch-thumb" />
          </button>
        </div>

        <div class="form-grid-4">
          <div>
            <label class="field-label" for="quiet-start">安静开始</label>
            <input id="quiet-start" v-model="form.quietStart" type="time" class="field-input" />
          </div>
          <div>
            <label class="field-label" for="quiet-end">安静结束</label>
            <input id="quiet-end" v-model="form.quietEnd" type="time" class="field-input" />
          </div>
          <div>
            <label class="field-label" for="auto-cooldown">冷却间隔（分钟）</label>
            <input
              id="auto-cooldown"
              v-model.number="form.cooldownMinutes"
              type="number"
              min="5"
              class="field-input"
            />
          </div>
          <div>
            <label class="field-label" for="auto-daily">每日上限</label>
            <input
              id="auto-daily"
              v-model.number="form.maxProactivePerDay"
              type="number"
              min="1"
              max="20"
              class="field-input"
            />
          </div>
        </div>

        <div v-if="proactiveOpen" class="proactive-box">
          <div class="proactive-row">
            <select v-model="proactiveForm.scope" class="field-select scope-select" aria-label="范围">
              <option value="c2c">QQ 私聊 (c2c)</option>
              <option value="group">QQ 群聊 (group)</option>
            </select>
            <input
              v-model="proactiveForm.targetOpenId"
              type="text"
              class="field-input target-input"
              placeholder="目标 OpenID"
            />
            <label class="bypass-check">
              <input v-model="proactiveForm.bypassQuietHours" type="checkbox" />
              <span>旁路安静时段</span>
            </label>
          </div>
          <div class="proactive-row">
            <input
              v-model="proactiveForm.text"
              type="text"
              class="field-input"
              placeholder="输入要测试主动发送的文本..."
            />
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="sendingProactive"
              @click="handleSendProactive"
            >
              <Icons v-if="sendingProactive" name="refresh" :size="13" class="spin" />
              <span>发送验证</span>
            </button>
          </div>
        </div>

        <div class="card-footer">
          <button type="button" class="btn btn-primary" :disabled="savingConfig" @click="saveAutonomyConfig">
            <Icons v-if="savingConfig" name="refresh" :size="14" class="spin" />
            <span>保存自主规则</span>
          </button>
        </div>
      </section>

      <!-- 主观日记撰写与时间线（按日期折叠 + 页码分页） -->
      <section ref="diarySectionRef" class="panel-card" aria-labelledby="diary-section-heading">
        <div class="section-header">
          <h2 id="diary-section-heading" class="section-title">
            <Icons name="book" :size="17" />
            <span>星汐的主观日记（{{ diaryTotal }}）</span>
          </h2>
          <div v-if="diaryTotal > 0" class="header-actions">
            <button
              v-if="diaryGroups.length > 1"
              type="button"
              class="btn btn-ghost btn-sm"
              :aria-expanded="allGroupsExpanded"
              @click="toggleAllDays"
            >
              <span>{{ allGroupsExpanded ? '全部收起' : '全部展开' }}</span>
            </button>
            <select
              v-if="diaryTotal > 10"
              v-model.number="diaryPageSize"
              class="field-select field-select-sm page-size-select"
              aria-label="每页日记条数"
              :disabled="loadingDiaries"
              @change="handleDiaryPageSizeChange"
            >
              <option :value="10">10 条/页</option>
              <option :value="20">20 条/页</option>
              <option :value="50">50 条/页</option>
            </select>
          </div>
        </div>

        <div class="diary-composer">
          <textarea
            v-model="diaryText"
            rows="2"
            class="field-textarea"
            placeholder="代星汐写一段生活随笔或此刻心情（Ctrl/Cmd + Enter 提交）..."
            required
            :aria-invalid="diaryInvalid"
            @blur="diaryTouched = true"
            @keydown="handleDiaryKeydown"
          />
          <p v-if="diaryInvalid" class="field-error">日记内容不能为空</p>
          <div class="diary-composer-bar">
            <input
              v-model="diaryTagsText"
              type="text"
              class="field-input diary-tags-input"
              placeholder="标签（可选，逗号分隔，如：深夜, 耳机）"
            />
            <button type="button" class="btn btn-primary btn-sm" :disabled="savingDiary" @click="handleAddDiary">
              <Icons v-if="savingDiary" name="refresh" :size="13" class="spin" />
              <span>记入日记</span>
            </button>
          </div>
        </div>

        <div v-if="loadingDiaries && diaryList.length === 0" class="empty-box">正在加载主观日记...</div>
        <div v-else-if="diaryList.length === 0" class="empty-box">暂无主观日记</div>
        <div v-else class="diary-groups" :class="{ 'is-loading': loadingDiaries }">
          <details
            v-for="group in diaryGroups"
            :key="group.dateKey"
            class="diary-day-group"
            :open="expandedDays.has(group.dateKey)"
            @toggle="onDayToggle(group.dateKey, $event)"
          >
            <summary class="diary-day-summary">
              <Icons name="chevron-down" :size="14" class="day-chevron" />
              <span class="day-title">{{ group.label }}</span>
              <span class="day-count">{{ group.entries.length }} 条</span>
            </summary>
            <div class="diary-day-body">
              <article v-for="entry in group.entries" :key="entry.id" class="diary-item">
                <div class="diary-head">
                  <span class="diary-time mono" :title="formatTime(entry.timestamp)">
                    {{ formatClock(entry.timestamp) }}
                  </span>
                  <span v-if="entry.moodLabel" class="badge badge-accent">{{ entry.moodLabel }}</span>
                  <span v-for="tag in entry.tags" :key="tag" class="kw-chip">{{ tag }}</span>
                </div>
                <p class="diary-content">{{ entry.content }}</p>
              </article>
            </div>
          </details>
        </div>

        <nav v-if="diaryTotalPages > 1" class="diary-pagination" aria-label="主观日记分页">
          <span class="pagination-summary">
            第 {{ diaryPage }} / {{ diaryTotalPages }} 页 · 共 {{ diaryTotal }} 条
          </span>
          <div class="pagination-controls">
            <button
              type="button"
              class="page-btn page-nav-btn"
              :disabled="loadingDiaries || diaryPage <= 1"
              aria-label="上一页"
              @click="goToDiaryPage(diaryPage - 1)"
            >
              <Icons name="chevron-left" :size="14" />
              <span>上一页</span>
            </button>

            <template v-for="(item, idx) in paginationItems" :key="`${item}-${idx}`">
              <span v-if="item === 'ellipsis'" class="page-ellipsis" aria-hidden="true">…</span>
              <button
                v-else
                type="button"
                class="page-btn"
                :class="{ active: item === diaryPage }"
                :aria-current="item === diaryPage ? 'page' : undefined"
                :disabled="loadingDiaries"
                @click="goToDiaryPage(item)"
              >
                {{ item }}
              </button>
            </template>

            <button
              type="button"
              class="page-btn page-nav-btn"
              :disabled="loadingDiaries || diaryPage >= diaryTotalPages"
              aria-label="下一页"
              @click="goToDiaryPage(diaryPage + 1)"
            >
              <span>下一页</span>
              <Icons name="chevron-right" :size="14" />
            </button>
          </div>
        </nav>
      </section>

      <!-- 机械审计日志筛选列表 -->
      <section class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="shield" :size="17" />
            <span>出站门闸与机械审计日志</span>
          </h2>
          <div class="header-actions">
            <div class="status-pills">
              <button
                type="button"
                class="pill-btn"
                :class="{ active: auditFilter === 'all' }"
                @click="auditFilter = 'all'"
              >
                全部
              </button>
              <button
                type="button"
                class="pill-btn"
                :class="{ active: auditFilter === 'allowed' }"
                @click="auditFilter = 'allowed'"
              >
                放行
              </button>
              <button
                type="button"
                class="pill-btn"
                :class="{ active: auditFilter === 'blocked' }"
                @click="auditFilter = 'blocked'"
              >
                拦截
              </button>
            </div>
            <button type="button" class="btn btn-ghost btn-sm" :disabled="loadingLogs" @click="refreshAll">
              <Icons name="refresh" :size="13" :class="{ spin: loadingLogs }" />
            </button>
          </div>
        </div>

        <div v-if="filteredAudit.length === 0" class="empty-box">当前筛选下暂无审计记录</div>
        <div v-else class="audit-list">
          <div v-for="item in filteredAudit" :key="item.id" class="audit-row">
            <span class="audit-time mono">{{ formatTime(item.timestamp) }}</span>
            <span class="badge" :class="item.allowed ? 'badge-success' : 'badge-danger'">
              {{ item.allowed ? '放行' : '拦截' }}
            </span>
            <span class="audit-kind mono">{{ item.kind }}</span>
            <span class="audit-detail">{{ item.detail }}</span>
            <span v-if="item.reason" class="audit-reason">（{{ item.reason }}）</span>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.autonomy-view {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 20px 24px 32px;
}

.autonomy-inner {
  max-width: 960px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.quota-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 14px;
}

.quota-card {
  padding: 12px 14px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.quota-label {
  font-size: 12px;
  color: var(--text-muted);
}

.quota-val {
  font-size: 18px;
  font-weight: 600;
  color: var(--text-primary);
}

.quota-sub {
  font-size: 11.5px;
  color: var(--text-secondary);
}

.routine-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  flex-wrap: wrap;
}

.routine-date-pill {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--text-secondary);
}

.routine-vibe {
  margin-top: 2px;
  display: inline-flex;
  align-items: flex-start;
  gap: 5px;
  font-size: 11.5px;
  color: var(--accent-primary);
  line-height: 1.4;
}

.switch-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
  font-weight: 500;
}

.switch-sub {
  font-size: 12px;
  color: var(--text-muted);
}

.form-grid-4 {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin-top: 10px;
}

.proactive-box {
  margin-top: 14px;
  padding: 12px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.proactive-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.scope-select {
  width: 140px;
  flex-shrink: 0;
}

.target-input {
  flex: 1;
}

.bypass-check {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  color: var(--text-secondary);
  white-space: nowrap;
}

.card-footer {
  margin-top: 14px;
  display: flex;
  justify-content: flex-end;
}

.diary-composer {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 14px;
}

.diary-composer-bar {
  display: flex;
  align-items: center;
  gap: 10px;
}

.diary-tags-input {
  flex: 1;
}

.page-size-select {
  width: auto;
  min-width: 92px;
}

.diary-groups {
  display: flex;
  flex-direction: column;
  gap: 10px;
  transition: opacity var(--transition-fast);
}

.diary-groups.is-loading {
  opacity: 0.6;
  pointer-events: none;
}

.diary-day-group {
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
  overflow: hidden;
}

.diary-day-summary {
  list-style: none;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  cursor: pointer;
  user-select: none;
  transition: background-color var(--transition-fast);
}

.diary-day-summary::-webkit-details-marker {
  display: none;
}

.diary-day-summary:hover {
  background: var(--bg-hover);
}

.day-chevron {
  flex-shrink: 0;
  color: var(--text-muted);
  transform: rotate(0deg);
}

.diary-day-group:not([open]) > .diary-day-summary .day-chevron {
  transform: rotate(-90deg);
}

.day-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
}

.day-count {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--text-muted);
  padding: 1px 8px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
}

.diary-day-group::details-content {
  interpolate-size: allow-keywords;
  overflow: clip;
  contain: layout;
}

.diary-day-group:not([open])::details-content {
  block-size: 0;
}

@media (prefers-reduced-motion: no-preference) {
  .day-chevron {
    transition: transform 0.2s ease;
  }

  .diary-day-group::details-content {
    transition: block-size, content-visibility, display;
    transition-duration: 0.24s;
    transition-timing-function: ease-in-out;
    transition-behavior: allow-discrete;
  }
}

.diary-day-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 4px 12px 12px;
  border-top: 1px solid var(--border-subtle);
}

.diary-item {
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.diary-pagination {
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}

.pagination-summary {
  font-size: 12px;
  color: var(--text-muted);
}

.pagination-controls {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}

.page-btn {
  min-width: 30px;
  height: 30px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-elevated);
  color: var(--text-secondary);
  font-size: 12.5px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  transition: background-color var(--transition-fast), border-color var(--transition-fast), color var(--transition-fast);
}

.page-btn:hover:not(:disabled) {
  background: var(--bg-hover);
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.page-btn.active {
  background: var(--accent-soft);
  border-color: var(--accent-primary);
  color: var(--accent-primary);
  font-weight: 600;
}

.page-nav-btn {
  padding: 0 10px;
}

.page-ellipsis {
  padding: 0 4px;
  font-size: 12px;
  color: var(--text-muted);
}

.diary-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 6px;
}

.diary-time {
  font-size: 12px;
  color: var(--text-muted);
}

.kw-chip {
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--text-secondary);
  font-size: 11px;
}

.diary-content {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.55;
  white-space: pre-wrap;
}

.status-pills {
  display: inline-flex;
  padding: 3px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.pill-btn {
  border: none;
  background: transparent;
  padding: 4px 10px;
  border-radius: 6px;
  font-size: 12px;
  color: var(--text-secondary);
}

.pill-btn.active {
  background: var(--bg-surface);
  color: var(--accent-primary);
  font-weight: 600;
}

.audit-list {
  display: flex;
  flex-direction: column;
  gap: 7px;
  max-height: 280px;
  overflow-y: auto;
}

.audit-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
  font-size: 12.5px;
}

.audit-time {
  color: var(--text-muted);
}

.audit-kind {
  color: var(--accent-sky);
  font-size: 12px;
}

.audit-reason {
  color: var(--text-muted);
}

.mono {
  font-family: var(--font-mono);
}

.empty-box {
  padding: 24px;
  text-align: center;
  color: var(--text-muted);
  font-size: 13px;
}

@media (max-width: 780px) {
  .quota-grid,
  .form-grid-4 {
    grid-template-columns: 1fr;
  }

  .diary-pagination {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
