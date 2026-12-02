<script setup lang="ts">
import { computed, nextTick, onActivated, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import Icons, { type IconName } from '../components/Icons.vue';
import {
  GenerateImageNow,
  GetTimelineMessages,
  InteractPet,
  ListStickers,
  SaveMediaAsSticker,
  SendDesktopChatWithImage,
  SendSticker,
  SimulateQQMessage,
  formatIpcError,
} from '../api/wails';
import type {
  ConversationMessage,
  DashboardSnapshot,
  DrawingState,
  MessageAttachment,
  MoodSnapshot,
  PetInteractKind,
  ReplyBubble,
  Sticker,
} from '../types/api';

const props = defineProps<{
  snapshot: DashboardSnapshot;
  drawingState?: DrawingState;
}>();

const emit = defineEmits<{
  (e: 'update-messages', messages: ConversationMessage[]): void;
  (e: 'update-stickers', stickers: Sticker[]): void;
  (e: 'update-mood', mood: MoodSnapshot): void;
  (e: 'notify', text: string, kind?: 'info' | 'success' | 'error'): void;
}>();

const draft = ref('');
const sending = ref(false);
const sendingSticker = ref(false);
const interactingKind = ref<string | null>(null);
const lastReaction = ref('');
const chatError = ref('');
const timelineRef = ref<HTMLElement | null>(null);
const composerRef = ref<HTMLTextAreaElement | null>(null);

// 渠道筛选与历史分页
type ChannelFilter = 'all' | 'desktop' | 'qq_c2c' | 'qq_group';
const channelTabs: Array<{ value: ChannelFilter; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'desktop', label: '桌面' },
  { value: 'qq_c2c', label: 'QQ私聊' },
  { value: 'qq_group', label: 'QQ群聊' },
];
const channelFilter = ref<ChannelFilter>('all');
const timelineLimit = ref(50);
const historyMessages = ref<ConversationMessage[] | null>(null);
const loadingTimeline = ref(false);
const loadingOlder = ref(false);
const hasMoreHistory = ref(true);
let timelineReqSeq = 0;

// 防打断智能滚动
const isAtBottom = ref(true);
const hasUnreadBelow = ref(false);

// 桌面渐进气泡展示（协调 chat:updated 防闪烁）
const holdingDesktopOut = ref(false);
const baselineMsgIdsBeforeSend = ref<Set<string>>(new Set());
const revealedBubbleCounts = reactive<Record<string, number>>({});
const staggerTyping = ref(false);
const revealTimers: number[] = [];

// 连续发送排队/批处理
interface QueuedChatItem {
  id: number;
  text: string;
  imgData: string;
  imgName: string;
}
const queuedMessages = ref<QueuedChatItem[]>([]);
let queueSeq = 0;

// 拖拽传图状态
const dragCounter = ref(0);
const isDraggingImage = computed(() => dragCounter.value > 0);

// 待发送图片附件 + 剪贴板粘贴/选择文件
const pendingImageDataUrl = ref('');
const pendingImageName = ref('');
const imageFileInputRef = ref<HTMLInputElement | null>(null);

// 表情包弹出面板与 AI 现画面板
const stickerPickerOpen = ref(false);
const stickerSendToQQ = ref(false);
const drawBoxOpen = ref(false);
const drawPrompt = ref('');
const drawSendToQQ = ref(false);
const drawingNow = ref(false);
const drawTouched = ref(false);
const collectingUrl = ref('');

// 大图灯箱预览
const lightboxAtt = ref<MessageAttachment | null>(null);

// 模拟 QQ 入站测试条
const simOpen = ref(false);
const simScope = ref<'c2c' | 'group'>('c2c');
const simSenderId = ref('test-owner-001');
const simText = ref('');
const simSending = ref(false);
const simSenderTouched = ref(false);
const simTextTouched = ref(false);

const simSenderInvalid = computed(() => simSenderTouched.value && !simSenderId.value.trim());
const simTextInvalid = computed(() => simTextTouched.value && !simText.value.trim());
const drawPromptInvalid = computed(() => drawTouched.value && !drawPrompt.value.trim());
const isDrawingActive = computed(() => Boolean(props.drawingState?.active) || drawingNow.value);

const quickActions: Array<{ kind: PetInteractKind; label: string; icon: IconName }> = [
  { kind: 'pat', label: '摸头', icon: 'heart' },
  { kind: 'feed', label: '投喂', icon: 'coffee' },
  { kind: 'praise', label: '夸夸', icon: 'star' },
  { kind: 'rest', label: '休息', icon: 'moon' },
];

const isThinking = computed(
  () => props.snapshot.brainStatus.thinking || sending.value || sendingSticker.value || staggerTyping.value,
);

const energyPercent = computed(() =>
  Math.round(Math.min(1, Math.max(0, props.snapshot.mood?.vector?.energy ?? 0)) * 100),
);
const closenessPercent = computed(() =>
  Math.round(Math.min(1, Math.max(0, props.snapshot.mood?.vector?.closeness ?? 0)) * 100),
);

function normalizeChannel(channel: string): string {
  const c = (channel || '').trim().toLowerCase();
  if (c === 'c2c') return 'qq_c2c';
  if (c === 'group') return 'qq_group';
  return c;
}

function matchesChannelFilter(msgChannel: string, filter: ChannelFilter): boolean {
  if (filter === 'all') return true;
  return normalizeChannel(msgChannel) === filter;
}

const baseMessages = computed<ConversationMessage[]>(() => {
  const snapshotMsgs = props.snapshot.messages ?? [];
  if (channelFilter.value === 'all' && historyMessages.value === null) {
    return snapshotMsgs;
  }
  const base = historyMessages.value ?? [];
  const seen = new Set(base.map((m) => m.id));
  const merged = [...base];
  for (const m of snapshotMsgs) {
    if (!seen.has(m.id) && matchesChannelFilter(m.channel, channelFilter.value)) {
      seen.add(m.id);
      merged.push(m);
    }
  }
  return merged;
});

watch(
  () => props.snapshot.messages,
  (snapshotMsgs) => {
    const list = snapshotMsgs ?? [];
    if (historyMessages.value === null) {
      if (channelFilter.value === 'all' && list.length >= 40) {
        hasMoreHistory.value = true;
      }
      return;
    }
    // 增量合并实时新消息进已加载历史，防止 snapshot 滚动截断造成中间消息丢失
    const seen = new Set(historyMessages.value.map((m) => m.id));
    let appended = false;
    const next = [...historyMessages.value];
    for (const m of list) {
      if (!seen.has(m.id) && matchesChannelFilter(m.channel, channelFilter.value)) {
        seen.add(m.id);
        next.push(m);
        appended = true;
      }
    }
    if (appended) {
      historyMessages.value = next;
    }
  },
);

