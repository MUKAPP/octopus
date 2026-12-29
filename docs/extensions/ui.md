# 管理界面扩展

[开发入门](README.md) · [服务端 API](server.md) · [SDK 类型](../../web/src/extensions/sdk.ts) · [宿主实现说明](../../web/README.md#扩展-sdk-与公开界面边界)

以下示例都面向管理端（`admin`）。先选所需的最小权限：

| 想做什么 | 信任模式 | 包里要放什么 |
| --- | --- | --- |
| 让管理员编辑配置，或在渠道、日志中显示已有数据 | `declarative` | 清单中的 `ui` 声明；由宿主渲染 |
| 增加自带交互的独立页面 | `isolated` | 自包含 HTML，通过消息与宿主通信 |
| 在首页插入 React 卡片，包装或替换内置组件 | `trusted-page` | 导出 `setup(ctx)` 的浏览器 ES 模块 |

**安装与授权是两步。** 按[扩展包布局](README.md#1-放置扩展包)放好文件，扫描并安装，再到「扩展 → 已安装」查看对应版本的界面执行授权，选管理端并核对信任模式、摘要和能力。后端启用开关不代替界面授权。不要把密钥放进配置：界面清单可包含合并后的实例配置。

## 声明式表单

给[默认温度示例](README.md#改成自己的扩展)的清单增加这个顶层字段。如果旧版本已安装，先复制到新版本目录并更新 `metadata.version`。

```yaml
ui:
  settings: [temperatureSettings]
  channel_form: [temperatureOverride]
  log_panels: [temperatureDecision]
```

授权时选择 `declarative`，无需客户端脚本。每一项填字符串 ID 或带 `id` 的对象。

- `settings`：在设置页按 `configSchema` 渲染实例配置表单。把温度改成 `0.4`，保存后重新打开，确认值已更新。
- `channel_form`：在渠道表单编辑绑定与覆盖值。只为选中渠道填写不同的温度。要恢复实例值，点字段旁的「继承」。渠道和绑定一起保存，校验失败时一起回滚。
- `log_panels`：在尝试详情中展示匹配本扩展 ID 的决策。只有记录带有对应决策时才显示。

为这几个 ID 和字段提供翻译时，在版本目录内新建 `locales/zh_hans.json`：

```json
{
  "temperatureSettings": "默认采样温度",
  "temperatureOverride": "此渠道的温度",
  "fields": { "temperature": "温度" }
}
```

还可提供 `locales/en.json` 和 `locales/zh_hant.json`。每份文件最多 256 KiB。其他声明式入口包括 `home_cards`、`channel_card_footer`、`group_form` 等，使用宿主的通用展示组件；可用入口和对应插槽见[注册表](../../web/src/extensions/declarative-registration.ts)。

## 隔离页

[Package Info 示例](../../examples/extensions/package-info/)只读取自己的名称和版本，不需要构建、服务端脚本或额外能力。

1. 按[放置扩展包](README.md#1-放置扩展包)复制整个 `package-info/` 目录，或直接扫描仓库的 `examples/extensions/`。
2. 在「可用扩展」安装 `package-info@1.0.0`，再到「已安装」为该版本授权 `admin` 界面，信任模式选 `isolated`。不需要创建转发绑定。
3. 刷新管理面板，从导航进入 `Package Info`，应看到 `Package Info · 1.0.0`。若没有入口，检查[界面授权与清单](#更新与恢复)。

[清单](../../examples/extensions/package-info/1.0.0/manifest.yaml)声明 `runtime.type: ui-only`，`ui.client.entrypoint` 指向 [ui/index.html](../../examples/extensions/package-info/1.0.0/ui/index.html)。宿主把 HTML 放进只允许脚本的沙箱 iframe。样式和脚本应内联，不能直接联网。单独在浏览器中打开 HTML 没有宿主响应。

页面先监听 `message`，再用 `window.parent.postMessage({type: "octopus.ext.rpc", id: "info-1", op: "meta.get"}, "*")` 请求元数据。只处理来自 `window.parent`、类型为 `octopus.ext.rpc.result` 且 ID 匹配的回包。

路由 ID 为 `isolated:package-info`。请求的 `id` 为字符串或数字，用它关联同一父窗口返回的 `{type, id, ok, data}` 或 `{type, id, ok, error}`。并发请求使用不同 ID。

| `op` | `ui.client.capabilities` 需要的能力 | `payload` 示例 |
| --- | --- | --- |
| `meta.get` | 无 | 可省略；返回 `extensionId`、`name`、`version`、`locale` 和 `config` |
| `toast.show` | `toast` 或 `ui` | `{message:"已保存", level:"success"}` |
| `navigate` | `navigate` | `{routeId:"home"}` |
| `action.invoke` | `actions` | `{action:"status", payload:{}}`，调用本包的服务端动作 |

要调用[服务端动作](server.md#任务事件与动作)，将 `ui` 合并到带 JavaScript 服务端入口和 `actions` 的清单，保留 `runtime.type: javascript`，在 `ui.client` 添加 `capabilities: [actions]`。启用服务端并批准该能力。纯 `ui-only` 包不能声明服务端函数。

## 同页 React 模块

只给审查过的代码授予 `trusted-page`。它在管理页面内执行，可以访问页面内容并以当前管理员身份请求 API。SDK 能力检查不能将同页代码隔离。

新建 `welcome-card/1.0.0/manifest.yaml`：

```yaml
apiVersion: octopus.extension/v1
kind: Extension
metadata: {id: welcome-card, name: Welcome Card, version: 1.0.0}
runtime: {type: ui-only}
ui:
  client:
    apiVersion: 1
    trust: trusted-page
    surfaces: [admin]
    entrypoint: ui/index.js
    requiredTargets: [home.cards]
```

同一版本下新建 `ui/index.js`。这个例子直接复用宿主 React，不需要安装依赖或构建：

```js
export function setup(ctx) {
  const h = ctx.react.createElement;
  function WelcomeCard() {
    return h("section", null,
      h("h3", null, ctx.t("heading", "网关提示")),
      h("p", null, ctx.t("hint", "在日志中查看最近的渠道尝试。"))
    );
  }
  ctx.ui.add("home.cards", {
    id: "welcome-card.tip",
    order: 20,
    component: WelcomeCard
  });
}
```

批准该版本并按提示重载，首页应出现「网关提示」。模块必须**具名导出** `setup`，在其中注册贡献。需要清理时返回清理函数或调用 `ctx.onDispose(fn)`。React Hook 放在组件内调用。

### 选插槽还是改组件

- 想添加内容，优先使用 `ctx.ui.add(slotId, {id, component, order, before, after})`。`before` 和 `after` 指向同一插槽的贡献 ID。忽略缺失引用；满足依赖后按 `order`（默认 100）、扩展优先级和 ID 升序排列。循环依赖会拒绝本次整批注册。
- 想添加独立路由，使用 `ctx.ui.page({id, label, component})`。页面和 `ctx.ui.action` 的 ID 自动加上扩展 ID 前缀。`app.routes` 只是现有页面容器内的插槽。
- 需要改变内置组件时，用[界面检查器](#用界面检查器定位目标)或 `ctx.ui.listTargets()` 查找目标。`requiredTargets` 缺失时不会加载模块；注册可选目标前用 `ctx.ui.has(id)` 判断。
- 按需选择 `modifyProps`、`wrap`、`decorate` 或 `replace`。`wrap` 的工厂参数 `Next` 是链上的下一层；`ctx.ui.original(id)` 获取未经包装的原组件。插槽没有原组件。替换 `core.layout.shell` 需要 `shell` 能力，`contentMode: custom` 会让外壳自行负责内容与操作区。
- 常用插槽有 `channel.form`、`channel.card.footer`、`group.form`、`log.attempt.detail`、`toolbar.actions`、`analytics.dimensions`。查看[插槽与属性定义](../../web/src/extensions/metadata.ts)了解每个组件会收到什么。

样式注入 `ctx.ui.injectCSS` 需要 `globalStyle`，SDK 的 DOM 监听、观察和快捷键需要 `dom`。只声明实际用到的能力。对话框可用 `ctx.ui.openDialog({title, content})`，返回关闭函数。

大型 TSX 项目可在现有 esbuild 构建中加入[宿主模块适配器](../../web/extension-sdk/host-plugin.mjs)的 `octopusHostPlugin()`，设置 `platform: "browser"`、`bundle: true`、`format: "esm"` 和 `jsx: "automatic"`。适配器将 React、React DOM、JSX runtime 和 `@octopus/extension-sdk` 接到宿主共享模块。发布编译后的 ESM 和样式，不要打包第二份 React、引用宿主私有的 `@/` 模块或依赖宿主扫描扩展的 Tailwind 类名。

### 用界面检查器定位目标

在「扩展 → 更多工具 → 界面检查器」打开目录。可以切换页面、打开弹窗，面板挡住内容时先收起。

- **从页面查**：点「点选目标」，再点想检查的区域。这一次点击只选择最近的边界，随后恢复正常操作。点选时按 Esc 取消。详情顶部可切换到外层组件，区分卡片、所在页面和管理端外壳。
- **从目录查**：按目标名称、ID 或扩展 ID 搜索。「插槽」包括尚无内容的插槽，例如 `channel.card.footer`；「有扩展参与」可查找被隐藏、禁用、包装或替换的目标，以及已有贡献的插槽。目录列出所有已注册目标，不限于当前页面。
- **用于开发**：复制目标 ID，或选择操作并复制示例到同页模块的 `setup(ctx)` 中。示例是起点，按公开属性结构填入业务逻辑。切换操作只预览代码，不会改动页面。

在点选详情中，点「可添加内容的位置」可直接进入相关插槽，即使当前没有扩展贡献。提示「外层」时，表示该控件没有独立目标，此时替换、隐藏等操作会影响列出的整个区域。

### 局部组件与相邻插槽

以下目标用于同页模块。区域组件的 `children` 是宿主原有内容，`ctx.ui.original(id)` 透传该子树。要保留原有交互，优先使用插槽或 `wrap` 并向 `Next` 传入完整属性。使用 `replace` 时自行决定是否保留 `children`。区域内的业务属性是渲染时的上下文，不直接修改对象；这些区域不提供 `modifyProps`。注册作用于同一 ID 的所有实例，需要时在组件内按上下文筛选。

| 位置 | 目标与用法 |
| --- | --- |
| 价格 | `core.model.row` 提供 `model`、当前价格 `active` 和 `layout`。`core.model.rate` 另有 `rateKey` 和 `price`（未定价时可为空）。非批选模式下 `model.row.actions` 可通过 `openEditor()` 打开该行编辑器。 |
| 分组 | `core.group.member.model` 只覆盖成员的图标、模型和渠道名，拖动手柄与删除确认由宿主管理。`group.member.actions` 在旁边插入操作。两者都有 `member`、从 0 起的 `index`、卡片上的 `groupId` 以及加权模式可用的 `onWeightChange(weight)`。正整数权重在卡片上自动保存，在编辑器内只更新草稿。 |
| 日志 | `core.log.model`、`log.model.before` 和 `log.model.after` 分别对应名称、名称前后。用 `kind` 区分 `request` 和 `upstream`，另有 `logId`、`model`、`channelId`、`state`。`core.log.metrics` 公开用量、费用与耗时，不传日志正文。 |
| 设置 | `core.settings.*` 按卡片开放，主题和语言还有独立的 `core.settings.theme`、`core.settings.language`，提供 `value` 与 `onChange`。 |
| 概览 | `core.home.metric` 和 `core.analytics.metric` 提供 `metric` 与原始 `value`。主页的 `gateway` 取启用渠道数，加载或错误时为 `null`；分析的 `success_rate` 以百分数表示。 |

例如只在请求模型旁边显示状态，不改上游模型或整张日志卡片：

```js
export function setup(ctx) {
  ctx.ui.add("log.model.after", {
    id: ctx.extension.id + ".status",
    component: ({ kind, state }) => kind === "request"
      ? ctx.react.createElement("span", null, state)
      : null
  });
}
```

## 更新与恢复

1. 界面入口必须在版本目录的 `ui/` 内。`ui.client.apiVersion` 是 SDK 主版本 `1`，与顶层 `apiVersion: octopus.extension/v1` 不同。若配套后端版本有限制，用 `ui.client.serverVersions: ">=1.0.0 <2.0.0"` 约束同一扩展的服务端版本。
2. 授权按扩展 ID、界面范围、版本和资源摘要生效。更新包后到「已安装」核对授权版本并刷新。隔离页可原地更新；同页模块集合、配置或授权能力改变时，按提示重载。若不显示，检查 `GET /api/v1/extensions/ui/manifest?surface=admin` 的 `extensions` 与 `unavailable`，再核对目标 ID 和入口导出。
3. 管理页打不开时，用 `http://127.0.0.1:20001/?safe-ui=1`（按实际地址调整）打开新页面，登录后撤销问题扩展的界面授权。此参数只跳过本次页面的扩展 UI。需要整台实例停止提供界面资源时，使用 `start --disable-ui-extensions`。
