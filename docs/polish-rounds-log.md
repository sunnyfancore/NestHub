# NestHub 全栈 12 轮三方会审精调台账

- **协作模式**：三方会审连续推进（**Gemini** 统筹实施 + **Claude Opus 5.5** 架构/审美/前端深挖 + **GPT 6.3 Astra** 边界/后端/交互/测试审查）
- **启动时间**：2026-12-13
- **覆盖范围**：后端 (`src/NestHub.Api`) + 前端门户与后台 (`src/NestHub.Web`) + Chrome 扩展 (`extensions/nesthub`) + 测试与打包 (`tests/`、`extensions/tests/`、`Dockerfile`、`.github/workflows/`)

## 轮次总览

| 轮次 | 主题 | 状态 | 核心交付 |
|---|---|---|---|
| R0 | 经典大气门户重塑 + 后台全端移动端改造 | ✅ 已完成 | 恢复 `default2` 经典工程网格/悬浮侧栏/Hero大搜索、11套皮肤同步、后台底部导航 + Bottom Sheet + 13页移动端重构；`vue-tsc -b && vite build` 0报错通过 |
| R1 | Chrome 插件新标签页误劫持与重定向/新窗口 Bug 根治 | ✅ 已完成 | 严格白名单（永久排除 `about:blank`、`openerTabId`、非 normal 窗口），拆分 `onStartup` 与 `windows.onCreated`，内存热缓存 + 26/26 回归测试通过 |
| R2 | Chrome 插件自动获取登录态与无感鉴权 | ✅ 已完成 | 结构化会话模型（无明文缓存/一次性浮窗 Nonce）、打开自动连接、`401`/匿名降级静默续期、`site-sync.js` 登录登出实时同步；81/81 测试通过 |
| R3 | Chrome 插件视觉与交互现代风精雕 | ✅ 已完成 | 11 套主题与 Portal `palettes.css` 完全对齐、收藏前查重、`Ctrl/Cmd+Enter` 快捷提交、低饱和状态胶囊、浮窗精修 + 扩展升至 `1.5.0`；91/91 单元测试 + 无头 Edge 全主题布局实测通过 |
| R4 | 打开浏览器与导航页「慢半拍」全链路冷启动优化 | ✅ 已完成 | 后端门户快照内存缓存+请求合并+7写入服务主动失效+弱 ETag/304+`Server-Timing`+公共门户 Brotli(-78.1%)；前端纯 JS SHA-256 解封局域网 HTTP 登录态缓存、7天续期解耦首屏、条件 304、120ms 延迟内容骨架与入口提前预加载 |
| R5 | 后端 API 架构、查询性能与健壮性精调 | ✅ 已完成 | 点击计数租户隔离、账号禁用/改密 `TokenVersion` JWT 即时撤销、重置令牌哈希+事务原子消费+限流、5 项索引、超管/导入事务、局部列更新去 `SetSource` 覆盖、`FontIcon` 列表/导出补齐、Logo 魔数与 SVG 脚本过滤、分享树查表优化；`dotnet build` 0 告警、SmokeTests 11/11 通过 |
| R6 | 门户首页审美与 11 套主题全端精雕 | ✅ 已完成 | 手机无 Dock 顶栏精简、青柠与深色侧栏全项高对比度（5.55–11.03:1）、`--ui-accent-ink` 弹窗可读性、卡片箭头绝对定位与触控菜单、11 套皮肤微瑕统一精修 |
| R7 | 门户核心交互、搜索流、图标与触控精调 | ✅ 已完成 | 父分类直属链接标签、置顶优先排序、禁止二级降级、纯本地离线 SVG 二维码（90组矩阵校验）、严格白名单页脚消毒、拖拽并发保护与回滚、会话切换清理弹窗、`siteIcons.ts` IPv6 修正与 4 弹窗细节打磨 |
| R8 | 后台工作台（内容与外观 7 页）桌面+移动端精调 | ✅ 已完成 | 补齐 `AdminLinksView` `fontIcon` 读写、`AdminSiteView` Logo 快照同步与互斥、`AdminShareView` 拒纯空格密码、`AdminThemesView` 移动底部保存栏与并发锁、`AdminImportView` 并发/结果重置、`AdminCategoriesView` 键盘 ↑/↓ 排序与 `AdminDashboardView` 失败态 |
| R9 | 后台工作台（系统与安全 6 页）及登录/分享页精调 | ✅ 已完成 | `AdminTransitionView`/`AdminSecurityView` 加载失败禁保存与重试、`AdminTenantsView` 6–100 密码校验、`AdminApiView` 同步 v1.5.0 与 `targetTenantId`、`AdminUpdatesView` 状态清理、`LoginView` 安全回跳、`ResetPassword`/`ShareView` 反馈、核心无障碍焦点修复 |
| R10 | 全栈安全性、a11y、对比度与边界异常专项审查 | ✅ 已完成 | 跨 R5/R6/R7/R9 落地：JWT `TokenVersion` 撤销、点击隔离、Logo 魔数/SVG 过滤、本地离线二维码、白名单页脚消毒、`UiInput` 键盘 Tab、Reka 弹窗与抽屉焦点回归、全 11 主题对比度 ≥4.5:1 |
| R11 | 自动化测试、构建产物与 CI/CD 链路加固 | ✅ 已完成 | CI 新增 Node 24 与 91 项 Chrome 插件单元测试、校验 `site-sync.js` 与 `manifest 1.5.0`、验证前端入口 JS 与 `/api/portal` ETag/`Server-Timing`、打包前清理旧 `wwwroot` 防残留、`package-application.py` 校验扩展归档与前端入口、`app-launcher.sh` 增加前端挂载节点健康检查 |
| R12 | 全量终审、死代码清理与发布级验收 | ✅ 已完成 | Claude Opus 5.5（前端+扩展 `PASS`）+ GPT 6.3 Astra（后端+CI 4 项 P1 全修复）三方联合签核；前端+后端+扩展全量回归 100% 通过 |