function getMessageDateKey(iso: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

const weekdayShortFmt = new Intl.DateTimeFormat('zh-CN', { weekday: 'short' });

function formatDatePillLabel(dateKey: string): string {
  if (!dateKey) return '';
  const now = new Date();
  const todayKey = getMessageDateKey(now.toISOString());
  if (dateKey === todayKey) return '今天';
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (dateKey === getMessageDateKey(yesterday.toISOString())) return '昨天';
  const [y, m, d] = dateKey.split('-').map(Number);
  const dateObj = new Date(y, (m || 1) - 1, d || 1);
  if (Number.isNaN(dateObj.getTime())) return dateKey;
  const weekday = weekdayShortFmt.format(dateObj);
  if (y === now.getFullYear()) {
    return `${m}月${d}日 · ${weekday}`;
  }
  return `${y}年${m}月${d}日 · ${weekday}`;
}

interface TimelineDisplayEntry {
  msg: ConversationMessage;
  dateKey: string;
  dateLabel: string;
  visibleParts: string[];
  showAttachments: boolean;
}

const timelineEntries = computed<TimelineDisplayEntry[]>(() => {
  const result: TimelineDisplayEntry[] = [];
  let prevDateKey = '';
  for (const msg of baseMessages.value) {
    const isHeldNewDesktopOut =
      holdingDesktopOut.value &&
      msg.direction !== 'in' &&
      normalizeChannel(msg.channel) === 'desktop' &&
      !baselineMsgIdsBeforeSend.value.has(msg.id);

    if (isHeldNewDesktopOut) {
      continue;
    }

    const parts = splitMessageParagraphs(msg.text);
    const hasOverride = Object.prototype.hasOwnProperty.call(revealedBubbleCounts, msg.id);
    const limitCount = hasOverride ? revealedBubbleCounts[msg.id] : Number.MAX_SAFE_INTEGER;
    if (limitCount <= 0) {
      continue;
    }

    const visibleParts = parts.slice(0, limitCount);
    const showAttachments = limitCount >= Math.max(1, parts.length);
    if (visibleParts.length === 0 && (!showAttachments || !(msg.attachments?.length))) {
      continue;
    }

    const dateKey = getMessageDateKey(msg.timestamp);
    const showDate = Boolean(dateKey && dateKey !== prevDateKey);
    if (dateKey) {
      prevDateKey = dateKey;
    }

    result.push({
      msg,
      dateKey,
      dateLabel: showDate ? formatDatePillLabel(dateKey) : '',
      visibleParts,
      showAttachments,
    });
  }
  return result;
});

function checkNearBottom(el: HTMLElement): boolean {
  return el.scrollHeight - el.scrollTop - el.clientHeight <= 80;
}

function handleTimelineScroll() {
  const el = timelineRef.value;
  if (!el) return;
  const near = checkNearBottom(el);
  isAtBottom.value = near;
  if (near) {
    hasUnreadBelow.value = false;
  }
}

function scrollToBottom(force = false, smooth = false) {
  void nextTick(() => {
    const el = timelineRef.value;
    if (!el) return;
    if (!force && !isAtBottom.value) {
      hasUnreadBelow.value = true;
      return;
    }
    hasUnreadBelow.value = false;
    isAtBottom.value = true;
    const reduced =
      typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    if (smooth && !reduced) {
      el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    } else {
      el.scrollTop = el.scrollHeight;
    }
  });
}

function jumpToBottom() {
  scrollToBottom(true, true);
}

watch(
  () => [
    timelineEntries.value.length,
    timelineEntries.value[timelineEntries.value.length - 1]?.msg.id ?? '',
    timelineEntries.value[timelineEntries.value.length - 1]?.visibleParts.length ?? 0,
  ],
  () => {
    if (loadingOlder.value) return;
    if (isAtBottom.value) {
      scrollToBottom(true, false);
    } else if (timelineEntries.value.length > 0) {
      hasUnreadBelow.value = true;
    }
  },
  { immediate: true },
);

watch(
  () => [isThinking.value, isDrawingActive.value],
  () => {
    if (loadingOlder.value) return;
    if (isAtBottom.value) {
      scrollToBottom(true, false);
    }
  },
);

function clearRevealTimers() {
  while (revealTimers.length > 0) {
    const id = revealTimers.pop();
    if (id !== undefined) {
      window.clearTimeout(id);
    }
  }
}

function flushAllReveals() {
  clearRevealTimers();
  for (const key of Object.keys(revealedBubbleCounts)) {
    delete revealedBubbleCounts[key];
  }
  staggerTyping.value = false;
  holdingDesktopOut.value = false;
}

function autoGrowComposer() {
  const el = composerRef.value;
  if (!el) return;
  el.style.height = 'auto';
  const nextHeight = Math.min(140, Math.max(44, el.scrollHeight));
  el.style.height = `${nextHeight}px`;
}

watch(draft, () => {
  void nextTick(autoGrowComposer);
});

async function selectChannelFilter(nextChannel: ChannelFilter) {
  if (channelFilter.value === nextChannel) return;
  const seq = ++timelineReqSeq;
  channelFilter.value = nextChannel;
  timelineLimit.value = 50;
  loadingTimeline.value = true;
  // 切换渠道时先展示本地快照中匹配的过渡记录，避免混入上一渠道历史
  if (nextChannel === 'all') {
    historyMessages.value = null;
  } else {
    historyMessages.value = (props.snapshot.messages ?? []).filter((m) =>
      matchesChannelFilter(m.channel, nextChannel),
    );
  }
  try {
    const apiChannel = nextChannel === 'all' ? '' : nextChannel;
    const list = await GetTimelineMessages(apiChannel, timelineLimit.value);
    if (seq !== timelineReqSeq) return;
    historyMessages.value = nextChannel === 'all' && list.length < timelineLimit.value ? null : list;
    hasMoreHistory.value = list.length >= timelineLimit.value;
  } catch {
    if (seq !== timelineReqSeq) return;
    const fallback = (props.snapshot.messages ?? []).filter((m) =>
      matchesChannelFilter(m.channel, nextChannel),
    );
    historyMessages.value = nextChannel === 'all' ? null : fallback;
    hasMoreHistory.value = false;
  } finally {
    if (seq === timelineReqSeq) {
      loadingTimeline.value = false;
      scrollToBottom(true, false);
    }
  }
}

async function handleLoadOlder() {
  if (loadingOlder.value) return;
  const seq = ++timelineReqSeq;
  const el = timelineRef.value;
  const prevHeight = el?.scrollHeight ?? 0;
  const prevTop = el?.scrollTop ?? 0;
  const prevCount = baseMessages.value.length;

  loadingOlder.value = true;
  const nextLimit = timelineLimit.value + 40;
  timelineLimit.value = nextLimit;
  try {
    const apiChannel = channelFilter.value === 'all' ? '' : channelFilter.value;
    const list = await GetTimelineMessages(apiChannel, nextLimit);
    if (seq !== timelineReqSeq) return;
    historyMessages.value = list;
    hasMoreHistory.value = list.length >= nextLimit && list.length > prevCount;
    await nextTick();
    if (el) {
      el.scrollTop = prevTop + (el.scrollHeight - prevHeight);
    }
  } catch (err) {
    if (seq === timelineReqSeq) {
      emit('notify', `加载历史消息失败：${formatIpcError(err)}`, 'error');
    }
  } finally {
    if (seq === timelineReqSeq) {
      loadingOlder.value = false;
    }
  }
}

function handleWindowKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && lightboxAtt.value) {
    lightboxAtt.value = null;
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleWindowKeydown);
  void nextTick(autoGrowComposer);
  hasMoreHistory.value = (props.snapshot.messages?.length ?? 0) >= 20;
});

