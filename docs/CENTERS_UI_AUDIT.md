# 四大媒体中心性能与美观度对比审计及四端共用 UI 重构报告

> 此文保留 PR #13 的设计背景。最新操作入口、测试范围和待办见[四中心实测对照](CENTERS_PARITY.md)。本文中的目标帧率和体验描述不构成四端设备验收。

- **审计日期**：2026-12-30
- **对照基线**：
  - **New（ChatGPT PR #10 / `main` `9428b06`）**：四端共用 React 19 + TypeScript + Vite + Go 内核（`Center.tsx` / `Cinema.tsx` / `Music.tsx` / `Books.tsx` / `Media.tsx`）
  - **Glass（`OpenListDrive-Glass` `5c914e6`）**：macOS SwiftUI（`CentersViews.swift` / `PhotosView.swift`）、iOS SwiftUI（`GlassUI.swift` / `CentersViews.swift`）、Android Jetpack Compose（`CentersScreens.kt`）、Windows WinUI 3（`PhotosPage.xaml` / `CinemaPage.xaml` / `MusicPage.xaml` / `BooksPage.xaml`）与 `design/liquid-glass-tokens.json`
- **设计标准**：`apple-design-skill`（Apple Human Interface Guidelines — Liquid Glass 功能层与纯色内容层分离、动态对比度、多端适配与无障碍回退）+ `ui-ux-pro-max`（WCAG ≥ 4.5:1 语义色板、零 Emoji 图标、60fps 虚拟化、键盘无障碍与组件复用）

---

## 一、New（ChatGPT 源）vs Glass 四大媒体中心深度对比与取舍

