# GeminiPet · 星汐

![Version](https://img.shields.io/badge/version-0.0.1-2563eb)
![Go](https://img.shields.io/badge/Go-%3E%3D1.24-00ADD8)
![Wails](https://img.shields.io/badge/Wails-v2.12-DF0000)
![Vue](https://img.shields.io/badge/Vue-3-42B883)
![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows-475569)

**GeminiPet · 星汐** 是一款基于 **Go + Wails v2 + Vue 3 + TypeScript** 构建的跨平台拟人 AI 桌面伴侣与 QQ 官方机器人控制台。

项目致力于打造拥有独立人格、昼夜作息、六维情绪波动、分人长期记忆与社交分寸感的桌面与 QQ 伴侣：文本与看图推理直接驱动本机 Antigravity CLI（`agy`）常驻 `stream-json` 会话以持续复用上下文缓存；AI 现画支持可选的 OpenAI 规范外置生图接口，未启用或未完整配置时自动回退至本机 `agy-cli`。

---

## 目录

- [核心特性](#核心特性)
- [技术栈](#技术栈)
- [目录结构](#目录结构)
- [快速开始](#快速开始)
- [QQ 官方机器人接入与认主](#qq-官方机器人接入与认主)
- [配置说明](#配置说明)
- [测试与跨平台打包](#测试与跨平台打包)
- [版本记录](#版本记录)
- [联系与反馈](#联系与反馈)

---

## 核心特性

### 1. 跨平台桌面控制台
- **六大功能视图**：单一主窗口集成「对话空间」「表情包」「人格与心情」「记忆档案」「自主与日记」「设置」（设置内含「连接与模型」「外置生图」「通用与外观」分区）。
- **原生体验细节**：支持 `system / light / dark` 三态外观切换、默认关闭窗口收起至程序坞或任务栏（`closeToTaskbar`）、单实例防重复拉起、中文输入法组合态防误触发送（`isComposing` 守卫）以及防打断智能滚动。
- **桌面与 QQ 跨端融合**：统一时间线支持按 `all / desktop / qq_c2c / qq_group` 过滤查看，桌面端与 QQ 对话共享连贯上下文，并内置本地「模拟 QQ 入站」联调条。

### 2. Antigravity CLI（`agy`）常驻流式大脑
- **长会话与缓存复用**：默认以 `agy --input-format stream-json --output-format stream-json --dangerously-skip-permissions --disable-slash-commands --sandbox` 常驻运行，结合增量提示词机制持续复用 Prefix Prompt Cache，同时兼容单轮 `-p` 兜底模式。
- **自动探测与自愈**：支持本机 `agy` 路径自动发现与登录态探测、清洗 ANSI 转义序列并按系列分级解析模型列表（离线/未登录自动回退）、支持超轮次/空闲自动轮转与进程崩溃自愈。
- **跨端静默拉起**：Windows 端通过系统进程创建标志静默启动子进程，避免后台推理时反复弹出空白命令行窗口。

### 3. 纯 Go QQ 官方机器人客户端
- **全流程协议实现**：基于标准库 `net/http` 与 `gorilla/websocket` 实现 `AppAccessToken` 获取与自动续期、生产/沙箱环境一键切换、`/gateway` 鉴权握手（`OP 10 Hello` -> `OP 2 Identify` -> `OP 0 READY/RESUMED`）、`OP 6 Resume` 断点续传与指数退避重连。
- **消息与配额治理**：支持 `C2C_MESSAGE_CREATE` 私聊与 `GROUP_AT_MESSAGE_CREATE` 群 `@` 消息解析（自动剥离 `@机器人` 前缀）；保守跟踪 **55 分钟被动回复窗口**与递增 `msg_seq`，避免重复回复序号冲突。
- **认主配对闭环**：内置一次性 6 位 `pair <CODE>` 认主机制（10 分钟有效），核销后自动绑定 `ownerOpenId`、写入私聊白名单，并将历史记录与档案自动合并归入统一主人档案。

### 4. 表情包、看图与双引擎 AI 现画
- **图文双向收发**：支持桌面端选图、剪贴板直接粘贴图片与 QQ 富媒体图片双向收发，入站图片自动安全校验（默认拦截回环/私网地址）与定时清理，出站图片自动按 QQ 限制压缩。
- **表情包管理**：内嵌 6 张星汐初始贴纸，支持本地导入自定义表情包、将聊天图片或 AI 现画一键收藏入库，以及一键发送至桌面或 QQ 主人。
- **双引擎生图与回退**：可在「设置 -> 外置生图」配置 OpenAI 规范 `/v1/images/generations` 接口（默认模型 `gpt-image-2.6`）；未启用或地址/模型不完整时自动回退至本机 `agy-cli`，并对非主人请求强制拦截无沙箱生图与路径越权。

### 5. 人格、六维心情、分人记忆与拟人节奏
- **原创角色卡与心情系统**：内置原创角色卡 `personas/xingxi.md`（首次启动自动释放，支持界面编辑），配备昼夜情绪基线、六维心情半衰期衰减与快捷互动（摸头 / 投喂 / 夸夸 / 休息）。
- **分人记忆隔离与好感曲线**：按 `personId` 严格隔离长期记忆与人物档案，独立维护 `-100..+100` 动态好感度与态度标签；融合中英文分词 BM25 检索、同类记忆冲突软取代及艾宾浩斯衰退巩固。
- **真人手机打字风格**：支持按情绪自然决定单条或 `|||` 气泡拆条与打字延迟模拟，自动剥离 Markdown 排版、舞台括号动作与 AI 客服套话；支持角色自主拒绝边界与 `<silence>` 沉默原因反馈。

### 6. 24 小时自主作息与安全边界
- **作息与日记**：内置北京时间（`Asia/Shanghai`）24 小时作息表与跨午夜免打扰时段（支持手动旁路），主观内心日记支持同日同时段去重、按日期折叠与分页浏览。
- **出站门闸与双账本隔离**：强制校验冷却期、每日上限及 QQ C2C 每自然月 4 条主动额度（命中 55 分钟被动窗口时优先复用且不扣月度额度）；主观日记（`diary.jsonl`）与机械审计日志（`autonomy_audit.jsonl`）严格分文件存储。
- **提示词防注入与密钥保护**：外部聊天内容统一包裹在 `<untrusted_chat_data>` 与 `<current_speaker>` 隔离标签内；配置文件采用 `0600` 权限原子落盘，前端仅接收脱敏后的密钥掩码状态。

---

## 技术栈

| 层级 | 技术选型 |
| :--- | :--- |
| 桌面容器与后端 | Go 1.24、Wails v2 (`v2.12.0`) |
| 前端界面 | Vue 3、TypeScript、Vite 6、pnpm |
| 文本与看图推理 | Antigravity CLI (`agy` stream-json 常驻协议) |
| 图片生成 | OpenAI 规范 `/v1/images/generations` / 本机 `agy-cli` 自动回退 |
| 即时通信协议 | QQ 开放平台官方机器人 REST API + WebSocket Gateway (`gorilla/websocket`) |
| 数据持久化 | 本机 JSON / JSONL 原子写入（`0600` 敏感配置权限控制） |

---

## 目录结构

```text
GeminiPet/
├── main.go                     # Wails v2 应用入口、单实例锁与窗口生命周期配置
├── app.go                      # 暴露给前端的 Wails IPC 绑定方法与媒体/事件桥接
├── wails.json                  # Wails 项目元信息、版本号与前后端构建配置
├── go.mod / go.sum             # Go 模块依赖声明
├── build/                      # macOS / Windows 打包清单与图标资源
├── personas/                   # 内嵌默认角色人格卡（xingxi.md）
├── stickers/                   # 内嵌 6 张星汐初始表情包贴纸
├── scripts/                    # 图标生成等辅助脚本
├── internal/
│   ├── fsutil/                 # 原子落盘与 UTC 时间戳规范化工具
│   ├── config/                 # 配置加载、0600 原子写入、热合并与密钥脱敏
│   ├── persona/                # 人格卡解析、六维心情存储与系统提示词构建
│   ├── memory/                 # 中英文分词、分人记忆隔离、动态好感与记忆巩固
│   ├── media/                  # 表情包库、入站清理、QQ 压缩与 OpenAI 生图客户端
│   ├── humanizer/              # 大脑 JSON 容错解析、气泡拆条与防穿帮清洗
│   ├── autonomy/               # 24h 作息评估、出站门闸配额与日记/审计账本
│   ├── brain/                  # agy CLI 探测、模型分级、常驻会话与跨端进程封装
│   ├── qq/                     # 纯 Go QQ 官方机器人 WebSocket + REST 客户端
│   └── hub/                    # 总控中枢（消息流水线、分人防抖、配对与事件推送）
└── frontend/
    └── src/
        ├── api/wails.ts        # Wails IPC 调用与事件订阅封装（含浏览器降级预览）
        ├── types/api.ts        # 与 Go 后端严格对齐的 TypeScript 类型契约
        ├── components/         # 统一内联 SVG 图标组件（Icons.vue）
        └── views/              # 对话空间、表情包、人格与心情、记忆档案、自主与日记、设置
```

---

## 快速开始

### 环境要求

- **Go** >= 1.24
- **Node.js** >= 20 与 **pnpm**
- **Wails CLI v2**（安装：`go install github.com/wailsapp/wails/v2/cmd/wails@latest`）
- **Antigravity CLI（`agy`）**：本机已完成安装并登录（程序启动后将自动探测 `PATH`、`~/.local/bin/agy`、`/opt/homebrew/bin/agy`、`/usr/local/bin/agy` 等常见路径，也可在设置中手动指定）

### 本地开发启动

```bash
# 1. 克隆仓库
git clone https://github.com/kong-hen/GeminiPet.git
cd GeminiPet

# 2. 安装前端依赖
cd frontend && pnpm install && cd ..

# 3. 启动 Wails 热重载开发模式
wails dev
```

启动后即可在桌面端「对话空间」直接与星汐对话、发送图片、使用表情包，并在「设置 -> 连接与模型」中检查 `agy` CLI 状态与切换模型。

---

## QQ 官方机器人接入与认主

1. 前往 QQ 开放平台创建机器人应用，获取 **AppID** 与 **AppSecret**。
2. 打开 GeminiPet，进入 **设置 -> 连接与模型**：
   - 填入 `AppID` 与 `AppSecret`（配置落盘权限为 `0600`，前端展示自动脱敏；后续编辑留空表示保留原密钥）。
   - 联调阶段可勾选 **沙箱环境**（`sandbox.api.sgroup.qq.com`）；正式上线后取消勾选切换至生产环境（`api.sgroup.qq.com`）。
   - 保存配置并点击 **连接**，待状态徽章变为「QQ 已连接」。
3. 点击 **生成配对码**，获取 10 分钟内有效的一次性 6 位大写口令（格式：`pair <CODE>`）。
4. 使用 QQ 私聊机器人（或通过「对话空间 -> 模拟 QQ 入站」测试栏）发送 `pair <CODE>`：
   - 核销成功后自动绑定 `ownerOpenId`、加入 `allowC2c` 白名单，并将该 QQ 身份合并到统一主人档案。
   - 确认联调无误后，前往 **设置 -> 通用与外观** 开启总开关并按需关闭试运行模式（`dryRun`）。

---

## 配置说明

### 数据存储路径

应用运行时产生的配置、记忆、日记、审计记录与本地媒体默认存放于系统用户配置目录的 `GeminiPet` 子目录中：

- **macOS**：`~/Library/Application Support/GeminiPet`
- **Windows**：`%AppData%\GeminiPet`
- **Linux**：`~/.config/GeminiPet`

如需隔离多套环境或自定义数据目录，可通过环境变量 `GEMINI_PET_DATA_DIR` 指定路径。

### 外置生图配置（可选）

在 **设置 -> 外置生图** 中启用并填写有效的 OpenAI 兼容 `BaseURL`（支持自动补齐 `/v1/images/generations`）与 `Model`（默认 `gpt-image-2.6`）后，AI 现画将优先调用该接口；若未开启或配置不完整，系统会自动回退使用本机 `agy-cli` 生图。

---

## 测试与跨平台打包

### 自动化测试与类型检查

```bash
# 运行全部 Go 单元测试
go test ./... -v

# 带竞态检测运行全部 Go 单元测试
go test -race -count=1 ./...

# 可选：拉起本机真实 agy 进行双轮流式与缓存复用联调测试
GEMINI_PET_LIVE_AGY=1 go test ./internal/brain -run TestLiveAgyStreamTwoTurns -v

# 前端 TypeScript 类型检查与生产构建
cd frontend && pnpm typecheck && pnpm build
```

### 桌面端打包

```bash
# 打包 macOS 原生 .app 应用（产物位于 build/bin/GeminiPet.app）
wails build

# 打包 Windows amd64 可执行文件（需在 Windows 或具备 mingw / WebView2 的交叉编译环境执行）
wails build -platform windows/amd64
```

---

## 版本记录

### v0.0.1
- 首个公开版本：完成 Go + Wails v2 + Vue 3 跨平台桌面伴侣主控制台与 6 大核心视图。
- 集成 Antigravity CLI（`agy`）常驻流式大脑、增量提示词、Windows 静默拉起及双引擎 AI 现画能力。
- 完成纯 Go QQ 官方机器人协议客户端、55 分钟被动回复窗口追踪与一次性 `pair` 认主配对。
- 内置星汐原创人格卡、六维心情系统、分人记忆隔离与好感度体系、24 小时作息与双层日记/审计账本。

---

## 联系与反馈

- **仓库地址**：https://github.com/kong-hen/GeminiPet
- **作者**：kong-hen
- **联系邮箱**：430656781@qq.com
