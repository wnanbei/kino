# Kino 产品与技术架构设计文档

> **项目定位**：Kino 是一款面向 Android 的极简、无干扰本地视频播放器，基于 `github.com/egoist/mygo` 纯 Go Native UI 技术栈构建。

---

## 1. 产品定位与极简设计原则

- **目标定位**：专注「本地视频播放」本身——冷启动极快、低内存、省电、手势跟手。采用纯 Go Native UI（`mygo/ui`，OpenGL ES GPU 原生绘制，零 WebView）。
- **明确不做的边界（反膨胀原则）**：
  - **绝不自动扫描全盘或全相册**：主库严格只展示用户手动添加的文件夹或相册；移除源即彻底清理该源在库中的索引记录。
  - **零网络干扰**：无推荐流、无账号系统、无云同步、无冗余 Tab 导航。
  - **零重型第三方编解码器捆绑**：依赖 Android 系统原生硬件解码（MP4 / MOV / M4V / 3GP / WebM 等常见本地格式），保持包体极小与低功耗。

---

## 2. 信息架构与界面设计

全应用仅包含 **2 个核心页面 + 轻量底部抽屉（Bottom Sheet）**：
- **外观与配色规范**：
  - 支持 **跟随系统（`system`，默认）/ 浅色（`light`）/ 深色（`dark`）** 三种模式（通过 `theme_mode` 持久化并联动 Android `DayNight` 启动页与系统状态栏图标反色）；
  - 深色库页：`#0E0E10` 背景 / `#18181B` 表面 / `#F4F4F5` 主文字 / `#FFFFFF` 强调色；
  - 浅色库页：`#F7F7F8` 背景 / `#FFFFFF` 表面 / `#111114` 主文字 / `#111114` 强调色；
  - 沉浸播放页始终保持纯黑画布 `#000000` 与半透明深色 HUD 浮层，确保观影对比度不受系统浅色模式干扰。

```text
┌─────────────────────────────────────────────┐
│  1. 媒体库页（Library View）                  │
│  [Kino]                        [+]   [设置]  │
│  ─────────────────────────────────────────  │
│  源筛选栏: [全部] [课程文件夹] [屏幕录制相册]   │
│  ─────────────────────────────────────────  │
│  视频网格 / 列表（虚拟化滚动）                 │
│  ┌───────────┐  ┌───────────┐               │
│  │  缩略图    │  │  缩略图    │  ← 底部 2dp   │
│  │     12:34 │  │     04:18 │    续播进度条  │
│  └───────────┘  └───────────┘               │
│  文件名.mp4      文件名2.mp4                  │
│  ─────────────────────────────────────────  │
│  [Mini Playing Bar] (仅后台播放返回库页时出现) │
└───────────────────┬─────────────────────────┘
                    │ 点击视频 / 点击 Mini Bar
                    ▼
┌─────────────────────────────────────────────┐
│  2. 沉浸播放页（Player View，全屏纯黑画布）    │
│  ┌─ 顶部 HUD（默认隐藏，单击呼出，3s 自动消退）─┐ │
│  │ [←]  视频标题.mp4         [比例] [倍速] [⚙]│ │
│  └────────────────────────────────────────┘ │
│                                             │
│   [ 左侧 35% ]  [ 中间 30% ]  [ 右侧 35% ]   │
│   双击回退 -Ns   双击播/停     双击快进 +Ns    │
│                                             │
│  │  ┌─ 底部 HUD ─────────────────────────────┐ │
│  │ 04:12 ──────●─────────────── 18:45     │ │
│  │ [顺序] [上一集]  [播放/暂停]  [下一集] [横屏]│ │
│  └────────────────────────────────────────┘ │
└─────────────────────────────────────────────┘
```

