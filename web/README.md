# Octopus Web

React 19、TypeScript、Vite。本文面向管理端开发者。使用网关见[接入与路由](../docs/usage.md)，上线与数据保留见[部署与维护](../docs/deployment.md)。

## 本地开发

使用 Node.js 22.12+ 和 pnpm。在 `web/` 执行：

```bash
pnpm install --frozen-lockfile
pnpm build
```

构建会先检查 TypeScript，再清空并重建 `../static/out/`。Vite 会将 [占位文件](public/README.md) 原样复制到 `../static/out/README.md`。仓库跟踪这两份文件，确保新检出时即使还没构建前端，Go 的 `//go:embed all:out` 也能匹配到文件。

在仓库根目录执行 `go run main.go start`，Go 编译时会嵌入当前构建产物；要验证新的内嵌界面，重新构建并重启后端。

日常联调保持后端运行，另开终端在 `web/` 执行 `pnpm dev`。访问 Vite 输出的地址（通常为 `http://localhost:5173`）。默认只代理 `/api` 到 `http://127.0.0.1:8080`。连接仓库的 Compose 服务时用 `VITE_PROXY_TARGET=http://127.0.0.1:20001 pnpm dev`（Bash）。扩展管理写入会校验浏览器来源和 Host，使用后端直出的页面验证，避免开发代理改写 Host。

- 检查：`pnpm lint` 独立于 `pnpm build`，两者都要运行。改动交互时在浏览器中验证。
- 接口：复用 [API 客户端与端点](src/api/)，组件通过 `@/` 别名导入。面向用户的文案使用 `use-intl`，同步更新 [en、zh_hans 和 zh_hant](src/locales/)。
- 热更新：组件模块只导出组件和类型。主题与弹窗 Hook 从 `src/provider/theme-context.ts`、`src/components/ui/morphing-dialog-context.ts` 导入，按钮与徽标样式函数从同目录的 `button-variants.ts`、`badge-variants.ts` 导入。

## 扩展外壳启动与恢复

开发扩展包从[扩展开发入门](../docs/extensions/README.md)开始。安装、界面授权和示例见[管理界面扩展](../docs/extensions/ui.md)。

管理端完成认证后先获取并发布本次身份的扩展界面清单，再挂载外壳、内置页面预加载与订阅。整站替换可在 `ctx.ui.replace('core.layout.shell', Shell, { contentMode: 'custom' })` 声明完全接管，也可通过清单的 `ui.client.contentMode` 提供默认值。自定义模式的 `content` 与 `actions` 为 `null`，不会请求不可见的内置页面数据；外壳渲染失败时由宿主重新挂载内置内容和操作区。

路由标签、顺序、导航切换方向及页面标题读取同一运行时清单；插件页 ID 统一在所属扩展命名空间内。扩展卸载或恢复模式下的失效活动页在外壳外回退主页，即使自定义外壳不渲染原页面也生效。窄屏按可用宽度将多余入口收进“更多”，桌面仍显示完整导航。

从新文档访问 `/?safe-ui=1` 可在动态导入前跳过全部界面扩展，并使用内置导航进入扩展中心；认证仍正常执行。撤销已加载的同页模块会重载文档。身份切换时清除查询缓存，在新文档接管前只显示加载状态；注销请求结束后重载，失败时也通过新文档重新认证，避免在已执行管理插件的文档里展示登录输入或 API Key 仪表盘。

## 扩展 SDK 与公开界面边界