onActivated(() => {
  if (isAtBottom.value) {
    scrollToBottom(true, false);
  }
});

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleWindowKeydown);
  clearRevealTimers();
});

function formatChannelLabel(channel: string): string {
  if (channel === 'desktop') return '桌面';
  if (channel === 'qq_c2c' || channel === 'c2c') return 'QQ 私聊';
  if (channel === 'qq_group' || channel === 'group') return 'QQ 群聊';
  return channel || '对话';
}

function formatTime(iso: string): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' });
}

function splitMessageParagraphs(text: string): string[] {
  return text
    .split('|||')
    .map((part) => part.trim())
    .filter(
      (part) =>
        part &&
        part !== '[发来一张图片]' &&
        !part.startsWith('[表情包：') &&
        !part.startsWith('[发来一张表情包：'),
    );
}

function triggerPickImage() {
  imageFileInputRef.value?.click();
}

function isAllowedImageFile(file: File): boolean {
  if (file.type) {
    return /^image\/(png|jpeg|jpg|gif|webp)$/i.test(file.type);
  }
  return /\.(png|jpe?g|gif|webp)$/i.test(file.name || '');
}

function loadImageFile(file: File) {
  if (!isAllowedImageFile(file)) {
    emit('notify', '仅支持 PNG、JPG、GIF 或 WebP 格式的图片文件', 'error');
    return;
  }
  if (file.size > 15 * 1024 * 1024) {
    emit('notify', '图片体积不能超过 15MB', 'error');
    return;
  }
  const reader = new FileReader();
  reader.onload = () => {
    pendingImageDataUrl.value = typeof reader.result === 'string' ? reader.result : '';
    pendingImageName.value = file.name || 'image.png';
  };
  reader.onerror = () => {
    emit('notify', '读取本地图片失败，请重试', 'error');
  };
  reader.readAsDataURL(file);
}

function handleFileInputChange(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) {
    loadImageFile(file);
  }
  input.value = '';
}

function handleComposerPaste(ev: ClipboardEvent) {
  const items = ev.clipboardData?.items;
  if (!items) return;
  for (const item of items) {
    if (item.kind === 'file' && item.type.startsWith('image/')) {
      const file = item.getAsFile();
      if (file) {
        ev.preventDefault();
        loadImageFile(file);
        return;
      }
    }
  }
}

function clearPendingImage() {
  pendingImageDataUrl.value = '';
  pendingImageName.value = '';
}

function hasImageDragPayload(e: DragEvent): boolean {
  const dt = e.dataTransfer;
  if (!dt) return false;
  if (dt.files && dt.files.length > 0) {
    return Array.from(dt.files).some((f) => f.type.startsWith('image/'));
  }
  if (dt.items && dt.items.length > 0) {
    return Array.from(dt.items).some((item) => item.kind === 'file');
  }
  return Array.from(dt.types ?? []).includes('Files');
}

function handleDragEnter(e: DragEvent) {
  if (!hasImageDragPayload(e)) return;
  e.preventDefault();
  dragCounter.value += 1;
}

function handleDragOver(e: DragEvent) {
  if (!hasImageDragPayload(e)) return;
  e.preventDefault();
  if (e.dataTransfer) {
    e.dataTransfer.dropEffect = 'copy';
  }
}

function handleDragLeave(e: DragEvent) {
  if (dragCounter.value <= 0) return;
  e.preventDefault();
  dragCounter.value = Math.max(0, dragCounter.value - 1);
}

function handleDrop(e: DragEvent) {
  dragCounter.value = 0;
  const files = e.dataTransfer?.files;
  if (!files || files.length === 0) return;
  e.preventDefault();
  const imageFile = Array.from(files).find((f) => f.type.startsWith('image/'));
  if (!imageFile) {
    emit('notify', '请拖入 PNG、JPG、GIF 或 WebP 格式的图片文件', 'info');
    return;
  }
  loadImageFile(imageFile);
}

function scheduleStaggeredReveal(
  replyBubbles: Array<string | ReplyBubble>,
  newOutMsgs: ConversationMessage[],
) {
  clearRevealTimers();
  if (newOutMsgs.length === 0 || replyBubbles.length === 0) {
    staggerTyping.value = false;
    return;
  }

  const normalizedBubbles: ReplyBubble[] = replyBubbles.map((item, idx) =>
    typeof item === 'string'
      ? { text: item, typingDelayMs: idx === 0 ? 280 : 480 }
      : { text: item.text, typingDelayMs: Number(item.typingDelayMs) || 0 },
  );

  interface RevealStep {
    msgId: string;
    showCount: number;
    delayMs: number;
    isFinalForMsg: boolean;
  }

  const steps: RevealStep[] = [];
  let bubbleCursor = 0;

  for (const msg of newOutMsgs) {
    const parts = splitMessageParagraphs(msg.text);
    const count = Math.max(1, parts.length);
    revealedBubbleCounts[msg.id] = 0;
    for (let i = 1; i <= count; i += 1) {
      const rawDelay =
        normalizedBubbles[bubbleCursor]?.typingDelayMs ?? (bubbleCursor === 0 ? 260 : 480);
      const clampedDelay = rawDelay <= 0 ? 0 : Math.max(120, Math.min(3500, rawDelay));
      steps.push({
        msgId: msg.id,
        showCount: i,
        delayMs: clampedDelay,
        isFinalForMsg: i === count,
      });
      bubbleCursor += 1;
    }
  }

  if (steps.length === 0) {
    staggerTyping.value = false;
    return;
  }

  // 单条且几乎无延迟时直接展示，避免无意义等待
  if (steps.length === 1 && steps[0].delayMs === 0) {
    delete revealedBubbleCounts[steps[0].msgId];
    staggerTyping.value = false;
    return;
  }

  staggerTyping.value = true;

  const runStep = (idx: number) => {
    if (idx >= steps.length) {
      staggerTyping.value = false;
      return;
    }
    const step = steps[idx];
    const timerId = window.setTimeout(() => {
      if (step.isFinalForMsg) {
        delete revealedBubbleCounts[step.msgId];
      } else {
        revealedBubbleCounts[step.msgId] = step.showCount;
      }

      if (isAtBottom.value) {
        scrollToBottom(true, false);
      } else {
        hasUnreadBelow.value = true;
      }

      if (idx + 1 < steps.length) {
        runStep(idx + 1);
      } else {
        staggerTyping.value = false;
      }
    }, step.delayMs);
    revealTimers.push(timerId);
  };

  runStep(0);
}

