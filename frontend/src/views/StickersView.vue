<script setup lang="ts">
import { computed, ref } from 'vue';
import Icons from '../components/Icons.vue';
import {
  AddSticker,
  DeleteSticker,
  GenerateImageNow,
  ListStickers,
  SaveMediaAsSticker,
  SendSticker,
  formatIpcError,
} from '../api/wails';
import type { ConversationMessage, DashboardSnapshot, Sticker } from '../types/api';

const props = defineProps<{
  snapshot: DashboardSnapshot;
}>();

const emit = defineEmits<{
  (e: 'update-stickers', stickers: Sticker[]): void;
  (e: 'update-messages', messages: ConversationMessage[]): void;
  (e: 'open-chat'): void;
  (e: 'notify', text: string, kind?: 'info' | 'success' | 'error'): void;
}>();

const searchQuery = ref('');
const uploadPanelOpen = ref(false);
const drawPanelOpen = ref(false);

// 上传自定义表情包表单状态
const uploadName = ref('');
const uploadTags = ref('');
const uploadDataUrl = ref('');
const uploadFileName = ref('');
const uploadTouched = ref(false);
const uploading = ref(false);
const fileInputRef = ref<HTMLInputElement | null>(null);

// AI 现画新表情包状态
const drawPrompt = ref('');
const drawStickerName = ref('');
const drawTouched = ref(false);
const drawing = ref(false);

const busyId = ref<string | null>(null);

const uploadNameInvalid = computed(() => uploadTouched.value && !uploadName.value.trim());
const drawPromptInvalid = computed(() => drawTouched.value && !drawPrompt.value.trim());
const drawEngineHint = computed(() => {
  const img = props.snapshot.config.imageGen;
  if (img?.enabled && /^https?:\/\/\S+/i.test((img.baseUrl || '').trim()) && (img.model || '').trim()) {
    return `当前使用外置 OpenAI 生图（${img.model}），完成后会自动存入图库。`;
  }
  return '当前使用 agy-cli 现画（约耗时 1 分钟），完成后会自动存入图库。';
});

const filteredStickers = computed(() => {
  const list = props.snapshot.stickers ?? [];
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return list;
  return list.filter(
    (s) =>
      s.name.toLowerCase().includes(q) ||
      s.id.toLowerCase().includes(q) ||
      (s.tags ?? []).some((t) => t.toLowerCase().includes(q)),
  );
});

async function syncStickerList() {
  const fresh = await ListStickers();
  emit('update-stickers', fresh);
}

function handlePickFile() {
  fileInputRef.value?.click();
}

function handleFileChange(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file) return;
  const isImage = file.type
    ? /^image\/(png|jpeg|jpg|gif|webp)$/i.test(file.type)
    : /\.(png|jpe?g|gif|webp)$/i.test(file.name || '');
  if (!isImage) {
    emit('notify', '仅支持 PNG、JPG、GIF 或 WebP 格式的表情包图片', 'error');
    return;
  }
  if (file.size > 10 * 1024 * 1024) {
    emit('notify', '所选图片超过 10MB，请换一张小一点的表情包', 'error');
    return;
  }
  const reader = new FileReader();
  reader.onload = () => {
    uploadDataUrl.value = typeof reader.result === 'string' ? reader.result : '';
    uploadFileName.value = file.name;
    if (!uploadName.value.trim()) {
      uploadName.value = file.name.replace(/\.[^.]+$/, '');
    }
  };
  reader.onerror = () => {
    emit('notify', '读取所选图片失败，请重试', 'error');
  };
  reader.readAsDataURL(file);
}