### 页面与抽屉流转
1. **媒体库页（`LibraryView`）**
   - **首次打开空状态**：居中极简提示文案 + 单一主按钮「添加文件夹或相册」。
   - **顶部栏**：应用名 `Kino`、添加源按钮 `[+]`、设置按钮 `[⚙]`。
   - **源筛选栏**：横向胶囊标签（`全部` + 各已添加源名称），支持长按或进入设置管理源。
   - **视频网格/列表**：虚拟化滚动，展示缩略图、时长角标、标题及底部 `2dp` 续播进度细条。
   - **Mini Playing Bar**：仅当视频在后台播放且用户停留在库页时于底部浮现，支持显示标题、播放/暂停、关闭与点击一键回到播放页。
2. **沉浸播放页（`PlayerView`）**
   - 默认纯黑全屏无遮挡，HUD 控制条默认隐藏；单击屏幕呼出 HUD，无操作 `3s` 后自动隐退。
   - 锁屏防误触按钮：开启后屏蔽单击/双击/拖拽，仅保留解锁悬浮提示。
3. **添加媒体源抽屉（Bottom Sheet）**
   - 仅两项入口：「选择本地文件夹」「从系统相册挑选」。
   - 选择「从系统相册挑选」时，弹出一次性相册列表勾选抽屉，仅将勾选的相册写入库。
4. **极简设置抽屉（Bottom Sheet）**
   - 外观主题（`跟随系统` / `浅色` / `深色`）
   - 双击快进/回退秒数（`5s / 10s / 15s / 30s`，默认 `10s`）
   - 后台播放开关（默认开启）
   - 双击中间区域切换播放/暂停开关（默认开启）
   - 管理已添加的源（查看状态、重新授权、移除）
5. **播放模式抽屉（Player HUD Bottom Sheet）**
   - 直接在播放页底部控制栏一键切换：**顺序播放**（默认）/ **单曲循环** / **随机播放**（不重复洗牌并支持按历史回溯上一集）/ **播完停止**。

---

## 3. 三大核心功能详细设计

### 3.1 手动精选媒体库（仅展示手动添加的文件夹或相册）

在 Android Scoped Storage 约束下，**文件夹**与**相册**采用两套合规的原生机制，且不申请高危权限 `MANAGE_EXTERNAL_STORAGE`：

| 源类型 | 底层 Android 机制 | 所需权限 | 隐私与边界保障 |
| :--- | :--- | :--- | :--- |
| **本地文件夹** (`folder`) | SAF `Intent.ACTION_OPEN_DOCUMENT_TREE` + `takePersistableUriPermission` | **无需存储权限**（系统按目录精准授权） | 重启后权限持久化；仅通过 `DocumentsContract` 查询该 `treeUri` 下的视频；默认不递归子目录，支持按源开启 `include_subfolders` |
| **系统相册** (`album`) | `MediaStore.Video.Media` 按 `BUCKET_ID` 聚合 | API 33+：`READ_MEDIA_VIDEO`（兼容 Android 14+ `READ_MEDIA_VISUAL_USER_SELECTED`）；API 26–32：`READ_EXTERNAL_STORAGE` | 点击「添加相册」时仅弹出**一次性相册挑选抽屉**；仅用户明确勾选的 `BUCKET_ID` 写入本地库，未勾选相册绝不展示、不入库 |

#### 关键工程细节
- **高性能目录扫描**：在原生侧避免慢速的 `DocumentFile.listFiles()`，直接使用 `DocumentsContract.buildChildDocumentsUriUsingTree` + `ContentResolver.query` 单次游标批量读取文件名、MIME 类型、文件大小与修改时间。
- **增量刷新与权限失效降级**：切回库页或下拉刷新时，按 `content_uri + modified_at + size_bytes` 做 Diff 增量更新；若外部删除了文件夹或撤销了 SAF 权限，该源标记为 `revoked`（「不可访问，点击重新授权或移除」），**不丢弃**已有的 `playback_state` 续播记录。
- **异步限流缩略图缓存**：原生侧通过 `ContentResolver.loadThumbnail`（API 29+）或 `MediaMetadataRetriever` 在后台有限并发池提取低分辨率 JPEG/WebP 缩略图，缓存在应用私有 `cacheDir/thumbs/` 目录，UI 列表直接读取本地缓存路径。

