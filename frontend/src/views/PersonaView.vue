<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import Icons from '../components/Icons.vue';
import {
  ListPersonas,
  LoadPersonaDetail,
  SavePersonaCard,
  ShiftMood,
  UpdateConfig,
  formatIpcError,
} from '../api/wails';
import type {
  DashboardSnapshot,
  MoodSnapshot,
  MoodVector,
  PersonaCard,
  PersonaSummary,
  RedactedAppConfig,
} from '../types/api';

const props = defineProps<{
  snapshot: DashboardSnapshot;
}>();

const emit = defineEmits<{
  (e: 'update-config', config: RedactedAppConfig): void;
  (e: 'update-mood', mood: MoodSnapshot): void;
  (e: 'refresh-snapshot'): void;
  (e: 'notify', text: string, kind?: 'info' | 'success' | 'error'): void;
}>();

const prefForm = reactive({
  petName: props.snapshot.config.preferences.petName,
  ownerCall: props.snapshot.config.preferences.ownerCall,
  extraHobbies: [...props.snapshot.config.preferences.extraHobbies],
  extraDislikes: [...props.snapshot.config.preferences.extraDislikes],
});
const newHobby = ref('');
const newDislike = ref('');
const savingPrefs = ref(false);
const petNameTouched = ref(false);

const petNameInvalid = computed(() => petNameTouched.value && !prefForm.petName.trim());

// 六维心情
const mood = ref<MoodSnapshot>(props.snapshot.mood);
const shiftingMood = ref(false);

const moodDimensions: Array<{ key: keyof MoodVector; label: string; desc: string }> = [
  { key: 'energy', label: '精力 Energy', desc: '影响回复活力与长短' },
  { key: 'warmth', label: '温柔 Warmth', desc: '体贴与关怀倾向' },
  { key: 'playfulness', label: '顽皮 Playfulness', desc: '碎碎念与幽默感' },
  { key: 'focus', label: '专注 Focus', desc: '陪学陪干活的认真度' },
  { key: 'fatigue', label: '疲惫 Fatigue', desc: '高值时会更想趴着休息' },
  { key: 'closeness', label: '亲密 Closeness', desc: '熟稔程度与护短表现' },
];

// 人格卡列表与编辑器
const personas = ref<PersonaSummary[]>([]);
const selectedPersonaId = ref(props.snapshot.config.persona || 'xingxi');
const activeCard = ref<PersonaCard | null>(null);
const markdownDraft = ref('');
const loadingCard = ref(false);
const savingCard = ref(false);

const cardDirty = computed(
  () => activeCard.value !== null && markdownDraft.value !== activeCard.value.rawMarkdown,
);

watch(
  () => props.snapshot.mood,
  (next) => {
    mood.value = next;
  },
  { deep: true },
);

function addTag(list: string[], value: string, clearFn: () => void) {
  const trimmed = value.trim();
  if (!trimmed) return;
  if (!list.includes(trimmed)) {
    list.push(trimmed);
  }
  clearFn();
}

function handleTagKeydown(e: KeyboardEvent, list: string[], getVal: () => string, clearFn: () => void) {
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === 'Enter') {
    e.preventDefault();
    addTag(list, getVal(), clearFn);
  }
}