async function handleSubmitUpload() {
  uploadTouched.value = true;
  if (!uploadName.value.trim() || !uploadDataUrl.value || uploading.value) {
    if (!uploadDataUrl.value) {
      emit('notify', '请先选择一张图片文件', 'error');
    }
    return;
  }
  uploading.value = true;
  try {
    const tags = uploadTags.value
      .split(/[,，、\s]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    const created = await AddSticker(
      uploadName.value.trim(),
      tags,
      uploadDataUrl.value,
      uploadFileName.value || 'sticker.png',
    );
    await syncStickerList();
    uploadName.value = '';
    uploadTags.value = '';
    uploadDataUrl.value = '';
    uploadFileName.value = '';
    uploadTouched.value = false;
    uploadPanelOpen.value = false;
    emit('notify', `已添加表情包「${created.name}」`, 'success');
  } catch (err) {
    emit('notify', `添加表情包失败：${formatIpcError(err)}`, 'error');
  } finally {
    uploading.value = false;
  }
}

async function handleDrawSticker() {
  drawTouched.value = true;
  if (!drawPrompt.value.trim() || drawing.value) return;
  drawing.value = true;
  try {
    const res = await GenerateImageNow(
      `Q版可爱星汐二次元聊天表情包贴纸，纯白干净描边背景，${drawPrompt.value.trim()}`,
      false,
    );
    if (res.error) {
      emit('notify', `现画失败：${res.error}`, 'error');
      return;
    }
    if (Array.isArray(res.messages)) {
      emit('update-messages', res.messages);
    }
    if (res.attachment?.url) {
      const stkName = drawStickerName.value.trim() || drawPrompt.value.trim().slice(0, 14);
      const saved = await SaveMediaAsSticker(res.attachment.url, stkName, ['AI现画']);
      await syncStickerList();
      emit('notify', `AI 现画已收藏为表情包「${saved.name}」`, 'success');
      drawPrompt.value = '';
      drawStickerName.value = '';
      drawTouched.value = false;
      drawPanelOpen.value = false;
    }
  } catch (err) {
    emit('notify', `AI 现画表情包失败：${formatIpcError(err)}`, 'error');
  } finally {
    drawing.value = false;
  }
}

function handleInputKeydown(e: KeyboardEvent, action: () => void) {
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === 'Enter') {
    e.preventDefault();
    action();
  }
}

async function handleSendSticker(st: Sticker, sendToQQ: boolean) {
  if (busyId.value) return;
  busyId.value = st.id;
  try {
    const res = await SendSticker(st.id, sendToQQ);
    if (Array.isArray(res.messages) && res.messages.length > 0) {
      emit('update-messages', res.messages);
    }
    if (res.error) {
      emit('notify', `发送表情包异常：${res.error}`, 'error');
      return;
    }
    if (sendToQQ) {
      emit('notify', `已把表情包「${st.name}」发到主人 QQ`, 'success');
    } else {
      emit('notify', `已把表情包「${st.name}」发到对话空间`, 'success');
      emit('open-chat');
    }
  } catch (err) {
    emit('notify', `发送表情包失败：${formatIpcError(err)}`, 'error');
  } finally {
    busyId.value = null;
  }
}

async function handleDelete(st: Sticker) {
  if (busyId.value) return;
  busyId.value = st.id;
  try {
    await DeleteSticker(st.id);
    await syncStickerList();
    emit('notify', `已移除表情包「${st.name}」`, 'info');
  } catch (err) {
    emit('notify', `删除失败：${formatIpcError(err)}`, 'error');
  } finally {
    busyId.value = null;
  }
}
</script>