---

### 3.2 后台播放与系统媒体控制

后台播放的核心是**将播放内核与 Activity UI 生命周期彻底解耦**，并严格遵守 Android 14+ 前台服务（FGS）规范：

```text
[前台播放中] ──(按 Home / 锁屏 / 切其他 App: onStop)──▶ [后台音频播放态]
   │  • GPU Surface 绑定渲染视频帧                        │  • 自动 detach 视频 Surface（停止画面解码，极省电）
   │  • MediaPlaybackService 已在播放启动时预热为 FGS      │  • 音轨在 Foreground Service 中持续播放零断流
   │  • 保持屏幕常亮 (FLAG_KEEP_SCREEN_ON)               │  • 释放屏幕常亮，保持轻量 WAKE_LOCK
   │                                                     │  • 锁屏/通知栏展示标题、封面、进度条、播/停、快进退 ±Ns
   └───────────(点回 App 或点击通知栏: onStart)───────────┘
                 • 无缝 re-attach 视频 Surface，画面即刻对齐当前音频时间戳
```

#### 必须内置的系统级细节
1. **Android 14+ 前台服务规范**：
   - 清单声明 `FOREGROUND_SERVICE` + `FOREGROUND_SERVICE_MEDIA_PLAYBACK` 及 `<service android:foregroundServiceType="mediaPlayback" />`。
   - **在开始播放（前台态）时即启动并提升服务为前台服务**，而非等到 `onStop()` 才冷启动（避免 Android 14 抛出 `ForegroundServiceStartNotAllowedException`）。
2. **系统媒体控件（`MediaSession` / `mygo.NowPlaying`）**：
   - 同步视频标题、所属源名称、缩略图封面、总时长、当前进度与倍速。
   - 锁屏/通知栏/蓝牙耳机的 `Play / Pause / SeekTo / Rewind / FastForward / Next / Prev` 指令双向同步，其中快进/回退步长复用用户设置的双击秒数 `seek_step_sec`。
3. **音频焦点（AudioFocus）**：
   - 申请 `AUDIOFOCUS_GAIN`；来电或语音通话时自动暂停，短暂导航/提示音时闪避压低音量（Duck）。
4. **防外放意外（Becoming Noisy）**：
   - 监听 `AudioManager.ACTION_AUDIO_BECOMING_NOISY`，有线或蓝牙耳机断开瞬间立即暂停播放。
5. **通知权限（API 33+）**：
   - 首次开启播放前礼貌请求 `POST_NOTIFICATIONS` 以展示锁屏与通知栏媒体控制卡片；若用户拒绝则降级处理（不影响核心播放流程）。
6. **返回键路由（`ui.KeyBack`）**：
   - 抽屉打开 → 关闭抽屉；
   - 播放页 → 返回媒体库页（若仍在播放则保留后台服务与底部 Mini Playing Bar）；
   - 媒体库页 → 调用 `moveTaskToBack(true)` 退入后台继续播放。

---

### 3.3 双击左侧 / 右侧回退与快进特定秒数

双击交互的手感取决于**热区划分、单击/双击消歧、连续连击累加**与**防边缘误触**：

- **触控分区（以播放画布宽度 $W$ 为基准）**：
  - **边缘安全区**：最左/最右各保留 `24dp` 避让 Android 全面屏侧滑返回手势，上下避让系统栏安全区。
  - **左区 `[0, 0.35W]`**：双击回退 `-N` 秒。
  - **中区 `(0.35W, 0.65W)`**：双击切换「播放 / 暂停」（设置中可关）。
  - **右区 `[0.65W, W]`**：双击快进 `+N` 秒。