async function savePreferences() {
  petNameTouched.value = true;
  if (!prefForm.petName.trim()) {
    emit('notify', '角色昵称不能为空', 'error');
    return;
  }
  savingPrefs.value = true;
  try {
    const updated = await UpdateConfig(
      JSON.stringify({
        preferences: {
          petName: prefForm.petName.trim(),
          ownerCall: prefForm.ownerCall.trim(),
          extraHobbies: prefForm.extraHobbies,
          extraDislikes: prefForm.extraDislikes,
        },
      }),
    );
    emit('update-config', updated);
    emit('notify', '称呼与偏好设置已保存', 'success');
  } catch (err) {
    emit('notify', `保存偏好失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingPrefs.value = false;
  }
}

async function adjustMood(dim: keyof MoodVector, delta: number) {
  if (shiftingMood.value) return;
  shiftingMood.value = true;
  try {
    const next = await ShiftMood(JSON.stringify({ [dim]: delta }));
    mood.value = next;
    emit('update-mood', next);
  } catch (err) {
    emit('notify', `调整心情失败：${formatIpcError(err)}`, 'error');
  } finally {
    shiftingMood.value = false;
  }
}

async function loadPersonaListAndDetail() {
  loadingCard.value = true;
  try {
    personas.value = await ListPersonas();
    const targetId = selectedPersonaId.value || personas.value[0]?.id || 'xingxi';
    selectedPersonaId.value = targetId;
    const detail = await LoadPersonaDetail(targetId);
    activeCard.value = detail;
    markdownDraft.value = detail.rawMarkdown;
  } catch (err) {
    emit('notify', `加载人格卡失败：${formatIpcError(err)}`, 'error');
  } finally {
    loadingCard.value = false;
  }
}

async function handleSwitchPersona() {
  loadingCard.value = true;
  try {
    const detail = await LoadPersonaDetail(selectedPersonaId.value);
    activeCard.value = detail;
    markdownDraft.value = detail.rawMarkdown;
    if (selectedPersonaId.value !== props.snapshot.config.persona) {
      const updated = await UpdateConfig(JSON.stringify({ persona: selectedPersonaId.value }));
      emit('update-config', updated);
      emit('notify', `已切换当前激活人格为「${detail.name || selectedPersonaId.value}」`, 'success');
    }
  } catch (err) {
    emit('notify', `切换人格卡失败：${formatIpcError(err)}`, 'error');
  } finally {
    loadingCard.value = false;
  }
}

async function handleSavePersonaCard() {
  if (!selectedPersonaId.value || savingCard.value) return;
  savingCard.value = true;
  try {
    const saved = await SavePersonaCard(selectedPersonaId.value, markdownDraft.value);
    activeCard.value = saved;
    markdownDraft.value = saved.rawMarkdown;
    emit('notify', '人格卡 Markdown 已保存', 'success');
    emit('refresh-snapshot');
  } catch (err) {
    emit('notify', `保存人格卡失败：${formatIpcError(err)}`, 'error');
  } finally {
    savingCard.value = false;
  }
}

function resetMarkdownDraft() {
  if (activeCard.value) {
    markdownDraft.value = activeCard.value.rawMarkdown;
  }
}

onMounted(() => {
  void loadPersonaListAndDetail();
});
</script>

<template>
  <div class="persona-view">
    <div class="persona-inner">
      <!-- 称呼与个性偏好 -->
      <section class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="persona" :size="17" />
            <span>称呼与个性偏好</span>
          </h2>
          <button type="button" class="btn btn-primary btn-sm" :disabled="savingPrefs" @click="savePreferences">
            <Icons v-if="savingPrefs" name="refresh" :size="13" class="spin" />
            <span>保存偏好</span>
          </button>
        </div>

        <div class="form-grid-2">
          <div>
            <label class="field-label" for="pet-name">角色昵称（petName）</label>
            <input
              id="pet-name"
              v-model="prefForm.petName"
              type="text"
              class="field-input"
              required
              :aria-invalid="petNameInvalid"
              @blur="petNameTouched = true"
            />
            <p v-if="petNameInvalid" class="field-error">角色昵称不能为空</p>
          </div>
          <div>
            <label class="field-label" for="owner-call">对主人的专属称呼（ownerCall）</label>
            <input
              id="owner-call"
              v-model="prefForm.ownerCall"
              type="text"
              class="field-input"
              placeholder="例如：阿砚、老板、或留空使用默认称呼"
            />
          </div>
        </div>

        <div class="form-grid-2">
          <div>
            <label class="field-label">附加爱好（extraHobbies）</label>
            <div class="tag-input-row">
              <input
                v-model="newHobby"
                type="text"
                class="field-input"
                placeholder="输入爱好后回车"
                @keydown="handleTagKeydown($event, prefForm.extraHobbies, () => newHobby, () => (newHobby = ''))"
              />
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                @click="addTag(prefForm.extraHobbies, newHobby, () => (newHobby = ''))"
              >
                <Icons name="plus" :size="13" />
              </button>
            </div>
            <div v-if="prefForm.extraHobbies.length" class="chip-list">
              <span v-for="(item, idx) in prefForm.extraHobbies" :key="item" class="chip">
                <span>{{ item }}</span>
                <button type="button" class="chip-del" @click="prefForm.extraHobbies.splice(idx, 1)">
                  <Icons name="x" :size="11" />
                </button>
              </span>
            </div>
          </div>

          <div>
            <label class="field-label">附加讨厌事物（extraDislikes）</label>
            <div class="tag-input-row">
              <input
                v-model="newDislike"
                type="text"
                class="field-input"
                placeholder="输入讨厌事物后回车"
                @keydown="handleTagKeydown($event, prefForm.extraDislikes, () => newDislike, () => (newDislike = ''))"
              />
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                @click="addTag(prefForm.extraDislikes, newDislike, () => (newDislike = ''))"
              >
                <Icons name="plus" :size="13" />
              </button>
            </div>
            <div v-if="prefForm.extraDislikes.length" class="chip-list">
              <span v-for="(item, idx) in prefForm.extraDislikes" :key="item" class="chip">
                <span>{{ item }}</span>
                <button type="button" class="chip-del" @click="prefForm.extraDislikes.splice(idx, 1)">
                  <Icons name="x" :size="11" />
                </button>
              </span>
            </div>
          </div>
        </div>
      </section>

      <!-- 六维心情实时调节 -->
      <section class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="heart" :size="17" />
            <span>六维心情实时调节</span>
          </h2>
          <div class="mood-badges">
            <span class="badge badge-accent">{{ mood.label || '平稳' }}</span>
            <span class="badge">主导：{{ mood.dominant || 'warmth' }}</span>
          </div>
        </div>

        <div class="mood-grid">
          <div v-for="dim in moodDimensions" :key="dim.key" class="mood-row">
            <div class="mood-meta">
              <span class="mood-name">{{ dim.label }}</span>
              <span class="mood-desc">{{ dim.desc }}</span>
            </div>
            <div class="mood-bar-wrap">
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                :disabled="shiftingMood"
                @click="adjustMood(dim.key, -0.1)"
              >
                -0.1
              </button>
              <div class="mood-track">
                <div
                  class="mood-fill"
                  :class="{ fatigue: dim.key === 'fatigue' }"
                  :style="{ width: `${Math.round((mood.vector?.[dim.key] ?? 0) * 100)}%` }"
                />
              </div>
              <span class="mood-pct">{{ Math.round((mood.vector?.[dim.key] ?? 0) * 100) }}%</span>
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                :disabled="shiftingMood"
                @click="adjustMood(dim.key, 0.1)"
              >
                +0.1
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- 人格卡切换与 Markdown 编辑 -->
      <section class="panel-card">
        <div class="section-header">
          <h2 class="section-title">
            <Icons name="book" :size="17" />
            <span>人格卡设定（Markdown）</span>
            <span v-if="cardDirty" class="badge badge-warn">未保存</span>
          </h2>
          <div class="card-actions">
            <select
              v-model="selectedPersonaId"
              class="field-select field-select-sm persona-select"
              aria-label="选择人格卡"
              @change="handleSwitchPersona"
            >
              <option v-for="p in personas" :key="p.id" :value="p.id">
                {{ p.name }} ({{ p.id }})
              </option>
            </select>
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="!cardDirty || savingCard"
              @click="resetMarkdownDraft"
            >
              还原
            </button>
            <button
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="loadingCard || savingCard || !cardDirty"
              @click="handleSavePersonaCard"
            >
              <Icons v-if="savingCard" name="refresh" :size="13" class="spin" />
              <span>保存人格卡</span>
            </button>
          </div>
        </div>

        <div v-if="activeCard" class="persona-summary-tags">
          <span v-for="tag in activeCard.tags" :key="tag" class="badge badge-sky">{{ tag }}</span>
          <span v-if="activeCard.favoriteFood" class="badge">最爱：{{ activeCard.favoriteFood }}</span>
        </div>

        <textarea
          v-model="markdownDraft"
          rows="14"
          class="field-textarea markdown-editor"
          :disabled="loadingCard"
          placeholder="在此编辑 YAML frontmatter 与人格正文..."
        />
      </section>
    </div>
  </div>
</template>

<style scoped>
.persona-view {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 20px 24px 32px;
}

.persona-inner {
  max-width: 920px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.form-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 12px;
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
  padding: 3px 9px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  font-size: 12px;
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

.mood-badges {
  display: flex;
  gap: 8px;
}

.mood-grid {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.mood-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 8px 12px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.mood-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 180px;
}

.mood-name {
  font-size: 13px;
  font-weight: 600;
}

.mood-desc {
  font-size: 11.5px;
  color: var(--text-muted);
}

.mood-bar-wrap {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 10px;
  max-width: 420px;
}

.mood-track {
  flex: 1;
  height: 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  overflow: hidden;
}

.mood-fill {
  height: 100%;
  border-radius: var(--radius-pill);
  background: var(--accent-primary);
  transition: width 220ms ease;
}

.mood-fill.fatigue {
  background: var(--status-warn);
}

.mood-pct {
  width: 38px;
  text-align: right;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--text-secondary);
}

.card-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.persona-select {
  width: 170px;
}

.persona-summary-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 10px;
}

.markdown-editor {
  font-family: var(--font-mono);
  font-size: 12.5px;
  line-height: 1.6;
  resize: vertical;
}

@media (max-width: 780px) {
  .form-grid-2 {
    grid-template-columns: 1fr;
  }

  .mood-row {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