function removeQueuedItem(id: number) {
  queuedMessages.value = queuedMessages.value.filter((item) => item.id !== id);
}

async function processSendQueue() {
  if (sending.value) return;
  sending.value = true;
  chatError.value = '';

  try {
    while (queuedMessages.value.length > 0) {
      // 同一批次合并队首连续的纯文本消息，带图片消息独立一轮发送
      const first = queuedMessages.value.shift();
      if (!first) break;

      const textParts: string[] = [];
      if (first.text) textParts.push(first.text);
      const imgData = first.imgData;
      const imgName = first.imgName;

      if (!imgData) {
        while (queuedMessages.value.length > 0 && !queuedMessages.value[0].imgData) {
          const nextItem = queuedMessages.value.shift();
          if (nextItem?.text) {
            textParts.push(nextItem.text);
          }
        }
      }

      const combinedText = textParts.join('\n');
      flushAllReveals();
      // 使用未过滤全集记录基线 ID，避免在 QQ 渠道视图发送桌面消息时把历史桌面回复误判为新气泡
      const baselineIds = new Set<string>();
      for (const m of props.snapshot.messages ?? []) baselineIds.add(m.id);
      for (const m of baseMessages.value) baselineIds.add(m.id);
      baselineMsgIdsBeforeSend.value = baselineIds;
      holdingDesktopOut.value = matchesChannelFilter('desktop', channelFilter.value);

      try {
        const res = await SendDesktopChatWithImage(combinedText, imgData, imgName);
        const prevIds = baselineMsgIdsBeforeSend.value;
        holdingDesktopOut.value = false;

        if (res.error) {
          chatError.value = res.error;
          emit('notify', `回复异常：${res.error}`, 'error');
        }
        if (res.mood?.vector) {
          emit('update-mood', res.mood);
        }

        const replyMsgs = Array.isArray(res.messages) ? res.messages : [];
        const newDesktopOut = replyMsgs.filter(
          (m) =>
            !prevIds.has(m.id) &&
            m.direction !== 'in' &&
            normalizeChannel(m.channel) === 'desktop',
        );

        const shouldStagger =
          matchesChannelFilter('desktop', channelFilter.value) &&
          !res.silence &&
          !res.error &&
          queuedMessages.value.length === 0 &&
          Array.isArray(res.replyBubbles) &&
          res.replyBubbles.length > 0 &&
          newDesktopOut.length > 0;

        if (shouldStagger) {
          for (const m of newDesktopOut) {
            revealedBubbleCounts[m.id] = 0;
          }
        }

        if (replyMsgs.length > 0) {
          emit('update-messages', replyMsgs);
        }

        if (shouldStagger) {
          scheduleStaggeredReveal(res.replyBubbles, newDesktopOut);
        } else if (res.silence && !res.error) {
          const petName = props.snapshot.config?.preferences?.petName?.trim() || '星汐';
          emit('notify', res.silenceReason?.trim() || `${petName}看了一眼消息，选择保持安静。`, 'info');
        }
      } catch (err) {
        holdingDesktopOut.value = false;
        const msg = formatIpcError(err);
        chatError.value = msg;
        if (!draft.value.trim() && !pendingImageDataUrl.value) {
          draft.value = combinedText;
          if (imgData) {
            pendingImageDataUrl.value = imgData;
            pendingImageName.value = imgName;
          }
        } else {
          // 若输入框已有新草稿，将失败批次放回队首而非静默丢失
          queuedMessages.value.unshift({
            id: ++queueSeq,
            text: combinedText,
            imgData,
            imgName,
          });
        }
        emit('notify', `发送失败：${msg}`, 'error');
        break;
      }
    }
  } finally {
    holdingDesktopOut.value = false;
    sending.value = false;
  }
}

async function handleSend() {
  const text = draft.value.trim();
  const imgData = pendingImageDataUrl.value;
  const imgName = pendingImageName.value;
  if (!text && !imgData) return;

  queuedMessages.value.push({
    id: ++queueSeq,
    text,
    imgData,
    imgName,
  });
  draft.value = '';
  clearPendingImage();
  void nextTick(autoGrowComposer);
  scrollToBottom(true, true);

  if (!sending.value) {
    void processSendQueue();
  }
}

async function handlePickSticker(st: Sticker) {
  stickerPickerOpen.value = false;
  if (sendingSticker.value) return;
  sendingSticker.value = true;
  try {
    const res = await SendSticker(st.id, stickerSendToQQ.value);
    if (res.mood?.vector) {
      emit('update-mood', res.mood);
    }
    if (Array.isArray(res.messages) && res.messages.length > 0) {
      emit('update-messages', res.messages);
    }
    if (res.error) {
      emit('notify', `发送表情包异常：${res.error}`, 'error');
    } else if (stickerSendToQQ.value) {
      emit('notify', `已把表情包「${st.name}」直发到主人 QQ`, 'success');
    }
  } catch (err) {
    emit('notify', `发送表情包失败：${formatIpcError(err)}`, 'error');
  } finally {
    sendingSticker.value = false;
  }
}

async function handleDrawNow() {
  drawTouched.value = true;
  const prompt = drawPrompt.value.trim();
  if (!prompt || drawingNow.value) return;
  drawingNow.value = true;
  try {
    const res = await GenerateImageNow(prompt, drawSendToQQ.value);
    if (Array.isArray(res.messages) && res.messages.length > 0) {
      emit('update-messages', res.messages);
    }
    if (res.error) {
      emit('notify', `AI 现画失败：${res.error}`, 'error');
      return;
    }
    drawPrompt.value = '';
    drawTouched.value = false;
    drawBoxOpen.value = false;
    emit('notify', res.sentToQQ ? '现画已完成并同步发到 QQ' : '星汐已为你画好插画', 'success');
  } catch (err) {
    emit('notify', `AI 现画失败：${formatIpcError(err)}`, 'error');
  } finally {
    drawingNow.value = false;
  }
}

async function handleCollectAsSticker(att: MessageAttachment) {
  if (!att.url || collectingUrl.value) return;
  collectingUrl.value = att.url;
  try {
    const name = att.prompt ? att.prompt.slice(0, 12) : '星汐插画';
    const created = await SaveMediaAsSticker(att.url, name, ['现画收藏']);
    const list = await ListStickers();
    emit('update-stickers', list);
    emit('notify', `已收进表情包「${created.name}」`, 'success');
  } catch (err) {
    emit('notify', `收藏表情包失败：${formatIpcError(err)}`, 'error');
  } finally {
    collectingUrl.value = '';
  }
}

function handleDrawKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === 'Enter') {
    e.preventDefault();
    void handleDrawNow();
  }
}

function handleComposerKeydown(e: KeyboardEvent) {
  // 中文输入法候选上屏期间严禁触发发送
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    void handleSend();
  }
}