- **确定性手势状态机（纯 Go 实现，基于 `Element.Touches()`）**：
  - 核心参数：`doubleTapTimeout = 260ms`，`touchSlop = 16dp`（位移超限视为滑动或取消，不误判点击），`comboWindow = 750ms`，默认步长 `N = 10s`（可选 `5 / 10 / 15 / 30s`）。
  - **状态流转**：
    1. `Idle` → 单指抬起（`Tap 1`）→ 进入 `PendingSingleTap`（开启 `260ms` 计时器）。
    2. `260ms` 内无后续点击 → 触发 **单击（显示/隐藏 HUD 控制条）** → 回到 `Idle`。
    3. `260ms` 内同侧再次点击（`Tap 2`）→ 取消单击，**立即执行 `Seek(±N)`**，进入 **`SeekingCombo` 连击态**（开启 `750ms` 连击窗口）。
    4. **连击累加**：在 `SeekingCombo` 的 `750ms` 内，同侧**每再单击 1 次立刻直接再加减 `N` 秒**（无需重新双击），屏幕反馈平滑递增（如 `-10s` → `-20s` → `-30s`），并重置 `750ms` 窗口；若期间点击了异侧，则立即结束当前连击并按新方向重新计数。
    5. **边界钳制**：目标时间戳严格限制在 `[0, duration]` 范围内。
- **极简视觉反馈**：
  - 仅在触发侧半屏渲染低饱和半透明弧形涟漪（Ripple）+ 图标与累计秒数（如 `« 20s` / `20s »`），**不强制弹出底部进度条**，保持观影画面干净；仅当 HUD 本已显示时联动刷新进度条位置。

---

## 4. 基础播放器功能清单

| 模块 | 能力 |
| :--- | :--- |
| **播放与控制** | 播放/暂停、进度条拖拽（实时预览目标时间）、同源队列上一集/下一集、播放页直切播放模式（顺序播放/单曲循环/随机播放/播完停止） |
| **倍速与画面** | 倍速切换（`0.5x / 0.75x / 1.0x / 1.25x / 1.5x / 2.0x`）、画面比例（等比适应 `Contain` / 裁切铺满 `Cover`） |
| **方向与屏幕** | 一键手动切换横屏/竖屏、沉浸全屏（隐藏状态栏/导航栏）、前台播放自动屏幕常亮（`FLAG_KEEP_SCREEN_ON`）、轻量锁屏防误触按钮 |
| **记忆续播** | 自动记录上次观看位置（每 `3s` 防抖及暂停/Seek/退出时落库；开头 `< 5s` 或末尾剩余 `< 5s` 视为未看/已看完），库页缩略图底部显示进度细条 |
| **系统返回键** | 监听 `ui.KeyBack`：抽屉开则关抽屉 → 播放页退回库页 → 库页退后台（保活播放） |

---

## 5. MyGo + Android 技术架构与目录结构

采用三层分层架构：**90% 核心逻辑在纯 Go 层（可直接在 macOS 运行 `go test`）**，仅将 Android 平台强绑定能力收口到两个极薄的 Kotlin `MyGoPlugin` 中：

```text
┌──────────────────────────────────────────────────────────┐
│  UI Layer (纯 Go: github.com/egoist/mygo/ui)              │
│  • LibraryView (虚拟化网格/源筛选/空状态/MiniBar)           │
│  • PlayerView (视频画布/GestureRecognizer/Ripple/HUD)     │
│  • Sheets (添加源抽屉/相册勾选抽屉/极简设置抽屉)            │
├──────────────────────────────────────────────────────────┤
│  Core Domain Layer (纯 Go，平台无关，完整单元测试)          │
│  • internal/library  源管理、增量 Diff 扫描、队列排序       │
│  • internal/player   播放状态机、双击连击计算、续播防抖     │
│  • internal/store    SQLite 封装 (Android: androidstore / 桌面: mygo sqlite) │
├──────────────────────────────────────────────────────────┤
│  Platform Bridge Layer (MyGo Mobile Plugins: Kotlin)     │
│  • plugins/androidstore    Android 原生 SQLiteDatabase   │
│  • plugins/androidmedia    SAF 目录/MediaStore 相册/缩略图 │
│                            屏幕方向/常亮/沉浸栏/运行时权限 │
│  • plugins/androidplayback 前台保活 Service / MediaSession│
│                            AudioFocus / 拔耳机暂停 / 解码  │
└──────────────────────────────────────────────────────────┘
```

