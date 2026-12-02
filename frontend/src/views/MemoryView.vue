<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onMounted, reactive, ref } from 'vue';
import Icons from '../components/Icons.vue';
import {
  MemoryAdjustProfileAffinity,
  MemoryConsolidateNow,
  MemoryForget,
  MemoryListByPerson,
  MemoryListProfiles,
  MemoryRemember,
  MemoryRestore,
  MemoryUpdateProfile,
  formatIpcError,
  subscribeWailsEvent,
} from '../api/wails';
import {
  WAILS_EVENTS,
  type MemoryFact,
  type MemoryKind,
  type PersonProfile,
  type RedactedAppConfig,
} from '../types/api';

const emit = defineEmits<{
  (e: 'notify', text: string, kind?: 'info' | 'success' | 'error'): void;
}>();

const statusFilter = ref<'active' | 'obsolete' | 'forgotten' | 'all'>('active');
const personFilter = ref<string>('');
const memoryLimit = ref(40);
const loadingMore = ref(false);
const searchQuery = ref('');
const loading = ref(false);
const consolidating = ref(false);
const adjustingPersonId = ref<string | null>(null);
const facts = ref<MemoryFact[]>([]);
const profiles = ref<PersonProfile[]>([]);

// 人物档案行内编辑状态
const editingPersonId = ref<string | null>(null);
const savingProfile = ref(false);
const editProfileForm = reactive({
  displayName: '',
  nickname: '',
  traitsText: '',
  notes: '',
});

// 新增记忆表单
const addFormOpen = ref(false);
const savingNew = ref(false);
const contentTouched = ref(false);
const newFact = reactive<{
  personId: string;
  kind: MemoryKind;
  content: string;
  keywordsText: string;
  importance: number;
}>({
  personId: '',
  kind: 'fact',
  content: '',
  keywordsText: '',
  importance: 0.75,
});

const contentInvalid = computed(() => contentTouched.value && !newFact.content.trim());

const statusTabs: Array<{ value: 'active' | 'obsolete' | 'forgotten' | 'all'; label: string }> = [
  { value: 'active', label: '有效' },
  { value: 'obsolete', label: '已过时' },
  { value: 'forgotten', label: '已遗忘' },
  { value: 'all', label: '全部' },
];

const kindLabels: Record<string, string> = {
  preference: '喜好',
  fact: '事实',
  event: '事件',
  relation: '关系',
  boundary: '边界',
};

const statusLabels: Record<string, { text: string; cls: string }> = {
  active: { text: '有效', cls: 'badge-success' },
  obsolete: { text: '已过时', cls: 'badge-warn' },
  forgotten: { text: '已遗忘', cls: '' },
};

const canLoadMore = computed(() => facts.value.length >= memoryLimit.value);
let memReqSeq = 0;

async function fetchMemories(resetLimit = true, silent = false) {
  const seq = ++memReqSeq;
  if (resetLimit) {
    memoryLimit.value = 40;
    if (!silent) loading.value = true;
  } else {
    if (!silent) loadingMore.value = true;
  }
  try {
    const apiStatus = statusFilter.value === 'all' ? '' : statusFilter.value;
    const list = await MemoryListByPerson(
      apiStatus,
      personFilter.value,
      searchQuery.value.trim(),
      memoryLimit.value,
    );
    if (seq !== memReqSeq) return;
    facts.value = list;
  } catch (err) {
    if (seq === memReqSeq) {
      emit('notify', `读取记忆列表失败：${formatIpcError(err)}`, 'error');
    }
  } finally {
    if (seq === memReqSeq) {
      loading.value = false;
      loadingMore.value = false;
    }
  }
}

function handleLoadMore() {
  memoryLimit.value += 40;
  void fetchMemories(false);
}

async function fetchProfiles() {
  try {
    profiles.value = await MemoryListProfiles();
  } catch (err) {
    emit('notify', `读取人物档案失败：${formatIpcError(err)}`, 'error');
  }
}

function handleSearchKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === 'Enter') {
    e.preventDefault();
    void fetchMemories();
  }
}