---

## R0 · 经典大气门户重塑 + 后台全端移动端改造（已完成）
- **三方参与**：
  - **Claude Opus 5.5**：重塑 14 个门户核心样式与 11 套皮肤（恢复 `default2` 工程网格、悬浮圆角侧栏、白色立体分类面板、居中 54px Hero 搜索）+ 重构后台 7 个内容与设计视图移动端。
  - **GPT 6.3 Astra**：产出经典比例/响应/交互评审清单 + 重构后台 6 个系统/安全视图与登录/找回密码页移动端（实测 58 个多断点场景零横向溢出）。
  - **Gemini**：合入门户 P0/P1 交互与移动端修复（`PortalView.vue`、`PortalSiteIcon.vue`、`siteIcons.ts`、`cards.css`、`responsive.css`、`index.html`、`registry.ts`），完成 `AdminLayout.vue` 移动端底部导航栏与 `UiDialog.vue` 底部抽屉（Bottom Sheet）。
- **验证结果**：`vue-tsc -b && vite build` 2.10s 通过（0 报错、0 警告）；首屏门户 CSS `~15.8 kB gzip`，Tailwind/Reka 零侵入首屏；`git diff --check` 通过。

---

## R1 · Chrome 插件新标签页误劫持与重定向/新窗口 Bug 根治（已完成）
- **三方参与**：
  - **GPT 6.3 Astra**：内存模拟复现 8 类误拦截/启动竞态并制定严格白名单、二次核验、启动拆解及 16 组回归用例规格。
  - **Claude Opus 5.5**：重构 `extensions/nesthub/background.js`（永久排除 `about:blank` / `openerTabId` / 非 normal 窗口，拆分 `onStartup` 与 `windows.onCreated`，增加按 tab 排队锁、跳转前 `tabs.get` 二次核验、不抢焦点、版本号内存热缓存）并新增 16 组回归测试 + 14 项变异反向验证。
  - **Gemini**：定位初始根因、逐行代码复核与全套 `extensions/tests/` 验证。
- **验证结果**：`background.test.cjs` **26/26 通过**，`popup.test.cjs` **20/20 通过**（合计 46/46 通过、0 失败）。

---

## R2 · Chrome 插件自动获取登录态与无感鉴权（已完成）
- **三方参与**：
  - **GPT 6.3 Astra**：产出 R2 架构与安全边界设计（`Connection` 模型、Flow A/B/C、同源隔离、`categoryCache` 去明文、一次性浮窗 Nonce）。
  - **Gemini**：在 `src/NestHub.Web/src/stores/auth.ts` 接入无令牌 `nesthub-auth-changed` 事件并做全量验证。
  - **Claude Opus 5.5**：落地 `extensions/nesthub/background.js`、`site-sync.js`、`popup.js`、`popup.html`，并扩展至 81 项完整回归测试。
- **验证结果**：`background.test.cjs` **45/45 通过**，`popup.test.cjs` **36/36 通过**（合计 81/81 通过、0 失败）；`vue-tsc` 通过。

---