<template>
  <section class="stickers-view">
    <header class="view-header">
      <div>
        <h2 class="view-title">表情包图库</h2>
        <p class="view-sub">星汐在聊天与 QQ 回复时会自动挑合适的心情贴纸，也可直接发送或上传自定义图片。</p>
      </div>

      <div class="header-actions">
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          @click="
            uploadPanelOpen = !uploadPanelOpen;
            if (uploadPanelOpen) drawPanelOpen = false;
          "
        >
          <Icons name="upload" :size="14" />
          <span>上传表情包</span>
        </button>

        <button
          type="button"
          class="btn btn-primary btn-sm"
          @click="
            drawPanelOpen = !drawPanelOpen;
            if (drawPanelOpen) uploadPanelOpen = false;
          "
        >
          <Icons name="palette" :size="14" />
          <span>AI 现画贴纸</span>
        </button>
      </div>
    </header>

    <!-- 上传面板 -->
    <div v-if="uploadPanelOpen" class="panel-card">
      <div class="panel-head">
        <span class="panel-title">导入本地表情包（PNG / JPG / GIF / WebP）</span>
        <button type="button" class="btn-icon" aria-label="关闭上传面板" @click="uploadPanelOpen = false">
          <Icons name="x" :size="14" />
        </button>
      </div>

      <div class="panel-grid">
        <div class="upload-drop" @click="handlePickFile">
          <img v-if="uploadDataUrl" :src="uploadDataUrl" alt="待上传表情包预览" class="upload-preview" />
          <div v-else class="upload-placeholder">
            <Icons name="image" :size="24" />
            <span>点击选择本地图片</span>
          </div>
          <input
            ref="fileInputRef"
            type="file"
            accept="image/png,image/jpeg,image/gif,image/webp"
            class="sr-only"
            @change="handleFileChange"
          />
        </div>

        <div class="panel-fields">
          <label class="field-label" for="stk-name">表情包名称</label>
          <input
            id="stk-name"
            v-model="uploadName"
            type="text"
            class="field-input"
            placeholder="例如：暗中观察 / 贴贴抱抱"
            required
            :aria-invalid="uploadNameInvalid"
            @blur="uploadTouched = true"
            @keydown="(e) => handleInputKeydown(e, handleSubmitUpload)"
          />

          <label class="field-label" for="stk-tags">情绪关键词（逗号或空格分隔，便于 AI 匹配）</label>
          <input
            id="stk-tags"
            v-model="uploadTags"
            type="text"
            class="field-input"
            placeholder="例如：开心 摸头 早安"
            @keydown="(e) => handleInputKeydown(e, handleSubmitUpload)"
          />

          <div class="panel-actions">
            <button
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="uploading"
              @click="handleSubmitUpload"
            >
              <Icons v-if="uploading" name="refresh" :size="14" class="spin" />
              <Icons v-else name="check" :size="14" />
              <span>{{ uploading ? '保存中...' : '确认入库' }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- AI 现画面板 -->
    <div v-if="drawPanelOpen" class="panel-card">
      <div class="panel-head">
        <span class="panel-title">让星汐现画一张专属表情包</span>
        <button type="button" class="btn-icon" aria-label="关闭现画面板" @click="drawPanelOpen = false">
          <Icons name="x" :size="14" />
        </button>
      </div>

      <div class="draw-form">
        <div class="draw-row">
          <div class="draw-field-wide">
            <label class="field-label" for="draw-stk-prompt">画面与表情描述</label>
            <input
              id="draw-stk-prompt"
              v-model="drawPrompt"
              type="text"
              class="field-input"
              placeholder="例如：抱着草莓大福幸福眯眼笑 / 戴着耳机认真敲键盘"
              required
              :aria-invalid="drawPromptInvalid"
              @blur="drawTouched = true"
              @keydown="(e) => handleInputKeydown(e, handleDrawSticker)"
            />
          </div>
          <div class="draw-field-narrow">
            <label class="field-label" for="draw-stk-name">贴纸名称（可选）</label>
            <input
              id="draw-stk-name"
              v-model="drawStickerName"
              type="text"
              class="field-input"
              placeholder="留空自动截取"
              @keydown="(e) => handleInputKeydown(e, handleDrawSticker)"
            />
          </div>
        </div>

        <div class="panel-actions">
          <span class="hint-text">{{ drawEngineHint }}</span>
          <button
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="drawing"
            @click="handleDrawSticker"
          >
            <Icons v-if="drawing" name="refresh" :size="14" class="spin" />
            <Icons v-else name="spark" :size="14" />
            <span>{{ drawing ? '正在绘制中...' : '开始绘制并入库' }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- 搜索与统计 -->
    <div class="toolbar">
      <div class="search-box">
        <Icons name="search" :size="15" />
        <input
          v-model="searchQuery"
          type="text"
          class="search-input"
          placeholder="搜索表情包名称或情绪标签..."
        />
      </div>
      <span class="count-pill">共 {{ filteredStickers.length }} 张贴纸</span>
    </div>

    <!-- 图库网格 -->
    <div v-if="filteredStickers.length === 0" class="empty-grid">
      <Icons name="smile" :size="28" />
      <p>没有找到匹配的表情包，试试上传或让星汐现画一张吧。</p>
    </div>

    <div v-else class="sticker-grid">
      <article v-for="st in filteredStickers" :key="st.id" class="sticker-card">
        <div class="sticker-thumb-wrap">
          <img :src="st.url" :alt="st.name" class="sticker-thumb" loading="lazy" />
          <span v-if="st.builtin" class="builtin-badge">内置</span>
        </div>

        <div class="sticker-body">
          <div class="sticker-name-row">
            <h3 class="sticker-name">{{ st.name }}</h3>
            <span class="sticker-id">{{ st.id }}</span>
          </div>

          <div v-if="st.tags && st.tags.length > 0" class="sticker-tags">
            <span v-for="tag in st.tags.slice(0, 4)" :key="tag" class="tag-chip">{{ tag }}</span>
          </div>

          <div class="sticker-actions">
            <button
              type="button"
              class="btn btn-secondary btn-xs"
              :disabled="busyId !== null"
              title="发送到桌面聊天"
              @click="handleSendSticker(st, false)"
            >
              <Icons name="send" :size="12" />
              <span>发到聊天</span>
            </button>

            <button
              type="button"
              class="btn btn-secondary btn-xs"
              :disabled="busyId !== null"
              title="直接发给已绑定主人 QQ"
              @click="handleSendSticker(st, true)"
            >
              <Icons name="bot" :size="12" />
              <span>发到 QQ</span>
            </button>

            <button
              type="button"
              class="btn-icon danger-icon"
              :disabled="busyId !== null"
              title="删除该表情包"
              aria-label="删除表情包"
              @click="handleDelete(st)"
            >
              <Icons name="trash" :size="13" />
            </button>
          </div>
        </div>
      </article>
    </div>
  </section>
</template>

<style scoped>
.stickers-view {
  height: 100%;
  overflow-y: auto;
  padding: 20px 24px 28px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.view-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.view-title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  color: var(--text-primary);
}

.view-sub {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--text-muted);
}

.header-actions {
  display: flex;
  gap: 8px;
}

.panel-card {
  padding: 16px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.panel-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-primary);
}