async function handleInteract(kind: PetInteractKind) {
  if (interactingKind.value) return;
  interactingKind.value = kind;
  try {
    const res = await InteractPet(kind);
    if (res.mood?.vector) {
      emit('update-mood', res.mood);
    }
    if (Array.isArray(res.messages)) {
      emit('update-messages', res.messages);
    }
    if (res.reaction) {
      lastReaction.value = res.reaction;
      emit('notify', res.reaction, 'success');
    }
  } catch (err) {
    emit('notify', `互动失败：${formatIpcError(err)}`, 'error');
  } finally {
    interactingKind.value = null;
  }
}

async function handleSimulateQQ() {
  simSenderTouched.value = true;
  simTextTouched.value = true;
  if (!simSenderId.value.trim() || !simText.value.trim() || simSending.value) {
    return;
  }
  simSending.value = true;
  try {
    const res = await SimulateQQMessage(simScope.value, simSenderId.value.trim(), simText.value.trim());
    if (res.mood?.vector) {
      emit('update-mood', res.mood);
    }
    if (Array.isArray(res.messages)) {
      emit('update-messages', res.messages);
    }
    if (res.error) {
      emit('notify', `模拟入站返回错误：${res.error}`, 'error');
    } else if (res.silence) {
      const petName = props.snapshot.config?.preferences?.petName?.trim() || '星汐';
      emit('notify', res.silenceReason?.trim() || `${petName}选择保持沉默（未发送 QQ 消息）。`, 'info');
      simText.value = '';
      simTextTouched.value = false;
    } else {
      emit('notify', '已完成模拟 QQ 入站响应', 'success');
      simText.value = '';
      simTextTouched.value = false;
    }
  } catch (err) {
    emit('notify', `模拟入站失败：${formatIpcError(err)}`, 'error');
  } finally {
    simSending.value = false;
  }
}

function handleSimInputKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === 'Enter') {
    e.preventDefault();
    void handleSimulateQQ();
  }
}
</script>