### 建议目录结构

```text
kino/
├── docs/
│   └── DESIGN.md                   # 本文档
├── assets/                       # 应用图标（icon.png / icon-foreground.png / icon.svg）
├── mygo.json                       # 应用配置（android minSdk=26, adaptiveIcon 等）
├── go.mod
├── main.go                         # MyGo App 入口、生命周期与 ui.KeyBack 路由
├── internal/
│   ├── store/                      # SQLite schema、driver_android/other 与 CRUD
│   ├── library/                    # 媒体源管理、视频扫描 diff、播放队列
│   ├── player/                     # 播放控制器、PlaybackBackend 接口、双击手势状态机（含单测）
│   └── ui/
│       ├── theme/                  # 极简深色配色、字号、间距常量
│       ├── library/                # 媒体库视图、源筛选、Mini Playing Bar、添加源抽屉
│       └── player/                 # 播放页画布、双击涟漪动画、HUD 控件、设置抽屉
└── plugins/
    ├── androidstore/               # mygo-plugin.json + Go 封装 + android/*.kt (原生 SQLiteDatabase)
    ├── androidmedia/               # mygo-plugin.json + Go 封装 + android/*.kt (SAF/MediaStore/缩略图/窗口)
    └── androidplayback/            # mygo-plugin.json + Go 封装 + android/*.kt (FGS/MediaSession/解码桥接)
```

### 播放引擎集成策略（`player.PlaybackBackend`）— Phase 0 已锁定路径 A

在 Go 层抽象统一接口 `player.PlaybackBackend`（`Open(uri)`, `Play()`, `Pause()`, `Seek(d)`, `SetRate(r)`, `SetVolume(v)`, `Position()`, `Duration()`, `OnBackground()`, `OnForeground()`, `Close()`）。经 Phase 0 对 `github.com/egoist/mygo@v0.11.1` 源码探针验证：

- `mygo/ui/video`（`ui/video/other.go`）与 `mygo.NowPlaying`（`nowplaying_other.go`）在 Android 上均为空实现 / 返回 `ErrUnsupported`；
- MyGo 官方移动端视频嵌入机制（见 `plugins/videoplayer` 与 `internal/mobile/android/.../SurfaceWindow.kt`）采用 **`mygo-plugin.json`**（`mobile.android.{sources, class, permissions, dependencies, application}`）+ **`PluginHost.registerView(...)`**（将原生 `TextureView` 宿主在半透明 Go GPU `SurfaceView` 下层，并通过 `ui.WebView(c, view).Fill()` 渲染，上层 Go HUD 与 `Element.Touches()` 手势直接叠加其上）；
- 数据持久化方面，由于 `mygo@v0.11.1` 的 `plugins/sqlite`（`sqlitecore/kotlin`）在 Gradle 9.1 下直接引用只读 Go 模块缓存路径会触发不可写报错，因此在 `internal/store` 中通过构建标签分离：`//go:build android` 走轻量原生桥接 `plugins/androidstore`（调用 Android 内置 `android.database.sqlite.SQLiteDatabase`，零 CMake/amalgamation 依赖），`//go:build !android` 保留 `mygo/plugins/sqlite` 与 `MemoryStore`。

因此锁定 **路径 A（AndroidX Media3 原生插件）**：
- `plugins/androidplayback` 基于 **AndroidX Media3（`media3-exoplayer` + `media3-session`）** 构建 `MediaSessionService`（`FOREGROUND_SERVICE_MEDIA_PLAYBACK`），原生读取 SAF / MediaStore 的 `content://` URI，实现硬件解码、倍速、精准 Seek、后台 detach Surface 纯音频保活、锁屏通知栏控制与音频焦点管理；
- 通过 `PluginHost.registerView("kinoplayer", ...)` 注册 `TextureView` 渲染视频画面，上层 Go UI 与手势逻辑完全保持平台无关与 `go test` 可测性。