| 媒体中心 | New（PR #10 源）优势（保留） | New（PR #10 源）短板（去除） | Glass（旧四端）优势（吸纳） | Glass（旧四端）糟粕（摒弃） | 重构后的四端统一设计 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **时光相册** (`PhotoCenterView`) | `@tanstack/react-virtual` 等高行虚拟化、后端游标分页（万张仅渲染可视区 DOM）、`ResizeObserver` 滚动锚点不跳动、双指缩放、统一接管 OpenList 库与群晖 Photos | 仅按单日分组，缺少按月/按年切换与快速时间足迹定位；缩放控件用原生 `<input type="range">` 导致四端样式割裂；图片加载无骨架过渡易闪烁 | Windows/iOS/Immich 风格的**按日/按月/按年多粒度切换**、**月份足迹快捷跳条**、**右侧悬浮日期快拉条（Date Scrubber Rail）** | 四端各写一套原生列表，部分平台将全量照片数组驻留内存；直接对图片内容层叠加高开销模糊与多层阴影导致滑动掉帧 | 保留 New 的虚拟行布局 + 后端分页 + 双指缩放，叠加「按日/按月/按年」分段器、月份足迹芯片条、右侧悬浮年月快拉条、Radix 精密密度滑块与 Shimmer 骨架淡入 |
| **视界影院** (`CinemaCenterView` + `Cinema.tsx`) | 本地 NFO/海报侧车直出（个人视频零外查）、TMDB/Bangumi 刮削、剧集与命名计划、真实流式边扫边显 | **未虚拟化**（全量 `items.map` 渲染 DOM，片库破千即卡顿）；采用普通白底小卡片网格，缺乏影院视觉焦点；详情页仅为扁平表单，选集靠原生 `<select>` 下拉框 | Apple TV / Infuse 风格的 **Hero Spotlight 巨幅精选横幅**（海报柔焦延展 + 暗色渐变高对比遮罩 + 立即播放/详情双按钮）、**待看精选横滑货架**、海报与简介双栏详情页与可视化选集网格 | 四端实现参差不齐；卡片内嵌多重半透明玻璃层叠加，低端设备滚动重绘严重；未统一虚拟化与键盘聚焦 | 引入 Apple TV / Infuse 巨幅 Hero Spotlight + 待看横滑架 + **`@tanstack/react-virtual` 60fps 虚拟化 2:3 海报墙** + 双栏海报详情页与可视化集数网格（同时保留 `<select aria-label="选集">` 兼容无障碍与 E2E） |
| **音乐中心** (`MusicCenterView` + `Music.tsx`) | 单一队列与歌单接口、本地 LRC + 内嵌歌词 + 网易云/QQ/LRCLIB 双语歌词后端 | **未虚拟化**（全量渲染歌曲列表）；播放器直接裸露浏览器原生 `<audio controls>`（四端 WebView 丑陋且不统一）；歌词藏在弹窗里，无专辑/歌手分组浏览与播放动态指示 | Apple Music / BetterLyrics 风格的**左右分栏沉浸式光晕双语滚屏歌词舞台**、**专辑/歌手视图分组**、**自定义胶囊迷你播放器**、曲目高亮与动态均衡器跳动指示 | 原生各端音频控制栏交互不统一；旧版部分页面同时挂载多个播放器实例容易音频重叠 | **`@radix-ui/react-tabs` 四视图切换**（全部歌曲 / 沉浸歌词 / 专辑 / 歌手）+ **`@tanstack/react-virtual` 虚拟化曲目行** + 动态 EQ 指示 + **单一 `<audio>` 共享驱动的 Apple Music 悬浮迷你条**（Radix `MediaSlider` 统一进度拖动，彻底杜绝多音频重叠） |
| **图书中心** (`BooksCenterView` + `Books.tsx`) | 直接集成 Glass `foliate-js`（EPUB/MOBI/AZW3/KF8/FB2/CBZ 原版排版）、PDF.js 文本层与大纲、CFI 书签与轻量文本阅读器 | **未虚拟化**；无封面书籍全部呈现千篇一律的灰色方块，缺乏书架质感与格式快速筛选；纯文本阅读器仅单一底色 | Apple Books / Readest 风格的**精装布面书脊生成封面**（含装帧折痕、首字徽标、格式角标）、**格式分类筛选**、**多色纸张阅读主题**（纸白 / 羊皮纸 / 深墨） | 四端封面渲染与主题色不一致；旧版部分无封面卡片对比度不足 | **格式快速筛选分段器**（全部/电子书/PDF/漫画/文本）+ **`@tanstack/react-virtual` 虚拟化精装书架** + 6 套 WCAG AAA 级布面精装书脊（对比度 9.81:1–12.34:1）+ 三色持久纸张阅读主题 |
| **全局交互壳层** (`main.tsx` + `DesignPrimitives.tsx`) | 四端共用一套壳层、侧栏/底栏自适应、快捷键 `Ctrl+K` 搜索与完整无障碍语义 | 手写单条 `toast` 通知无堆叠/防误触；缺少全局跨中心快捷命令入口；原生滑块与分段按钮缺乏一致的触感过渡 | 玻璃导航栏、统一视觉层级与触感微动效 | 将 Liquid Glass 材质滥用于内容区与卡片内部；四端重复维护 token 文件 | 仅在顶栏/底栏/命令面板/悬浮迷你条使用 Liquid Glass；引入 **`sonner`** 堆叠通知、**`cmdk`** 快捷命令面板（`Cmd/Ctrl+J`，保留 `Cmd/Ctrl+K` 给文件搜索）、**`motion`** 弹簧选中胶囊与 **Radix UI** 原语 |

---

## 二、直接融入的成熟开源 UI 组件清单