- [SDK 类型](src/extensions/sdk.ts)定义公共接口。同页模块通过 `ctx` 共享宿主的 React、React DOM、JSX runtime、主题、图标及组件。使用 [esbuild 适配器](extension-sdk/host-plugin.mjs)时按[同页模块说明](../docs/extensions/ui.md#同页-react-模块)构建，不引用宿主私有的 `@/` 路径。样式按扩展优先级和 ID 排列，卸载只清理本扩展资源。
- `ctx.ui.openDialog` 返回幂等关闭函数。弹窗通过 Portal 渲染，卸载、初始化失败或关闭时清理并恢复焦点。嵌套弹窗需登记父层，让父层让出外点和键盘处理。`Select`、`Popover` 等继续通过 body Portal 渲染并继承浮层层级。
- `app.routes` 渲染在内置页面容器内，独立路由用 `ui.page`。分组插槽传递 `GroupEditorValues` 草稿和整体更新回调；分析插槽接收筛选条件和现有查询对象，不改变统计口径。
- `ui.listTargets()` 与[界面检查器](../docs/extensions/ui.md#用界面检查器定位目标)共享目标版本、操作、属性结构和贡献顺序，不采集表单值。检查器按注册表列出未挂载的目标，只有单次点选时拦截页面点击，按 DOM 边界从内向外定位。注册时检查目标、重复贡献、替换冲突及排序循环，失败时保留旧贡献。缓存按默认实现和包装链复用，修改属性不重建表单；替换实现或移除包装层会改变相应子树。
- [局部组件与相邻插槽](../docs/extensions/ui.md#局部组件与相邻插槽)在扩展初始化之前注册。区域以 `children` 透传原渲染内容，公开参数与插槽关联在 [metadata.ts](src/extensions/metadata.ts) 维护；检查器仅预览公开类型和实例标识。

## 滚动与浮层布局

- `AppShell` 使用文档滚动，列表通过 `VirtualizedGrid` 的 `useWindowVirtualizer` 与动态 `scrollMargin` 定位。切换主导航回到页首。内容用 `pb-nav-clearance` / `h-nav-clearance` 避开底部导航，不重复扣除安全区。
- 卡片和弹窗的渐进模糊与页面顶栏共用遮罩。将 [ProgressiveBlurCard](src/components/common/ProgressiveBlurCard.tsx) 放在滚动容器内的吸顶标题中，用标题下外边距预留渐隐空间；只有装饰层向下延伸，避免拦截列表点击。固定操作栏和提交错误放在滚动容器外。
- [增强滚动条](src/lib/overlay-scrollbars.ts)只接管标有 `.scrollbar` 的真实滚动容器，包括横向列表和文本域。不要标记纯裁切容器或为轨道额外补内边距。轨道不占布局，作为首个绝对定位子节点，避免改变 `space-y-*` 的间距。
- 轨道不获取焦点，也不拦截 Ctrl + 滚轮。外点处理用 `getOverlayScrollbarViewport(eventTarget)` 判断实际归属，只有自己的轨道算内点；Popover、Select 和菜单的轨道留在内容树内。允许普通内嵌列表在边界继续滚动外层；可滚动提示框独立限制滚动链。
- [MorphingDialog](src/components/ui/morphing-dialog.tsx) 按实例持有滚动锁。关闭及虚拟列表卸载都要释放；最后一个实例释放后才恢复原有 `body` 状态。视口用 `overflow-clip`，越界表单通过 `MorphingDialogOverlayLayer` 挂到 `document.body`，由浮层处理滚动、草稿与嵌套按键。
- Portal 外层用 `--overlay-*` 扣除四向安全区一次，内层 `max-h-full` 自行滚动。Popover 与 Select 通过 [安全区 Hook](src/hooks/use-safe-area-insets.ts) 将边距纳入碰撞计算。移动端 Toast 分别扣除左右偏移，并保留调用方显式偏移。
- 动效沿用 `motion/react` 和 `MotionConfig reducedMotion="user"`。图表切换指标保留图形实例；图片放大层在减少动态效果时跳过共享形变，关闭后焦点回到缩略图，Escape 不应同时关闭日志详情。
- 按钮使用 `.pressable`，只需要明暗反馈的大行使用 `.action-row`。按压和回弹分别用 100ms、160ms；快点仅保留至少 50ms 的视觉反馈，不推迟点击处理。避免用 `transition-colors` 覆盖共用缩放或明暗过渡。
- Radix 浮层和折叠面板使用可反向的 CSS 过渡。`radix-exit` 为 Presence 保留退出节点，不在关键帧里重置尺寸或透明度；折叠高度过渡放在测量容器内层。

## 首页与数据分析

统计含义见[日志与数据分析](../docs/usage.md#读懂日志与数据分析)。开发时注意数据源和回退路径：

- 首页预取和组件订阅共用 [查询定义](src/api/queries.ts)。挂载时复用仍有效的缓存（默认 60 秒），过期或失效后重新请求；定时轮询和手动刷新不受该期限限制。
- 备份导入成功后重置模型和统计查询，避免重新加载时用旧价格初始化编辑表单；渠道、分组、API Key 列表和设置缓存同时失效。
- 首页 `/stats/today`、`/stats/total`、`/stats/hourly` 每 10 秒刷新，`/stats/daily` 每小时刷新，页面恢复可见时若日统计已过期也会刷新。分析页每 30 秒刷新。今日、累计、日趋势共用 `stats_usages` 和未落库增量；小时分布只包含 `request_metadata` 样本。使用服务端业务日，不从历史总量推算缺失的小时数据。
- `/stats/total` 在服务端缓存累计值。本实例的新请求立即计入，导入统计后重新汇总；其他实例已落库的变化在缓存到期（1 分钟）后的首次查询时计入。
- SSE 连接后补拉全部活动和近期记录，期间的新事件优先，不能让旧快照复活已结束的请求。概览没有 `ftut` 时不推算首字延迟。
- 巡检等渠道、密钥及用量查询都成功后再判断，网关概览还依赖模型列表。渠道 Key 的结果按 `last_use_time_stamp` 保留 30 分钟，未请求、过期或没有状态码时为待验证。近期错误优先；待验证不等于正常。按分钟更新时间，不发起额外探测。
- `/api/v1/stats/analytics/dimensions` 仅按日期范围提供选项。成功加载后才重置失效选项；渠道和 API Key 用 ID 与名称快照共同标识。`coverage.summary_source` 指示当前汇总来源。保留可空字段，不用零值补齐；缓存读取量与读取占比分别使用各自的样本数。

## 实时日志

[日志端点与缓存合并](src/api/endpoints/log.ts)和[日志组件](src/components/modules/log/)分开处理网络快照与展示。存储上限、淘汰和调试开关见[日志与数据保留](../docs/deployment.md#日志与数据保留)。

### 订阅与计时

- 概览可用时停止旧日志流与活动轮询；断开时恢复旧流并补拉最新一页。两套缓存都限制为最近 100 条已完成记录，运行中和已提交响应但未结束的请求独立保留。虚拟列表还需清理被移除行的尺寸缓存。
- 解码 `running` / `committed` 时把服务端耗时从纳秒转成毫秒，用 `performance.now()` 记录观察锚点。合并前投影到共同观察时刻，终态直接取服务端值。可见活动项共享 [1 秒时钟](src/components/modules/log/use-live-duration.ts)，页面隐藏即暂停，恢复时按单调时间补齐。
- 卡片和详情按 `stream` 标注响应方式。非流式请求不显示首字和速度；旧记录缺少 `stream` 时不标注方式，仅在 `ftut > 0` 时保留这两项。
- 流式请求收到有效内容后通过 SSE 更新首字延迟，重试时重置。输出速度为 `(输出 Token 数 − 1) / 首字后秒数`。缺少首字、输出不超过 1 Token 或生成时间不足 1 秒时，速度显示 `—`，不改变分析页聚合。

### 尝试与正文

- 每次尝试独立保存 `channel_key_id`、`channel_key_remark` 和真实 `upstream_status_code`。主卡片选最后一次实际转发，排除 `skipped` 和 `circuit_break`。只在真实出站的 `upstream_model_name` 与原始返回的 `response_model_name` 都已知且不同时提示模型不一致。新尝试清空前次值。
- 最终错误正文只随最后一次实际尝试显示，不能回填较早的失败。流式失败正文是最后失败事件的 payload。详情进入终态时重新读取，列表和概览 SSE 不加载正文。
- `response_content_preview` 描述服务端保存的响应，包含字节数、格式、原因和省略路径。保留 JSON Pointer 根路径 `""` 和汇总计数 `omitted_details`；旧记录不补造原始大小。文本视图的渲染上限与服务端截断是两回事。复制与下载取已保存正文，不取屏幕片段。
- 调试视图从 `/api/v1/log/:request_id/:attempt_index/debug-body?kind=request|response` 按需获取正文与脱敏头。索引从 0 起，仅打开中的活动响应每 2 秒刷新。`complete` 表示读到 EOF，和请求是否成功分开。非 UTF-8 内容按 Base64 导出。缓存键区分尝试、正文类型和终态，关闭后释放。
- 生成图片独立于正文。鉴权路径 `/api/v1/log/:request_id/images/:image_index` 从 0 编号，按应用目录解析。远程 HTTP(S) 图片由浏览器直接加载，不发 Referer。图片单独保存，不拼入文本下载。

## 价格与分组编辑

价格规则见[核对费用](../docs/usage.md#核对费用)。表单与后端交互需保留这些区别：

- 试算使用未保存的表单值和本地请求时间。输入总量包含缓存读写，分时长写入量是总写入量的子集。空值表示继承，`0` 表示免费。时段使用 IANA 时区、`HH:MM` 和可选的结束值 `24:00`，周日编号为 0。周时间轴不包含排除日期。
- `price_source` 区分 `auto`、`missing`、`manual`、`free`。自动同步保留本地高级规则。
- 批量调价只处理当前筛选结果中的选中项。预览列表按需渲染，确认时提交整份变更；选中范围改变或确认时原价已变化，需重新预览。
- `rules.exchange` 只保存录入偏好，API 单价与成本均为美元。按 `1 USD = N 本币` 在保存和试算时除以 N，编辑时反向转换，不重复换算。
- 分组成员的首尾移动仅改草稿，保存时按顺序生成 `priority`，取消时不写入。

## 反向代理子目录与 PWA

生产页面可以部署在 `/`、`/octopus/` 或其他应用目录。`src/lib/base-url.ts` 基于 `document.baseURI` 统一解析 API、导入导出、三条日志 SSE 和 Service Worker URL；构建资源继续使用 Vite 的相对 base。

反向代理必须同时满足：

- 将无末尾斜杠的入口（如 `/octopus`）308 重定向至 `/octopus/`，保留查询参数。
- 将 `/octopus/*` 剥离目录前缀后转发为后端的 `/*`，保留 method、body、query、cookie 和 Authorization。后端仍在根路径挂载路由和嵌入资源。
- SSE 响应不得缓冲；API 不得缓存。导出保留 Content-Disposition，认证保留 Set-Cookie。

Service Worker 注册 scope 为当前应用目录。shell / static 缓存名为 `octopus-${encodeURIComponent(basePath)}-shell-v4` / `static-v4`，各目录独立；`octopus-font` 跨目录共享并保留。仅根目录的 worker 额外清理旧 `octopus-shell-v数字` / `octopus-static-v数字` 缓存，子目录不认领这些旧根缓存。

“强制刷新”由主线程删除当前目录的非字体缓存，并只注销 scope 精确匹配当前目录的注册后刷新；不向可能仍控制页面的旧根 worker 发送清理消息，不删除其他目录或无关产品缓存。离线时只提供已经缓存的页面壳、静态资源和字体，未缓存的 API 仍不可用，既有认证行为不变。

同 origin 下的多目录部署不隔离认证：HttpOnly cookie 仍为 Path=/，登录偏好与 localStorage 仍共享。目录缓存隔离不代表多账户或多后端实例的认证隔离。