---

## 6. 数据模型设计（SQLite Schema）

在 Go 层 `internal/store` 统一管理 Schema 与 SQL 查询（Android 经 `plugins/androidstore` 调用系统 `SQLiteDatabase`，桌面端经 `mygo/plugins/sqlite`），共 4 张极简表：

```sql
CREATE TABLE IF NOT EXISTS sources (
    id                 TEXT PRIMARY KEY,
    kind               TEXT NOT NULL CHECK (kind IN ('folder', 'album')),
    uri_or_bucket      TEXT NOT NULL UNIQUE,
    display_name       TEXT NOT NULL,
    include_subfolders INTEGER NOT NULL DEFAULT 0,
    sort_order         INTEGER NOT NULL DEFAULT 0,
    status             TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok', 'revoked')),
    added_at           INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS videos (
    id           TEXT PRIMARY KEY,
    source_id    TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    content_uri  TEXT NOT NULL UNIQUE,
    title        TEXT NOT NULL,
    duration_ms  INTEGER NOT NULL DEFAULT 0,
    width        INTEGER NOT NULL DEFAULT 0,
    height       INTEGER NOT NULL DEFAULT 0,
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    modified_at  INTEGER NOT NULL DEFAULT 0,
    thumb_path   TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_videos_source_id ON videos(source_id);

CREATE TABLE IF NOT EXISTS playback_state (
    content_uri    TEXT PRIMARY KEY,
    position_ms    INTEGER NOT NULL DEFAULT 0,
    duration_ms    INTEGER NOT NULL DEFAULT 0,
    last_played_at INTEGER NOT NULL DEFAULT 0,
    completed      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS preferences (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
-- 默认键值：
-- seek_step_sec = "10"
-- background_play = "true"
-- center_double_tap_toggle = "true"
-- default_rate = "1.0"
-- end_behavior = "next"    -- next | loop | shuffle | stop
-- theme_mode = "system"    -- system | light | dark
```

---

## 7. 工具链要求与关键技术风险

### 7.1 Go 工具链（Phase 0 已验证）
- `github.com/egoist/mygo@v0.11.1` 要求 **Go 1.27.3+**。
- 本机实际环境未检测到 `goenv`，当前使用 Homebrew Go（`/opt/homebrew/bin/go`），已通过 Go Toolchain 自动升级并在 `go.mod` 锁定为 **`go 1.27.3`**（`go1.27.3 darwin/arm64`）；`go mod tidy` 与 `go build ./...` 均已验证通过。

### 7.2 Android 工具链（已安装并验证通过）
- **JDK**：OpenJDK `21.0.13.1`（`/opt/homebrew/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home`）
- **Android SDK**（`/Users/wnanbei/Library/Android/sdk`）：
  - `platforms;android-36`（API 36）
  - `build-tools;36.1.0`
  - `platform-tools`（`adb` 1.0.41 / 37.0.3）
  - `ndk;28.2.13676358`（NDK r28，默认支持 16 KB 页对齐）
  - `cmake;3.31.6`
  - `cmdline-tools;latest`
- **环境变量**：已在 `~/.zshrc` 持久化 `JAVA_HOME`、`ANDROID_HOME` 与 `PATH`。
- **构建验证**：`mygo doctor` 检查全部通过（`android`、`adb`、`ndk`、`jdk`）；已通过 `mygo build -debug -platform android/arm64` 成功打包最小调试版 APK（`build/android/kino-0.1.0.apk` 13.6 MB、`build/android/kino-0.1.0.aab` 7.1 MB）。当前本机未连接真机或创建模拟器 AVD（运行调试前可连接真机 USB 调试或安装 Android Emulator）。