## R3 · Chrome 插件视觉与交互现代风精雕（已完成）
- **三方参与**：
  - **GPT 6.3 Astra**：逐套核对 Portal `palettes.css` 精确色板与对比度（`default2` `#4353e8`、青柠 `#c9f36b`/`#3d6619`/`#1f2b14` 等）、定义查重/快捷提交/状态胶囊/浮窗规格。
  - **Claude Opus 5.5**：重构 `themes.css` / `popup.css` / `popup.html` / `popup.js` / `floating.js`，新增嵌套分类+近期收藏查重、`Ctrl/Cmd+Enter` 快捷提交、连接状态胶囊、暗色浮窗防白闪与 `Escape` 焦点回归，并用无头 Edge 实测全 11 套主题 380×600 零溢出。
  - **Gemini**：升级 `manifest.json` 至 `1.5.0`，运行全量扩展回归测试并审查提交。
- **验证结果**：`background.test.cjs` **45/45** + `popup.test.cjs` **46/46**（合计 **91/91 通过、0 失败**），无头 Edge 全 11 主题 3 面板布局实测通过。

---

## R4 · 打开浏览器与导航页「慢半拍」全链路冷启动优化（已完成）
- **三方参与**：
  - **GPT 6.3 Astra**：先产出全链路冷启动瓶颈排名，再落地后端 `PortalCacheService`（多租户/鉴权隔离、并发请求合并、7 大写入服务主动失效）、弱 ETag + `If-None-Match` 304、`Server-Timing`、匿名公共门户 Brotli/Gzip 压缩（体积减少 78.1%/72.6%）、扩充 SmokeTests 至 10/10。
  - **Claude Opus 5.5**：落地前端纯 JS SHA-256（解封局域网 HTTP 登录态缓存）、7 天主动续期与首屏解耦、缓存单次读取与绘制后异步落盘、`fetchPortalConditional` 304、120ms 延迟内容骨架屏、入口 `/` 提前预取与延迟 Sortable 初始化。
  - **Gemini**：统筹前后端 ETag/304 协议对齐并执行全栈联合构建与冒烟测试验证。
- **验证结果**：`vue-tsc -b && vite build` 0 报错、`dotnet build NestHub.sln` 0 告警、`NestHub.SmokeTests` 10/10 全部通过；11 并发冷请求合并为单轮 4 SQL、缓存命中 0 SQL。

---

## R5 · 后端 API 架构、查询性能与健壮性精调（已完成）
- **三方参与**：
  - **GPT 6.3 Astra**：落地点击统计租户隔离、搜索联表投影+取消、`TokenVersion` 实体与 JWT 撤销缓存、密码重置 SHA-256 摘要+事务单次消费+登录/重置限流、5 个非唯一 FreeSql 索引、超管事务、更新服务异常/代理加固及 SmokeTests 扩充至 11 项。
  - **Claude Opus 5.5**：落地 `AdminService` `FontIcon` 补全+完整备份导出+导入事务、`CategoryService`/`FolderService` 删除与二级约束统一+DB 分组统计、`NavigationLinkService`/`BookmarkService`/`SiteSettingService` 全量局部列更新与原子点击、`SiteController` Logo 魔数/SVG 安全过滤与先写后删、`ShareService` 空格密码拒绝+字典查找表优化（40 项 SQLite 针对性校验全部通过）。
  - **Gemini**：补齐 `AdminDtos.cs` 字段与校验、在 `JwtTokenService.cs` 签发 `tv` 声明并完成全量构建与冒烟测试验证。
- **验证结果**：`dotnet build NestHub.sln` **0 警告 0 错误**，`NestHub.SmokeTests` **11/11 全部通过**。

---

## R6 + R7 · 门户 11 套主题视觉精雕 + 交互/离线二维码/安全页脚/弹窗深调（已完成）
- **三方参与**：
  - **Claude Opus 5.5 (R6)**：精修 17 个核心与主题皮肤 CSS 文件：无 Dock 手机顶栏防溢出、青柠抽屉悬停对比度 1.17→9.65:1、深色侧栏专用 `--nh-sidebar-danger`/`--nh-sidebar-focus`（5.55–11.03:1）、`--ui-accent-ink`、卡片箭头绝对定位、流光/纸笺/樱糖/青柠/网址簿/效率台/起始页全套精修，28 文件 lightningcss 零报错。
  - **GPT 6.3 Astra (R7)**：修复父分类直属链接消失、置顶链接排序、禁止二级降级、新增纯本地离线 `qrcode.ts`（90 组矩阵验证）与严格白名单 `sanitizeHtml.ts`、拖拽并发保护与回滚、移动端触控菜单与访客右键修复、会话切换清空弹窗、`siteIcons.ts` IPv6 正则与 `PortalSiteIcon` 状态修复、4 个弹窗细节打磨。
  - **Gemini**：联合审查 R6 CSS 与 R7 Vue/TS 契合度并执行全量 `vue-tsc -b && vite build` 验证。