.panel-grid {
  display: grid;
  grid-template-columns: 140px 1fr;
  gap: 16px;
  align-items: stretch;
}

.upload-drop {
  border: 1.5px dashed var(--border-strong);
  border-radius: var(--radius-md);
  background: var(--bg-subtle);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  min-height: 132px;
  overflow: hidden;
}

.upload-drop:hover {
  border-color: var(--accent-primary);
}

.upload-preview {
  width: 100%;
  height: 132px;
  object-fit: contain;
  background-color: var(--bg-surface-elevated);
  background-image:
    linear-gradient(45deg, var(--bg-hover) 25%, transparent 25%),
    linear-gradient(-45deg, var(--bg-hover) 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, var(--bg-hover) 75%),
    linear-gradient(-45deg, transparent 75%, var(--bg-hover) 75%);
  background-size: 16px 16px;
  background-position: 0 0, 0 8px, 8px -8px, -8px 0;
}

.upload-placeholder {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--text-muted);
  text-align: center;
  padding: 8px;
}

.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
}

.panel-fields,
.draw-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.draw-row {
  display: grid;
  grid-template-columns: 2fr 1fr;
  gap: 12px;
}

.panel-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
  margin-top: 4px;
}

.hint-text {
  font-size: 12px;
  color: var(--text-muted);
  margin-right: auto;
}

.toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.search-box {
  flex: 1;
  max-width: 340px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-muted);
}

.search-input {
  border: none;
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  width: 100%;
  outline: none;
}

.count-pill {
  font-size: 12px;
  color: var(--text-muted);
}

.empty-grid {
  padding: 48px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  color: var(--text-muted);
  font-size: 13.5px;
}

.sticker-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
  gap: 14px;
}

.sticker-card {
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  overflow: hidden;
  display: flex;
  flex-direction: column;
  transition: transform 0.16s ease, box-shadow 0.16s ease;
}

.sticker-card:hover {
  transform: translateY(-1px);
  box-shadow: var(--shadow-sm);
}

.sticker-thumb-wrap {
  position: relative;
  height: 152px;
  background-color: var(--bg-surface-elevated);
  background-image:
    linear-gradient(45deg, var(--bg-hover) 25%, transparent 25%),
    linear-gradient(-45deg, var(--bg-hover) 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, var(--bg-hover) 75%),
    linear-gradient(-45deg, transparent 75%, var(--bg-hover) 75%);
  background-size: 16px 16px;
  background-position: 0 0, 0 8px, 8px -8px, -8px 0;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 10px;
  border-bottom: 1px solid var(--border-subtle);
}

.sticker-thumb {
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
  border-radius: 10px;
}

.builtin-badge {
  position: absolute;
  top: 8px;
  right: 8px;
  font-size: 10.5px;
  padding: 2px 7px;
  border-radius: var(--radius-pill);
  background: rgba(15, 23, 42, 0.72);
  color: #f8fafc;
}

.sticker-body {
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex: 1;
}

.sticker-name-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 6px;
}

.sticker-name {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.sticker-id {
  font-size: 11px;
  color: var(--text-muted);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}

.sticker-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.tag-chip {
  font-size: 11px;
  padding: 2px 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--text-secondary);
}

.sticker-actions {
  margin-top: auto;
  padding-top: 6px;
  display: flex;
  align-items: center;
  gap: 6px;
}

.btn-xs {
  padding: 4px 8px;
  font-size: 11.5px;
}

.danger-icon {
  margin-left: auto;
  color: var(--text-muted);
}

.danger-icon:hover {
  color: var(--status-danger);
}
</style>