<template>
  <section
    class="chat-view"
    @dragenter="handleDragEnter"
    @dragover="handleDragOver"
    @dragleave="handleDragLeave"
    @drop="handleDrop"
  >
    <!-- 拖拽图片浮层 -->
    <div v-if="isDraggingImage" class="drop-overlay">
      <div class="drop-overlay-card">
        <Icons name="image" :size="28" />
        <span>松开即可将图片添加到待发送区</span>
      </div>
    </div>

    <!-- 顶部即时情绪胶囊 + 能量/亲密度条 + 快捷互动 -->
    <header class="chat-header">
      <div class="mood-summary">
        <div class="mood-capsule">
          <span class="mood-dot" />
          <span class="mood-label">{{ snapshot.mood?.label || '平稳' }}</span>
          <span class="mood-sep">/</span>
          <span class="mood-activity">{{ snapshot.routine?.activity || '桌面陪伴中' }}</span>
        </div>

        <div class="vital-bars">
          <div class="vital-item" :title="`精力 ${energyPercent}%`">
            <span class="vital-name">能量</span>
            <div class="vital-track">
              <div class="vital-fill energy" :style="{ width: `${energyPercent}%` }" />
            </div>
            <span class="vital-num">{{ energyPercent }}%</span>
          </div>
          <div class="vital-item" :title="`亲密度 ${closenessPercent}%`">
            <span class="vital-name">亲密</span>
            <div class="vital-track">
              <div class="vital-fill closeness" :style="{ width: `${closenessPercent}%` }" />
            </div>
            <span class="vital-num">{{ closenessPercent }}%</span>
          </div>
        </div>
      </div>

      <div class="quick-actions">
        <button
          v-for="act in quickActions"
          :key="act.kind"
          type="button"
          class="btn btn-secondary btn-sm"
          :disabled="interactingKind !== null"
          @click="handleInteract(act.kind)"
        >
          <Icons :name="act.icon" :size="14" />
          <span>{{ act.label }}</span>
        </button>
      </div>
    </header>

    <div v-if="lastReaction" class="reaction-strip">
      <Icons name="spark" :size="14" />
      <span>{{ snapshot.config.preferences.petName || '星汐' }}：{{ lastReaction }}</span>
      <button type="button" class="btn-icon" aria-label="收起反应提示" @click="lastReaction = ''">
        <Icons name="x" :size="13" />
      </button>
    </div>

    <!-- 渠道筛选条 -->
    <div class="channel-filter-bar">
      <div class="channel-pills" role="tablist" aria-label="对话渠道筛选">
        <button
          v-for="tab in channelTabs"
          :key="tab.value"
          type="button"
          role="tab"
          class="channel-pill"
          :class="{ active: channelFilter === tab.value }"
          :aria-selected="channelFilter === tab.value"
          @click="selectChannelFilter(tab.value)"
        >
          {{ tab.label }}
        </button>
      </div>
      <span v-if="loadingTimeline" class="timeline-loading-hint">
        <Icons name="refresh" :size="12" class="spin" />
        <span>切换中...</span>
      </span>
    </div>

    <!-- 对话时间线（带防打断浮动回到底部按钮） -->
    <div class="chat-timeline-wrap">
      <div ref="timelineRef" class="chat-timeline" @scroll="handleTimelineScroll">
        <div v-if="baseMessages.length > 0" class="load-older-wrap">
          <button
            v-if="hasMoreHistory"
            type="button"
            class="btn btn-ghost btn-xs load-older-btn"
            :disabled="loadingOlder"
            @click="handleLoadOlder"
          >
            <Icons v-if="loadingOlder" name="refresh" :size="12" class="spin" />
            <span>{{ loadingOlder ? '加载中...' : '加载更早消息' }}</span>
          </button>
          <span v-else class="history-end-hint">已展示当前全部记录</span>
        </div>

        <div v-if="timelineEntries.length === 0 && !isThinking && !loadingTimeline" class="empty-chat">
          <div class="empty-icon">
            <Icons name="chat" :size="26" />
          </div>
          <p class="empty-title">{{ channelFilter === 'all' ? '还没有聊天记录' : '该渠道暂无聊天记录' }}</p>
          <p class="empty-sub">在下方输入一句话，或者用上方快捷互动和星汐打个招呼吧。</p>
        </div>

        <template v-for="entry in timelineEntries" :key="entry.msg.id">
          <div v-if="entry.dateLabel" class="date-separator">
            <span class="date-pill">{{ entry.dateLabel }}</span>
          </div>

          <div
            class="message-row"
            :class="entry.msg.direction === 'in' ? 'row-in' : 'row-out'"
          >
            <div class="message-meta">
              <span class="sender-name">
                {{ entry.msg.senderName || (entry.msg.direction === 'in' ? '我' : '星汐') }}
              </span>
              <span class="channel-tag">{{ formatChannelLabel(entry.msg.channel) }}</span>
              <span v-if="entry.msg.direction !== 'in' && entry.msg.moodLabel" class="mood-tag">
                {{ entry.msg.moodLabel }}
              </span>
              <span v-if="entry.msg.timestamp" class="msg-time">{{ formatTime(entry.msg.timestamp) }}</span>
            </div>

            <div class="bubble-stack">
              <div
                v-for="(part, idx) in entry.visibleParts"
                :key="`${entry.msg.id}-${idx}`"
                class="chat-bubble"
                :class="entry.msg.direction === 'in' ? 'bubble-in' : 'bubble-out'"
              >
                {{ part }}
              </div>

              <template v-if="entry.showAttachments">
                <div
                  v-for="(att, aIdx) in entry.msg.attachments || []"
                  :key="`${entry.msg.id}-att-${aIdx}`"
                  class="attachment-wrap"
                  :class="`att-${att.kind}`"
                >
                  <img
                    :src="att.url"
                    :alt="att.name || '聊天图片'"
                    :class="att.kind === 'sticker' ? 'att-sticker-img' : 'att-photo-img'"
                    loading="lazy"
                    @click="lightboxAtt = att"
                  />
                  <div v-if="att.kind !== 'sticker'" class="att-footer">
                    <span v-if="att.prompt" class="att-prompt" :title="att.prompt">现画：{{ att.prompt }}</span>
                    <button
                      type="button"
                      class="att-collect-btn"
                      :disabled="collectingUrl === att.url"
                      @click="handleCollectAsSticker(att)"
                    >
                      <Icons name="bookmark" :size="12" />
                      <span>{{ collectingUrl === att.url ? '收藏中' : '收进表情包' }}</span>
                    </button>
                  </div>
                </div>
              </template>
            </div>
          </div>
        </template>

        <!-- 星汐后台异步作画状态条 -->
        <div v-if="isDrawingActive" class="message-row row-out">
          <div class="message-meta">
            <span class="sender-name">{{ snapshot.config.preferences.petName || '星汐' }}</span>
            <span class="channel-tag">正在画画</span>
          </div>
          <div class="chat-bubble bubble-out thinking-bubble">
            <Icons name="palette" :size="15" class="spin" />
            <span class="thinking-text">
              正在绘制{{ drawingState?.prompt ? `「${drawingState.prompt}」` : '插画' }}，完成后会自动发给你...
            </span>
          </div>
        </div>

        <!-- 思考中 / 逐条打字间隔动态骨架提示 -->
        <div v-if="isThinking" class="message-row row-out">
          <div class="message-meta">
            <span class="sender-name">{{ snapshot.config.preferences.petName || '星汐' }}</span>
            <span class="channel-tag">正在输入</span>
          </div>
          <div class="chat-bubble bubble-out thinking-bubble">
            <span class="typing-dots" aria-label="星汐正在输入">
              <i />
              <i />
              <i />
            </span>
            <span class="thinking-text">{{ staggerTyping ? '正在打字...' : '正在组织回复...' }}</span>
          </div>
        </div>
      </div>

      <button
        v-if="!isAtBottom"
        type="button"
        class="scroll-bottom-btn"
        :class="{ 'has-unread': hasUnreadBelow }"
        @click="jumpToBottom"
      >
        <Icons name="chevron-down" :size="14" />
        <span>{{ hasUnreadBelow ? '有新消息 · 回到底部' : '回到底部' }}</span>
      </button>
    </div>

    <!-- 底部输入区 + 可折叠模拟 QQ 入站测试条 -->
    <footer class="chat-footer">
      <div v-if="chatError" class="chat-error-bar">
        <Icons name="alert" :size="14" />
        <span>{{ chatError }}</span>
      </div>

      <div class="sim-drawer">
        <button
          type="button"
          class="sim-toggle"
          :aria-expanded="simOpen"
          @click="simOpen = !simOpen"
        >
          <Icons :name="simOpen ? 'chevron-down' : 'chevron-right'" :size="14" />
          <Icons name="terminal" :size="14" />
          <span>模拟 QQ 入站测试条</span>
        </button>

        <div v-if="simOpen" class="sim-panel">
          <select v-model="simScope" class="field-select sim-scope" aria-label="消息范围">
            <option value="c2c">QQ 私聊 (c2c)</option>
            <option value="group">QQ 群聊 (group)</option>
          </select>

          <div class="sim-field">
            <input
              v-model="simSenderId"
              type="text"
              class="field-input"
              :placeholder="simScope === 'group' ? '群OpenID 或 群OpenID:成员ID' : '发送者 OpenID'"
              required
              :aria-invalid="simSenderInvalid"
              @blur="simSenderTouched = true"
            />
          </div>

          <div class="sim-field sim-text-wrap">
            <input
              v-model="simText"
              type="text"
              class="field-input"
              placeholder="输入模拟入站文本或 pair <CODE>，回车触发"
              required
              :aria-invalid="simTextInvalid"
              @blur="simTextTouched = true"
              @keydown="handleSimInputKeydown"
            />
          </div>

          <button
            type="button"
            class="btn btn-secondary btn-sm"
            :disabled="simSending"
            @click="handleSimulateQQ"
          >
            <Icons v-if="simSending" name="refresh" :size="13" class="spin" />
            <Icons v-else name="send" :size="13" />
            <span>{{ simSending ? '模拟中' : '触发入站' }}</span>
          </button>
        </div>
      </div>

      <!-- 媒体快捷工具栏：图片、表情包、AI 现画 -->
      <div class="media-bar">
        <input
          ref="imageFileInputRef"
          type="file"
          accept="image/png,image/jpeg,image/gif,image/webp"
          class="sr-only"
          @change="handleFileInputChange"
        />

        <button
          type="button"
          class="media-chip"
          title="选择本地图片或直接 Ctrl/Cmd+V 粘贴到输入框"
          @click="triggerPickImage"
        >
          <Icons name="image" :size="14" />
          <span>发图片</span>
        </button>

        <button
          type="button"
          class="media-chip"
          :class="{ active: stickerPickerOpen }"
          @click="
            stickerPickerOpen = !stickerPickerOpen;
            if (stickerPickerOpen) drawBoxOpen = false;
          "
        >
          <Icons name="smile" :size="14" />
          <span>表情包</span>
        </button>

        <button
          type="button"
          class="media-chip"
          :class="{ active: drawBoxOpen }"
          @click="
            drawBoxOpen = !drawBoxOpen;
            if (drawBoxOpen) stickerPickerOpen = false;
          "
        >
          <Icons name="palette" :size="14" />
          <span>让星汐现画</span>
        </button>

        <span class="paste-hint">支持截图粘贴或拖拽图片进窗口</span>
      </div>

      <!-- 表情包选择弹出格 -->
      <div v-if="stickerPickerOpen" class="sticker-popover">
        <div class="popover-head">
          <span class="popover-title">选择表情包发送</span>
          <label class="popover-check">
            <input v-model="stickerSendToQQ" type="checkbox" />
            <span>同时直发 QQ 主人</span>
          </label>
          <button type="button" class="btn-icon" aria-label="关闭表情包面板" @click="stickerPickerOpen = false">
            <Icons name="x" :size="13" />
          </button>
        </div>
        <div class="popover-grid">
          <button
            v-for="st in snapshot.stickers || []"
            :key="st.id"
            type="button"
            class="popover-sticker-btn"
            :title="st.name"
            @click="handlePickSticker(st)"
          >
            <img :src="st.url" :alt="st.name" />
            <span>{{ st.name }}</span>
          </button>
        </div>
      </div>

      <!-- AI 现画快捷输入条 -->
      <div v-if="drawBoxOpen" class="draw-bar">
        <input
          v-model="drawPrompt"
          type="text"
          class="field-input draw-prompt-input"
          placeholder="描述想让星汐画的画面，例如：深夜窗台边抱着热可可看星星的少女"
          required
          :aria-invalid="drawPromptInvalid"
          @blur="drawTouched = true"
          @keydown="handleDrawKeydown"
        />
        <label class="popover-check">
          <input v-model="drawSendToQQ" type="checkbox" />
          <span>同步发 QQ</span>
        </label>
        <button
          type="button"
          class="btn btn-primary btn-sm"
          :disabled="drawingNow"
          @click="handleDrawNow"
        >
          <Icons v-if="drawingNow" name="refresh" :size="13" class="spin" />
          <Icons v-else name="spark" :size="13" />
          <span>{{ drawingNow ? '作画中' : '开始画' }}</span>
        </button>
      </div>

      <!-- 待发送图片缩略预览 -->
      <div v-if="pendingImageDataUrl" class="pending-image-bar">
        <img :src="pendingImageDataUrl" :alt="pendingImageName" class="pending-thumb" />
        <div class="pending-meta">
          <span class="pending-name">{{ pendingImageName || '已粘贴图片' }}</span>
          <span class="pending-tip">发送后星汐会自动看图理解内容</span>
        </div>
        <button type="button" class="btn-icon" aria-label="移除待发送图片" @click="clearPendingImage">
          <Icons name="x" :size="14" />
        </button>
      </div>

      <!-- 排队等待合并发送的追问列表 -->
      <div v-if="queuedMessages.length > 0" class="queue-bar">
        <span class="queue-label">待接续发送（{{ queuedMessages.length }}）</span>
        <div class="queue-chips">
          <span v-for="item in queuedMessages" :key="item.id" class="queue-chip">
            <span class="queue-chip-text">{{ item.text || `[图片] ${item.imgName}` }}</span>
            <button
              type="button"
              class="queue-chip-del"
              aria-label="取消此条排队消息"
              @click="removeQueuedItem(item.id)"
            >
              <Icons name="x" :size="11" />
            </button>
          </span>
        </div>
        <button
          v-if="!sending"
          type="button"
          class="btn btn-secondary btn-xs"
          @click="processSendQueue"
        >
          <Icons name="send" :size="11" />
          <span>重试队列</span>
        </button>
      </div>

      <div class="composer">
        <textarea
          ref="composerRef"
          v-model="draft"
          rows="1"
          class="field-textarea composer-input"
          placeholder="和星汐聊点什么，或粘贴 / 拖入图片...（Enter 发送，Shift + Enter 换行）"
          @input="autoGrowComposer"
          @paste="handleComposerPaste"
          @keydown="handleComposerKeydown"
        />
        <button
          type="button"
          class="btn btn-primary send-btn"
          :disabled="!draft.trim() && !pendingImageDataUrl"
          @click="handleSend"
        >
          <Icons v-if="sending" name="refresh" :size="15" class="spin" />
          <Icons v-else name="send" :size="15" />
          <span>{{ sending ? '排队发送' : '发送' }}</span>
        </button>
      </div>
    </footer>

    <!-- 大图灯箱预览 -->
    <div
      v-if="lightboxAtt"
      class="lightbox-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="图片大图预览"
      @click.self="lightboxAtt = null"
    >
      <div class="lightbox-card">
        <button type="button" class="lightbox-close" aria-label="关闭大图预览" @click="lightboxAtt = null">
          <Icons name="x" :size="18" />
        </button>
        <img :src="lightboxAtt.url" :alt="lightboxAtt.name || '预览大图'" class="lightbox-img" />
        <div v-if="lightboxAtt.prompt || lightboxAtt.name" class="lightbox-caption">
          {{ lightboxAtt.prompt || lightboxAtt.name }}
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.chat-view {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.drop-overlay {
  position: absolute;
  inset: 0;
  z-index: 40;
  background: rgba(15, 23, 42, 0.42);
  backdrop-filter: blur(2px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  pointer-events: none;
}

.drop-overlay-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  padding: 26px 34px;
  border-radius: var(--radius-lg);
  border: 2px dashed var(--accent-primary);
  background: var(--bg-surface);
  color: var(--text-primary);
  font-size: 14px;
  font-weight: 500;
  box-shadow: var(--shadow-md);
}

.chat-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 12px 20px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}