### 7.3 关键技术风险与后续真机必查项
1. **`PluginView` 上层透明 Go 手势层触控穿透**：验证 `SurfaceWindow.kt` 中 `ui.WebView` 覆盖透明 Go 手势盒时，`Element.Touches()` 能否稳定拦截单击/双击而不被下层原生视图抢占。
2. **Android 14+ FGS 启动时机限制**：必须在播放开始（前台态）即完成前台服务提升，禁止延迟到退后台回调时再冷启动。
3. **部分照片/视频访问权限兼容**：验证 Android 14+ 用户选择「仅允许访问部分视频」时，已添加相册与未授权视频的边界表现与重新授权提示。
4. **SAF 大目录扫描性能**：确保全部采用 `DocumentsContract` 游标批量查询，避免 `DocumentFile.listFiles()` 导致的卡顿。

---

## 8. 分阶段开发路线图与验收标准

| 阶段 | 核心交付物 | 验收标准 |
| :--- | :--- | :--- |
| **Phase 0（已完成）**<br>环境打通与技术探针 | 对齐 Go 1.27.3、安装配置 OpenJDK 21 + Android SDK/NDK/CMake、初始化 MyGo 项目与 `plugin.json` 探针 | 已成功编译最小 `android/arm64` 调试 APK（`build/android/kino-0.1.0.apk`）；实测锁定 `PlaybackBackend` 采用路径 A |
| **Phase 1（已完成）**<br>精选媒体库 MVP | `internal/store`（含 `plugins/androidstore`）、`internal/library`、`plugins/androidmedia`（SAF + MediaStore + 缩略图缓存）、`internal/ui/library` | `go test ./...`、宿主编译与 `android/arm64` 调试 APK（`build/android/kino-0.1.0.apk`）均已验证通过；仅展示手动添加的文件夹/相册，支持增量 Diff、失效提示与移除级联清理 |
| **Phase 2（已完成）**<br>极简播放器与双击手势 | `internal/player`（`GestureRecognizer` + `Controller` 及单测）、`internal/ui/player`、`plugins/androidmedia` 窗口控制 | 单击显隐 HUD、左右双击快进退 `N` 秒及连续连击累加、中间双击播/停、边缘防误触、锁屏防误触、倍速/比例/横竖屏与记忆续播均通过 `-race` 单测与 `ui.Tester` 验证 |
| **Phase 3（已完成）**<br>后台播放与系统媒体控制 | `plugins/androidplayback`（Media3 `ExoPlayer` + `MediaSessionService` + `KinoVideoTextureView`）、库页 `MiniPlayingBar` | 起播预热前台服务、切后台 detach 视频 Surface 保活音频、锁屏/通知栏 `MediaSession` 控制与封面元数据、音频焦点、拔耳机自动暂停、通知栏跳回播放页与库页 `MiniPlayingBar` |
| **Phase 4（已完成）**<br>全量验证、真机实测与体验打磨 | `go vet ./...`、`go test -race ./...`、`mygo build`、USB 真机安装（OnePlus 8T / Android 14）、浅/深色跟随系统主题、播放页直切播放模式、自适应图标（`assets/icon*`） | 全部 Go 单测与无头 UI 测试零竞态通过；APK 已安装至 OnePlus 8T（`arm64-v8a` / SDK 34，macOS 上使用 `ADB_LIBUSB=1` 稳定连接）并实测运行正常 |

---

## 9. 开发完成与构建运行指南

```bash
# 1. 运行全量 Go 单元测试与无头 UI 测试（含竞态检测）
go test -race -count=1 -v ./...

# 2. 构建 Android arm64 正式版 APK（关闭开发调试开销以保证 120Hz 动画流畅度）
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 build -platform android/arm64

# 3. 连接真机（开启 USB 调试）或启动模拟器后安装运行
adb install -r build/android/kino-0.1.0.apk
```