- **验证结果**：`vue-tsc -b && vite build` 0 报错 0 警告；90 组离线二维码矩阵比对通过。

---

## R8 + R9 + R10 · 后台全 13 页深度精调 + 认证/分享页 + 核心安全与无障碍（已完成）
- **三方参与**：
  - **Claude Opus 5.5 (R8)**：精修 7 个内容与外观后台页 + `models.ts`（`fontIcon` 防丢、Logo 快照同步与互斥、拒纯空格分享密码、主题移动底部保存栏与并发锁、导入并发与失败提示、分类 ↑/↓ 键盘排序、概览失败态 `—` 占位与重试）。
  - **GPT 6.3 Astra (R9+R10a)**：精修 6 个系统/安全后台页 + 登录/找回密码/分享页 + 路由与无障碍组件（加载失败禁保存防覆盖 SMTP/过滤页、6–100 密码校验、API 指引同步插件 v1.5.0 与 `targetTenantId`、更新页残留状态清理、安全登录回跳、条件式重置文案、分享密码内联错误、`UiInput` 移除 `tabindex="-1"`、`useSidebarKeyboard` 识别 Reka 弹窗、`AdminLayout` 抽屉焦点精确回归）。
  - **Gemini**：清理临时文件、联合验证全量生产构建并衔接 R11 CI/CD 打包链路加固。
- **验证结果**：`vue-tsc -b && vite build` 0 报错 0 警告。

---

## R11 · 自动化测试、构建产物与 CI/CD 链路加固（已完成）
- **三方参与**：
  - **GPT 6.3 Astra**：实测核对本地与 CI 产物、锁定旧产物残留、扩展漏包风险及健康检查缺口。
  - **Gemini**：加固 `.github/workflows/docker.yml`（新增 Node 24 与 91 项扩展单元测试、扩展 ZIP 内 `site-sync.js` + `1.5.0` 版本断言、前端入口 JS 可访问与 `/api/portal` ETag/`Server-Timing` 断言、打包前清空旧 `wwwroot`）、`scripts/package-application.py`（校验前端入口与扩展必备文件、修复句柄关闭）及 `scripts/app-launcher.sh`（升级更新包校验与前端 `id="app"` 健康探针）。
  - **Claude Opus 5.5**：参与 R12 三方联合终审校验。
- **验证结果**：`py_compile` 通过、Chrome 插件 **91/91** 通过、`dotnet build` 0 警告 0 错误、`NestHub.SmokeTests` **11/11** 通过。

---

## R12 · 全量三方联合终审与发布级验收（已完成）
- **三方参与**：
  - **Claude Opus 5.5**：全量复检前端门户、13 页后台与 Chrome 扩展 v1.5.0（`vue-tsc` 0 错、150 组配色对比度最低 `5.13:1`、0 Element Plus / `console.log` / `TODO` 残留、91/91 扩展测试通过），结论 `PASS WITH MINOR NOTES`。
  - **GPT 6.3 Astra**：全量复检后端安全、事务与 CI/CD，检出 4 项发布前 P1 边界项（旧 MySQL 缺 `token_version` 迁移兼容、密码重置 `App:PublicBaseUrl` 可信地址校验、更新 `manifest.json` 独立直连官方 GitHub 避免镜像同时伪造清单与包、CI 回滚测试真实覆盖启动失败分支）。
  - **Gemini**：即时落地全部 4 项后端/CI P1 修复及 3 项前端/仓库微调（`AdminThemesView` `noopener,noreferrer`、`PortalSiteIcon` 装饰性无障碍去重读、`.gitignore` 排除 `__pycache__`），并执行最终全栈三端全量构建与自动化回归验证。
- **最终验收结果**：
  - 前端：`vue-tsc -b && vite build` **0 报错 0 警告**；
  - 后端：`dotnet build NestHub.sln` **0 警告 0 错误**，`NestHub.SmokeTests` **11/11 通过**；
  - Chrome 扩展 `v1.5.0`：`background.test.cjs` **45/45** + `popup.test.cjs` **46/46**（合计 **91/91 通过**）。