.mood-summary {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 16px;
}

.mood-capsule {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 5px 12px;
  border-radius: var(--radius-pill);
  background: var(--accent-soft);
  font-size: 12.5px;
}

.mood-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--accent-primary);
}

.mood-label {
  font-weight: 600;
  color: var(--accent-primary);
}

.mood-sep {
  color: var(--text-muted);
}

.mood-activity {
  color: var(--text-secondary);
}

.vital-bars {
  display: flex;
  align-items: center;
  gap: 14px;
}

.vital-item {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--text-secondary);
}

.vital-track {
  width: 68px;
  height: 6px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  overflow: hidden;
}

.vital-fill {
  height: 100%;
  border-radius: var(--radius-pill);
  transition: width 260ms ease;
}

.vital-fill.energy {
  background: var(--accent-sky);
}

.vital-fill.closeness {
  background: var(--accent-primary);
}

.vital-num {
  font-variant-numeric: tabular-nums;
  color: var(--text-muted);
}

.quick-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.reaction-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 20px;
  font-size: 12.5px;
  background: var(--accent-soft);
  color: var(--text-primary);
  border-bottom: 1px solid var(--border-subtle);
}

.reaction-strip > span {
  flex: 1;
}

.channel-filter-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 20px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-surface-elevated);
}

.channel-pills {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px;
  border-radius: var(--radius-sm);
  background: var(--bg-subtle);
}

.channel-pill {
  border: none;
  background: transparent;
  padding: 4px 10px;
  border-radius: 6px;
  font-size: 12px;
  color: var(--text-secondary);
  transition: background-color var(--transition-fast), color var(--transition-fast);
}

.channel-pill:hover {
  color: var(--text-primary);
}

.channel-pill.active {
  background: var(--bg-surface);
  color: var(--accent-primary);
  font-weight: 600;
  box-shadow: var(--shadow-sm);
}

.timeline-loading-hint {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: var(--text-muted);
}

.chat-timeline-wrap {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.chat-timeline {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 16px 24px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.load-older-wrap {
  display: flex;
  justify-content: center;
  padding-bottom: 4px;
}

.load-older-btn {
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-elevated);
}

.history-end-hint {
  font-size: 11.5px;
  color: var(--text-muted);
}

.date-separator {
  display: flex;
  justify-content: center;
  margin: 4px 0;
}

.date-pill {
  padding: 2px 10px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--text-muted);
  font-size: 11px;
}

