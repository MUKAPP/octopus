# 参与开发 / Contributing

向本 fork 的 `dev` 分支提交 PR。一次只处理一个主题，说明改动原因和验证结果。提交前人工审查所有 AI 辅助改动，不提交构建产物、本地数据或凭据。

- **Go**：首次编译前先[构建前端](docs/deployment.md#从源码运行)。用 `gofmt` 格式化，运行受影响包的测试，行为变化应有对应测试。跨包或涉及路由、配置、模型时，在根目录运行 `go test ./...`。
- **[Web](web/README.md)**：在 `web/` 运行 `pnpm lint` 和 `pnpm build`。界面改动在浏览器中验证，新增文案同步三种语言。
- **文档**：核对链接、示例命令和中英文说明。

## English

Target `dev` in this fork. Keep each PR focused on one change and describe why it is needed and how you verified it. Review AI-assisted changes manually. Exclude generated files, local data and credentials.

- **Go:** [Build the frontend first](docs/guide.en.md#start-and-configure-the-gateway). Format with `gofmt` and test affected packages, covering changed behavior. Run `go test ./...` for cross-package, routing, configuration or model changes.
- **Web:** Run `pnpm lint` and `pnpm build` in `web/`. Verify UI changes in a browser and update all three locales for new copy.
- **Docs:** Check links, example commands and both language versions.