严格遵守 `AGENTS.md` `4 组件复用规范，拒绝重复造轮子，全部采用生产级社区标准组件并锁定精确版本：

| 组件包 | 锁定版本 | 许可证 | 上游地址 | 在本项目的落地点与用途 | 替代的原手写实现与收益 | 回退边界 |
| :--- | :---: | :---: | :--- | :--- | :--- | :--- |
| **`sonner`** | `2.0.8` | MIT | [emilkowalski/sonner](https://github.com/emilkowalski/sonner) | [`main.tsx`](../frontend/src/main.tsx) `<Toaster />` + `sonnerToast` | 替代手写 `.toast` 浮层：原生支持堆叠、滑动关闭、浅/深色跟随与键盘无障碍 | 纯前端展示层，可随时切回纯 state 浮层 |
| **`cmdk`** | `1.1.1` | MIT | [pacocoursey/cmdk](https://github.com/pacocoursey/cmdk) | [`DesignPrimitives.tsx`](../frontend/src/components/DesignPrimitives.tsx) `CommandPalette` + [`main.tsx`](../frontend/src/main.tsx) `Cmd/Ctrl+J` | 引入 Raycast / Linear 级全局快捷命令面板：支持拼音/英文模糊跳转四大中心、系统页面、全站搜文件与外观切换 | 独立弹窗组件，关闭即零侵入，不占用原有 `Ctrl+K` |
| **`@radix-ui/react-slider`** | `1.7.3` | MIT | [radix-ui/primitives](https://github.com/radix-ui/primitives) | [`DesignPrimitives.tsx`](../frontend/src/components/DesignPrimitives.tsx) `MediaSlider`、[`Media.tsx`](../frontend/src/Media.tsx)、[`Music.tsx`](../frontend/src/Music.tsx)、[`MusicCenterView.tsx`](../frontend/src/centers/MusicCenterView.tsx)、[`Center.tsx`](../frontend/src/Center.tsx) | 替代跨 OS 外观割裂的原生 `<input type="range">` 与 `<audio controls>` 进度条，保证 Windows WebView2 / macOS WKWebView / Android WebView / iOS WKWebView 一致触控与键盘微调 | 标准 WAI-ARIA `role="slider"` 封装，可随时替换实现 |
| **`@radix-ui/react-tabs`** | `1.2.8` | MIT | [radix-ui/primitives](https://github.com/radix-ui/primitives) | [`DesignPrimitives.tsx`](../frontend/src/components/DesignPrimitives.tsx) `MediaTabs` / `MediaTabPanel`、[`MusicCenterView.tsx`](../frontend/src/centers/MusicCenterView.tsx) | 为音乐中心四视图提供完整 WAI-ARIA `tablist` / `tab` / `tabpanel` 语义与方向键漫游 | 纯 UI 原语，零后端耦合 |
| **`@tanstack/react-virtual`** | `3.15.4` | MIT | [TanStack/virtual](https://github.com/TanStack/virtual) | 扩展至全部四大中心：[`PhotoCenterView.tsx`](../frontend/src/centers/PhotoCenterView.tsx)、[`CinemaCenterView.tsx`](../frontend/src/centers/CinemaCenterView.tsx)、[`MusicCenterView.tsx`](../frontend/src/centers/MusicCenterView.tsx)、[`BooksCenterView.tsx`](../frontend/src/centers/BooksCenterView.tsx) | 统一通过 [`scrollOffsetIn`](../frontend/src/components/DesignPrimitives.tsx) 精确测量 `.scroll` 偏移量，消除影院/音乐/图书中心大库 DOM 膨胀，实现万项级 60fps 滚动 | 复用仓库既有依赖，零新增体积 |
| **`motion`** | `15.0.3` | MIT | [motiondivision/motion](https://github.com/motiondivision/motion) | [`DesignPrimitives.tsx`](../frontend/src/components/DesignPrimitives.tsx) `SegmentedControl` & `MediaTabs` 弹簧胶囊（`layoutId`） | 提供 Apple HIG 级连续弹簧过渡，并受全局 `prefers-reduced-motion` 自动收敛保护 | 复用仓库既有依赖 |
| **`lucide-react`** | `1.96.0` | ISC | [lucide-icons/lucide](https://github.com/lucide-icons/lucide) | 全站统一线性矢量图标，扫描验证 `frontend/src/` 内 Emoji 图标为 **0** | 杜绝跨平台 Emoji 字体差异，统一 1.65–1.8 线宽视觉语言 | 复用仓库既有依赖 |

---

## 三、Apple HIG 与 UI/UX Pro Max 合规与实测对比度

### 1. Apple Liquid Glass 分层与无障碍准则
- **导航与悬浮功能层（Liquid Glass）**：仅用于顶栏、移动端底栏、`cmdk` 命令面板、Apple Music 悬浮迷你条与右侧相册快拉浮标（`backdrop-filter: blur(...) saturate(...)` + 1px 顶部高光内边）。
- **内容层（纯实色高对比）**：相册网格、影院海报墙、音乐曲目行、精装书架与阅读器正文一律采用纯色/高对比底面，绝不在滚动内容卡片上堆叠玻璃模糊，既保证可读性又保障 4 端 WebView 滑动帧率。
- **系统无障碍自动回退（[`centers.css`](../frontend/src/centers.css)）**：完整支持 `prefers-reduced-transparency: reduce`（退化为纯实色高对比表面）、`prefers-contrast: more`（强化描边与边界线）与 `prefers-reduced-motion: reduce`（停用 Shimmer / EQ / 弹簧缩放动画）。

### 2. WCAG 2.1 色彩对比度实测（`apple-design-skill/scripts/contrast.mjs`）

| 语义角色 | 前景色 | 背景色 | 实测对比度 | 达标等级 |
| :--- | :---: | :---: | :---: | :---: |
| 时光相册主色（浅色 / 深色） | `#047857` / `#34d399` | `#ffffff` / `#0b0e14` | **5.48:1** / **10.05:1** | AA / AAA |
| 视界影院主色（浅色 / 深色） | `#5b42d6` / `#a78bfa` | `#ffffff` / `#0b0e14` | **6.57:1** / **7.10:1** | AA / AAA |
| 音乐中心主色（浅色 / 深色） | `#be123c` / `#fb7185` | `#ffffff` / `#0b0e14` | **6.29:1** / **7.18:1** | AA / AAA |
| 图书中心主色（浅色 / 深色） | `#b45309` / `#fbbf24` | `#ffffff` / `#0b0e14` | **5.02:1** / **11.57:1** | AA / AAA |
| 文本阅读器 · 羊皮纸主题 | `#3b2f21` | `#f6efe2` | **11.37:1** | AAA |
| 文本阅读器 · 深墨护眼主题 | `#e6e1d8` | `#161412` | **14.11:1** | AAA |
| 精装书脊 6 色板（海军蓝/墨绿/酒红/梅紫/琥珀/板岩） | `#ffffff` | `#1e3a5f` / `#1f4a3c` / `#5b2333` / `#3d2f5e` / `#5c3d1e` / `#2c3545` | **9.81:1 – 12.34:1** | AAA |