async function handleRemember() {
  contentTouched.value = true;
  if (!newFact.content.trim() || savingNew.value) return;
  savingNew.value = true;
  try {
    const keywords = newFact.keywordsText
      .split(/[,，\s]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    await MemoryRemember(
      JSON.stringify({
        personId: newFact.personId,
        kind: newFact.kind,
        content: newFact.content.trim(),
        keywords,
        importance: Number(newFact.importance),
      }),
    );
    newFact.content = '';
    newFact.keywordsText = '';
    contentTouched.value = false;
    addFormOpen.value = false;
    emit('notify', '已写入新记忆条目', 'success');
    await fetchMemories();
  } catch (err) {
    emit('notify', `记住失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingNew.value = false;
  }
}

function resolvePersonLabel(personId?: string): string {
  if (!personId) return '通用';
  if (personId === 'owner') return '主人';
  const found = profiles.value.find((p) => p.personId === personId);
  return found?.displayName || personId.replace(/^qq:/, '');
}

function attitudeBadgeClass(score: number): string {
  if (score <= -5) return 'badge-dislike';
  if (score > 15) return 'badge-like';
  return '';
}

function affinityFillStyle(score: number): Record<string, string> {
  const clamped = Math.max(-100, Math.min(100, score));
  const halfPercent = Math.abs(clamped) / 2;
  if (clamped >= 0) {
    return {
      left: '50%',
      width: `${halfPercent}%`,
    };
  }
  return {
    left: `${50 - halfPercent}%`,
    width: `${halfPercent}%`,
  };
}

async function handleAdjustAffinity(profile: PersonProfile, delta: number) {
  if (adjustingPersonId.value) return;
  adjustingPersonId.value = profile.personId;
  try {
    const updated = await MemoryAdjustProfileAffinity(
      profile.personId,
      delta,
      delta > 0 ? '面板手动增进好感' : '面板手动降低好感',
    );
    profiles.value = profiles.value.map((p) => (p.personId === updated.personId ? updated : p));
    emit('notify', `已调整「${updated.displayName}」态度：${updated.attitudeLabel} (${updated.affinity})`, 'info');
  } catch (err) {
    emit('notify', `调节好感失败：${formatIpcError(err)}`, 'error');
  } finally {
    adjustingPersonId.value = null;
  }
}

function startEditProfile(profile: PersonProfile) {
  editingPersonId.value = profile.personId;
  editProfileForm.displayName = profile.displayName || '';
  editProfileForm.nickname = profile.nickname || '';
  editProfileForm.traitsText = (profile.traits ?? []).join('，');
  editProfileForm.notes = profile.notes || '';
}

function cancelEditProfile() {
  editingPersonId.value = null;
}

async function saveEditProfile(profile: PersonProfile) {
  if (savingProfile.value) return;
  savingProfile.value = true;
  try {
    const traits = editProfileForm.traitsText
      .split(/[,，、\s]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    const updated = await MemoryUpdateProfile(
      profile.personId,
      editProfileForm.displayName.trim() || profile.displayName,
      editProfileForm.nickname.trim(),
      editProfileForm.notes.trim(),
      traits,
    );
    profiles.value = profiles.value.map((p) => (p.personId === updated.personId ? updated : p));
    editingPersonId.value = null;
    emit('notify', `已更新「${updated.displayName || updated.personId}」的人物档案`, 'success');
  } catch (err) {
    emit('notify', `保存档案失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingProfile.value = false;
  }
}

async function handleForget(id: string) {
  try {
    await MemoryForget(id);
    emit('notify', '已标记为遗忘（支持随时恢复）', 'info');
    await fetchMemories(false, true);
  } catch (err) {
    emit('notify', `操作失败：${formatIpcError(err)}`, 'error');
  }
}

async function handleRestore(id: string) {
  try {
    await MemoryRestore(id);
    emit('notify', '已恢复该条记忆', 'success');
    await fetchMemories(false, true);
  } catch (err) {
    emit('notify', `恢复失败：${formatIpcError(err)}`, 'error');
  }
}

async function handleConsolidateNow() {
  consolidating.value = true;
  try {
    const res = await MemoryConsolidateNow();
    emit('notify', res.summary || `已整理归档 ${res.consolidatedCount} 条记忆`, 'success');
    await Promise.all([fetchMemories(), fetchProfiles()]);
  } catch (err) {
    emit('notify', `整理归档失败：${formatIpcError(err)}`, 'error');
  } finally {
    consolidating.value = false;
  }
}

let offProfiles: (() => void) | null = null;
let offConfig: (() => void) | null = null;
let lastOwnerOpenID: string | null = null;

onMounted(() => {
  void Promise.all([fetchMemories(), fetchProfiles()]);
  offProfiles = subscribeWailsEvent<PersonProfile[]>(WAILS_EVENTS.PROFILES_UPDATED, (next) => {
    if (Array.isArray(next)) {
      profiles.value = next;
    }
  });
  offConfig = subscribeWailsEvent<RedactedAppConfig>(WAILS_EVENTS.CONFIG_UPDATED, (cfg) => {
    const nextOwner = cfg?.qq?.ownerOpenId ?? '';
    if (lastOwnerOpenID !== null && nextOwner === lastOwnerOpenID) {
      return;
    }
    lastOwnerOpenID = nextOwner;
    void Promise.all([fetchProfiles(), fetchMemories(false, true)]);
  });
});

onActivated(() => {
  void Promise.all([fetchMemories(false, true), fetchProfiles()]);
});

onBeforeUnmount(() => {
  if (offProfiles) {
    offProfiles();
    offProfiles = null;
  }
  if (offConfig) {
    offConfig();
    offConfig = null;
  }
});
</script>

<template>
  <div class="memory-view">
    <div class="memory-inner">
      <!-- 检索与操作栏 -->
      <section class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="memory" :size="17" />
            <span>长期记忆检索与管理</span>
          </h2>
          <div class="header-actions">
            <button type="button" class="btn btn-secondary btn-sm" @click="addFormOpen = !addFormOpen">
              <Icons :name="addFormOpen ? 'x' : 'plus'" :size="13" />
              <span>{{ addFormOpen ? '取消新增' : '手动记住' }}</span>
            </button>
            <button
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="consolidating"
              @click="handleConsolidateNow"
            >
              <Icons name="spark" :size="13" :class="{ spin: consolidating }" />
              <span>整理归档记忆</span>
            </button>
          </div>
        </div>

        <!-- 手动记住表单 -->
        <div v-if="addFormOpen" class="add-memory-box">
          <div class="form-grid-4">
            <div>
              <label class="field-label" for="mem-person">归属人物</label>
              <select id="mem-person" v-model="newFact.personId" class="field-select">
                <option value="">通用共享</option>
                <option v-for="prof in profiles" :key="prof.personId" :value="prof.personId">
                  {{ prof.displayName || prof.personId }} ({{ prof.relationship || prof.personId }})
                </option>
              </select>
            </div>
            <div>
              <label class="field-label" for="mem-kind">分类</label>
              <select id="mem-kind" v-model="newFact.kind" class="field-select">
                <option value="fact">事实 (fact)</option>
                <option value="preference">喜好 (preference)</option>
                <option value="event">事件 (event)</option>
                <option value="relation">关系 (relation)</option>
                <option value="boundary">边界 (boundary)</option>
              </select>
            </div>
            <div>
              <label class="field-label" for="mem-keywords">关键词（逗号或空格分隔）</label>
              <input
                id="mem-keywords"
                v-model="newFact.keywordsText"
                type="text"
                class="field-input"
                placeholder="例如：咖啡, 美式, 作息"
              />
            </div>
            <div>
              <label class="field-label" for="mem-importance">
                重要度 ({{ Number(newFact.importance).toFixed(2) }})
              </label>
              <input
                id="mem-importance"
                v-model.number="newFact.importance"
                type="range"
                min="0.1"
                max="1"
                step="0.05"
                class="range-input"
              />
            </div>
          </div>

          <div class="add-content-row">
            <div class="add-content-field">
              <label class="field-label" for="mem-content">记忆内容</label>
              <input
                id="mem-content"
                v-model="newFact.content"
                type="text"
                class="field-input"
                placeholder="例如：主人最近晚上喜欢喝热乌龙茶，不喝冰美式了"
                required
                :aria-invalid="contentInvalid"
                @blur="contentTouched = true"
              />
              <p v-if="contentInvalid" class="field-error">请填写需要记住的事实内容</p>
            </div>
            <button type="button" class="btn btn-primary" :disabled="savingNew" @click="handleRemember">
              <Icons v-if="savingNew" name="refresh" :size="14" class="spin" />
              <span>写入记忆</span>
            </button>
          </div>
        </div>

        <!-- 搜索、人物与状态筛选 -->
        <div class="filter-bar">
          <div class="search-wrap">
            <Icons name="search" :size="15" class="search-icon" />
            <input
              v-model="searchQuery"
              type="text"
              class="field-input search-input"
              placeholder="按关键词或内容搜索记忆，回车查询..."
              @keydown="handleSearchKeydown"
            />
            <button type="button" class="btn btn-secondary btn-sm" @click="fetchMemories(true)">搜索</button>
          </div>

          <select
            v-model="personFilter"
            class="field-select person-filter-select"
            aria-label="按人物筛选记忆"
            @change="fetchMemories(true)"
          >
            <option value="">全部人物</option>
            <option value="__global__">通用记忆</option>
            <option v-for="prof in profiles" :key="prof.personId" :value="prof.personId">
              {{ prof.displayName || prof.personId }} ({{ prof.relationship || prof.personId }})
            </option>
          </select>

          <div class="status-pills" role="tablist" aria-label="记忆状态筛选">
            <button
              v-for="tab in statusTabs"
              :key="tab.value"
              type="button"
              role="tab"
              class="pill-btn"
              :class="{ active: statusFilter === tab.value }"
              :aria-selected="statusFilter === tab.value"
              @click="
                statusFilter = tab.value;
                fetchMemories(true);
              "
            >
              {{ tab.label }}
            </button>
          </div>
        </div>

        <!-- 记忆列表 -->
        <div v-if="loading" class="empty-box">
          <Icons name="refresh" :size="18" class="spin" />
          <span>正在检索记忆库...</span>
        </div>

        <div v-else-if="facts.length === 0" class="empty-box">
          <Icons name="memory" :size="20" />
          <span>当前筛选条件下暂无记忆条目</span>
        </div>

        <div v-else class="fact-list">
          <article v-for="fact in facts" :key="fact.id" class="fact-card">
            <div class="fact-main">
              <div class="fact-badges">
                <span v-if="fact.personId" class="badge">{{ resolvePersonLabel(fact.personId) }}</span>
                <span class="badge badge-accent">{{ kindLabels[fact.kind] || fact.kind }}</span>
                <span class="badge" :class="statusLabels[fact.status]?.cls">
                  {{ statusLabels[fact.status]?.text || fact.status }}
                </span>
                <span class="fact-meta-num">重要度 {{ fact.importance.toFixed(2) }}</span>
                <span class="fact-meta-num">召回 {{ fact.recallCount }} 次</span>
                <span class="fact-meta-num">稳定性 {{ fact.stabilityDays.toFixed(0) }} 天</span>
              </div>

              <p class="fact-content">{{ fact.content }}</p>

              <div v-if="fact.keywords?.length || fact.supersededBy" class="fact-tags">
                <span v-for="kw in fact.keywords" :key="kw" class="kw-chip">{{ kw }}</span>
                <span v-if="fact.supersededBy" class="superseded-note">
                  已被新记忆替代：{{ fact.supersededBy }}
                </span>
              </div>
            </div>

            <div class="fact-actions">
              <button
                v-if="fact.status !== 'forgotten'"
                type="button"
                class="btn btn-ghost btn-sm"
                title="软遗忘此条记忆"
                @click="handleForget(fact.id)"
              >
                <Icons name="trash" :size="14" />
                <span>遗忘</span>
              </button>
              <button
                v-else
                type="button"
                class="btn btn-secondary btn-sm"
                title="恢复此条记忆"
                @click="handleRestore(fact.id)"
              >
                <Icons name="undo" :size="14" />
                <span>恢复</span>
              </button>
            </div>
          </article>

          <div v-if="canLoadMore" class="load-more-row">
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="loadingMore"
              @click="handleLoadMore"
            >
              <Icons v-if="loadingMore" name="refresh" :size="13" class="spin" />
              <span>{{ loadingMore ? '正在加载...' : '加载更多记忆' }}</span>
            </button>
          </div>
        </div>
      </section>

      <!-- 人物关系档案 -->
      <section class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="persona" :size="17" />
            <span>人物关系档案（{{ profiles.length }}）</span>
          </h2>
          <button type="button" class="btn btn-ghost btn-sm" @click="fetchProfiles">
            <Icons name="refresh" :size="13" />
            <span>刷新</span>
          </button>
        </div>

        <div v-if="profiles.length === 0" class="empty-box">
          <span>暂无记录的人物关系档案</span>
        </div>

        <div v-else class="profile-grid">
          <article v-for="profile in profiles" :key="profile.personId" class="profile-card">
            <div class="profile-head">
              <div>
                <div class="profile-name">
                  {{ profile.displayName || profile.personId }}
                  <span v-if="profile.nickname" class="profile-nick">（{{ profile.nickname }}）</span>
                </div>
                <div class="profile-role">
                  {{ profile.relationship || profile.role || '联系人' }} · {{ profile.personId }}
                </div>
              </div>
              <div class="profile-head-right">
                <span class="badge">{{ profile.messageCount }} 条互动</span>
                <button
                  type="button"
                  class="btn btn-ghost btn-xs"
                  :title="editingPersonId === profile.personId ? '取消编辑' : '编辑人物档案'"
                  @click="
                    editingPersonId === profile.personId
                      ? cancelEditProfile()
                      : startEditProfile(profile)
                  "
                >
                  <Icons :name="editingPersonId === profile.personId ? 'x' : 'edit'" :size="12" />
                  <span>{{ editingPersonId === profile.personId ? '取消' : '编辑' }}</span>
                </button>
              </div>
            </div>

            <!-- 行内编辑人物档案 -->
            <div v-if="editingPersonId === profile.personId" class="profile-edit-box">
              <div class="profile-edit-grid">
                <div>
                  <label class="field-label" :for="`edit-name-${profile.personId}`">名称</label>
                  <input
                    :id="`edit-name-${profile.personId}`"
                    v-model="editProfileForm.displayName"
                    type="text"
                    class="field-input"
                    placeholder="显示名称"
                  />
                </div>
                <div>
                  <label class="field-label" :for="`edit-nick-${profile.personId}`">昵称 / 称呼</label>
                  <input
                    :id="`edit-nick-${profile.personId}`"
                    v-model="editProfileForm.nickname"
                    type="text"
                    class="field-input"
                    placeholder="专属称呼"
                  />
                </div>
              </div>
              <div>
                <label class="field-label" :for="`edit-traits-${profile.personId}`">印象标签（逗号或空格分隔）</label>
                <input
                  :id="`edit-traits-${profile.personId}`"
                  v-model="editProfileForm.traitsText"
                  type="text"
                  class="field-input"
                  placeholder="例如：温柔, 细心, 夜猫子"
                />
              </div>
              <div>
                <label class="field-label" :for="`edit-notes-${profile.personId}`">备注</label>
                <textarea
                  :id="`edit-notes-${profile.personId}`"
                  v-model="editProfileForm.notes"
                  rows="2"
                  class="field-textarea"
                  placeholder="补充对这个人的印象或注意事项"
                />
              </div>
              <div class="profile-edit-actions">
                <button type="button" class="btn btn-ghost btn-xs" @click="cancelEditProfile">取消</button>
                <button
                  type="button"
                  class="btn btn-primary btn-xs"
                  :disabled="savingProfile"
                  @click="saveEditProfile(profile)"
                >
                  <Icons v-if="savingProfile" name="refresh" :size="12" class="spin" />
                  <span>{{ savingProfile ? '保存中...' : '保存档案' }}</span>
                </button>
              </div>
            </div>

            <!-- 个人独立好恶情绪条（-100 讨厌 <-> 0 中立 <-> +100 喜欢） -->
            <div class="affinity-box">
              <div class="affinity-head">
                <span class="badge" :class="attitudeBadgeClass(profile.affinity ?? 0)">
                  {{ profile.attitudeLabel || '平淡礼貌' }}
                </span>
                <span class="affinity-score">
                  好感 {{ (profile.affinity ?? 0) > 0 ? '+' : '' }}{{ Number(profile.affinity ?? 0).toFixed(0) }}
                </span>
              </div>

              <div class="affinity-track" :title="`讨厌(-100) 到 喜欢(+100)：${profile.affinity ?? 0}`">
                <span class="affinity-zero" />
                <div
                  class="affinity-fill"
                  :class="(profile.affinity ?? 0) < 0 ? 'fill-dislike' : 'fill-like'"
                  :style="affinityFillStyle(profile.affinity ?? 0)"
                />
              </div>

              <div class="affinity-meta">
                <span class="affinity-reason">
                  {{ profile.affinityReason || '随日常互动自然变化' }}
                </span>
                <div class="affinity-btns">
                  <button
                    type="button"
                    class="btn btn-ghost btn-xs"
                    :disabled="adjustingPersonId === profile.personId"
                    title="降低好感度 (-10)"
                    @click="handleAdjustAffinity(profile, -10)"
                  >
                    -10 讨厌
                  </button>
                  <button
                    type="button"
                    class="btn btn-ghost btn-xs"
                    :disabled="adjustingPersonId === profile.personId"
                    title="增进好感度 (+10)"
                    @click="handleAdjustAffinity(profile, 10)"
                  >
                    +10 喜欢
                  </button>
                </div>
              </div>
            </div>

            <div v-if="profile.traits?.length" class="profile-row">
              <span class="row-label">印象</span>
              <div class="row-chips">
                <span v-for="t in profile.traits" :key="t" class="kw-chip">{{ t }}</span>
              </div>
            </div>

            <div v-if="profile.preferences?.length" class="profile-row">
              <span class="row-label">偏好</span>
              <div class="row-chips">
                <span v-for="p in profile.preferences" :key="p" class="kw-chip">{{ p }}</span>
              </div>
            </div>

            <p v-if="profile.notes" class="profile-notes">{{ profile.notes }}</p>
          </article>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.memory-view {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 20px 24px 32px;
}

.memory-inner {
  max-width: 960px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.header-actions {
  display: flex;
  gap: 8px;
}

.add-memory-box {
  padding: 14px;
  margin-bottom: 14px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.form-grid-4 {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

.range-input {
  width: 100%;
  margin-top: 8px;
  accent-color: var(--accent-primary);
}

.add-content-row {
  display: flex;
  align-items: flex-end;
  gap: 10px;
}

.add-content-field {
  flex: 1;
}

.filter-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 14px;
}

.search-wrap {
  position: relative;
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
  min-width: 240px;
}

.search-icon {
  position: absolute;
  left: 11px;
  color: var(--text-muted);
  pointer-events: none;
}

.search-input {
  padding-left: 34px;
}

.person-filter-select {
  width: auto;
  min-width: 150px;
  max-width: 220px;
}

.load-more-row {
  display: flex;
  justify-content: center;
  padding-top: 6px;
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
  padding: 5px 11px;
  border-radius: 6px;
  font-size: 12.5px;
  color: var(--text-secondary);
}

.pill-btn.active {
  background: var(--bg-surface);
  color: var(--accent-primary);
  font-weight: 600;
  box-shadow: var(--shadow-sm);
}

.empty-box {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 32px 16px;
  color: var(--text-muted);
  font-size: 13px;
}

.fact-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.fact-card {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  padding: 13px 15px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.fact-main {
  flex: 1;
  min-width: 0;
}

.fact-badges {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 6px;
}

.fact-meta-num {
  font-size: 11.5px;
  color: var(--text-muted);
}

.fact-content {
  margin: 0;
  font-size: 13.5px;
  color: var(--text-primary);
  line-height: 1.5;
}

.fact-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}

.kw-chip {
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--text-secondary);
  font-size: 11.5px;
}

.superseded-note {
  font-size: 11.5px;
  color: var(--status-warn);
}

.profile-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(270px, 1fr));
  gap: 12px;
}

.profile-card {
  padding: 14px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.profile-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.profile-head-right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.profile-edit-box {
  padding: 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.profile-edit-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.profile-edit-actions {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
}

.profile-name {
  font-size: 14px;
  font-weight: 600;
}

.profile-nick {
  font-weight: 400;
  font-size: 12.5px;
  color: var(--text-secondary);
}

.profile-role {
  font-size: 12px;
  color: var(--text-muted);
}

.profile-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.row-label {
  font-size: 11.5px;
  color: var(--text-muted);
  flex-shrink: 0;
}

.row-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.profile-notes {
  margin: 0;
  font-size: 12px;
  color: var(--text-secondary);
}

.affinity-box {
  padding: 9px 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.affinity-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.affinity-score {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-secondary);
}

.badge-like {
  background: var(--accent-soft);
  color: var(--accent-primary);
}

.badge-dislike {
  background: var(--status-danger-soft);
  color: var(--status-danger);
}

.affinity-track {
  position: relative;
  height: 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  overflow: hidden;
}

.affinity-zero {
  position: absolute;
  left: 50%;
  top: 0;
  bottom: 0;
  width: 1px;
  background: var(--border-strong);
  z-index: 2;
}

.affinity-fill {
  position: absolute;
  top: 0;
  bottom: 0;
  border-radius: var(--radius-pill);
  transition: left 0.2s ease, width 0.2s ease;
}

.fill-like {
  background: var(--accent-primary);
}

.fill-dislike {
  background: var(--status-danger);
}

.affinity-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.affinity-reason {
  font-size: 11.5px;
  color: var(--text-muted);
  flex: 1;
  min-width: 100px;
}

.affinity-btns {
  display: inline-flex;
  gap: 4px;
}

.btn-xs {
  padding: 2px 7px;
  font-size: 11px;
}

@media (max-width: 820px) {
  .form-grid-4 {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