.scroll-bottom-btn {
  position: absolute;
  right: 22px;
  bottom: 14px;
  z-index: 15;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 6px 12px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-strong);
  background: var(--bg-surface);
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 500;
  box-shadow: var(--shadow-md);
}

.scroll-bottom-btn.has-unread {
  border-color: var(--accent-primary);
  background: var(--accent-primary);
  color: #ffffff;
}

.empty-chat {
  margin: auto;
  text-align: center;
  max-width: 320px;
  color: var(--text-secondary);
}

.empty-icon {
  width: 48px;
  height: 48px;
  margin: 0 auto 12px;
  border-radius: 14px;
  background: var(--accent-soft);
  color: var(--accent-primary);
  display: flex;
  align-items: center;
  justify-content: center;
}

.empty-title {
  margin: 0 0 4px;
  font-size: 15px;
  font-weight: 600;
  color: var(--text-primary);
}

.empty-sub {
  margin: 0;
  font-size: 13px;
  color: var(--text-muted);
}

.message-row {
  display: flex;
  flex-direction: column;
  gap: 5px;
  max-width: 74%;
}

.row-in {
  align-self: flex-end;
  align-items: flex-end;
}

.row-out {
  align-self: flex-start;
  align-items: flex-start;
}

.message-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--text-muted);
  padding: 0 4px;
}

.sender-name {
  font-weight: 500;
  color: var(--text-secondary);
}

.channel-tag {
  padding: 1px 6px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  font-size: 10.5px;
}

.mood-tag {
  padding: 1px 6px;
  border-radius: var(--radius-pill);
  background: var(--accent-soft);
  color: var(--accent-primary);
  font-size: 10.5px;
}

.bubble-stack {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: 100%;
}

.row-in .bubble-stack {
  align-items: flex-end;
}

.row-out .bubble-stack {
  align-items: flex-start;
}

.chat-bubble {
  padding: 10px 14px;
  border-radius: 14px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
  box-shadow: var(--shadow-sm);
}

.bubble-out {
  background: var(--bubble-out-bg);
  border: 1px solid var(--border-subtle);
  color: var(--text-primary);
  border-top-left-radius: 4px;
}

.bubble-in {
  background: var(--bubble-in-bg);
  color: var(--bubble-in-text);
  border-top-right-radius: 4px;
}

.thinking-bubble {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

.typing-dots {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.typing-dots i {
  display: block;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--accent-primary);
  animation: pulse-dot 1.2s infinite ease-in-out;
}

.typing-dots i:nth-child(2) {
  animation-delay: 0.2s;
}

.typing-dots i:nth-child(3) {
  animation-delay: 0.4s;
}

.thinking-text {
  font-size: 12.5px;
  color: var(--text-muted);
}

.chat-footer {
  padding: 10px 20px 16px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.chat-error-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 10px;
  border-radius: var(--radius-sm);
  background: var(--status-danger-soft);
  color: var(--status-danger);
  font-size: 12.5px;
}

.sim-drawer {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.sim-toggle {
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 6px;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  font-size: 12px;
}

.sim-toggle:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.sim-panel {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.sim-scope {
  width: 140px;
  flex-shrink: 0;
}

.sim-field {
  width: 150px;
}

.sim-text-wrap {
  flex: 1;
}

.queue-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 6px 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
}

.queue-label {
  font-size: 11.5px;
  font-weight: 500;
  color: var(--accent-primary);
  flex-shrink: 0;
}

.queue-chips {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.queue-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 220px;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  font-size: 11.5px;
  color: var(--text-secondary);
}

.queue-chip-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.queue-chip-del {
  border: none;
  background: transparent;
  padding: 1px;
  display: inline-flex;
  color: var(--text-muted);
}

.queue-chip-del:hover {
  color: var(--status-danger);
}

.composer {
  display: flex;
  align-items: flex-end;
  gap: 10px;
}

.composer-input {
  flex: 1;
  resize: none;
  min-height: 44px;
  max-height: 140px;
  overflow-y: auto;
}

.send-btn {
  height: 42px;
  padding: 0 18px;
}

.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
}

.attachment-wrap {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.att-sticker-img {
  width: 128px;
  height: 128px;
  object-fit: contain;
  border-radius: 14px;
  background: var(--bg-surface-elevated);
  border: 1px solid var(--border-subtle);
  padding: 4px;
  cursor: zoom-in;
  box-shadow: var(--shadow-sm);
}

.att-photo-img {
  max-width: 260px;
  max-height: 260px;
  object-fit: cover;
  border-radius: 14px;
  border: 1px solid var(--border-subtle);
  cursor: zoom-in;
  box-shadow: var(--shadow-sm);
}

.att-footer {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.att-prompt {
  max-width: 200px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
  color: var(--text-muted);
}

.att-collect-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 11px;
  cursor: pointer;
}

.att-collect-btn:hover {
  border-color: var(--accent-primary);
  color: var(--accent-primary);
}

.media-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.media-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-elevated);
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
}

.media-chip:hover,
.media-chip.active {
  border-color: var(--accent-primary);
  color: var(--accent-primary);
}

.paste-hint {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--text-muted);
}

.sticker-popover {
  padding: 10px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-elevated);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.popover-head {
  display: flex;
  align-items: center;
  gap: 10px;
}

.popover-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
}

.popover-check {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: var(--text-secondary);
  cursor: pointer;
}

.popover-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(76px, 1fr));
  gap: 8px;
  max-height: 180px;
  overflow-y: auto;
}

.popover-sticker-btn {
  padding: 6px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  cursor: pointer;
}

.popover-sticker-btn:hover {
  border-color: var(--accent-primary);
}

.popover-sticker-btn img {
  width: 52px;
  height: 52px;
  object-fit: contain;
  border-radius: 6px;
  background: var(--bg-surface-elevated);
}

.popover-sticker-btn span {
  font-size: 11px;
  color: var(--text-secondary);
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.draw-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-elevated);
}

.draw-prompt-input {
  flex: 1;
}

.pending-image-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 10px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-elevated);
}

.pending-thumb {
  width: 44px;
  height: 44px;
  object-fit: cover;
  border-radius: 8px;
}

.pending-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin-right: auto;
}

.pending-name {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-primary);
}

.pending-tip {
  font-size: 11px;
  color: var(--text-muted);
}

.lightbox-backdrop {
  position: fixed;
  inset: 0;
  z-index: 90;
  background: rgba(15, 23, 42, 0.78);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
}

.lightbox-card {
  position: relative;
  max-width: 90vw;
  max-height: 88vh;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}

.lightbox-close {
  position: absolute;
  top: -12px;
  right: -12px;
  width: 32px;
  height: 32px;
  border-radius: 50%;
  border: 1px solid rgba(255, 255, 255, 0.2);
  background: rgba(15, 23, 42, 0.9);
  color: #f8fafc;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.lightbox-img {
  max-width: 84vw;
  max-height: 78vh;
  border-radius: 14px;
  object-fit: contain;
  background: #0f172a;
}

.lightbox-caption {
  font-size: 12.5px;
  color: #e2e8f0;
  text-align: center;
}
</style>