---

## 四、架构与回退说明

- **模块边界清晰**：四大媒体中心视图已解耦为独立模块 [`PhotoCenterView.tsx`](../frontend/src/centers/PhotoCenterView.tsx)、[`CinemaCenterView.tsx`](../frontend/src/centers/CinemaCenterView.tsx)、[`MusicCenterView.tsx`](../frontend/src/centers/MusicCenterView.tsx)、[`BooksCenterView.tsx`](../frontend/src/centers/BooksCenterView.tsx)，共享原语集中于 [`DesignPrimitives.tsx`](../frontend/src/components/DesignPrimitives.tsx)，样式集中于 [`centers.css`](../frontend/src/centers.css)，[`Center.tsx`](../frontend/src/Center.tsx) 保持轻量编排职责。
- **零后端破坏、零数据库迁移**：全部改造限定在四端共用前端展示层与既有后端接口契约之上，完整保留所有键盘快捷键、目录缓存、流式扫描、侧车规则与 E2E 选择器契约；若需回退，撤销本 PR 即可无损恢复，不影响任何已存 SQLite 数据。
- **验证边界诚实声明**：本轮通过 TypeScript 静态类型检查、Vite 生产打包、Go 后端全量测试、打包脚本单元测试与覆盖五大视口（`320×720` 至 `1920×1080`）的 Playwright 全量浏览器回归（含真实 OpenList 内核联调 CI）；Windows / macOS / Android / iOS 四端实体真机触控手感与 WebView GPU 实测帧率仍标注为待实机复核项。
