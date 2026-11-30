# 私有专家市场

公共专家目录沿用原接口。EasyAgent 使用当前 EasyCode 登录的 access token 请求 `/api/private-experts`，每次重新获取私有列表，不将私有结果写入全局目录缓存。请求仅允许 HTTPS 或本机 HTTP，禁止重定向；登录缺失或服务不可用时公共专家仍可使用。

## 受控安装

每个专家必须由工作站管理员预先在 `$EA_HOME/private-expert-profiles/<模板 ID>.yaml` 配置本机严格配置。必须显式写入 `workspace`、`context_scope: project` 和非空 `file_policy.write_allow`；禁止启用 shell 或工作区外访问。示例：

```yaml
strict_config: true
context_scope: project
workspace: /absolute/path/to/isolated-worktree
enable_bash: false
file_policy:
  write_allow: ["src/content/**", "src/data/**"]
submit:
  gate: ["npm run lint:content", "npm run check:routes", "npm run check:brand", "npm run build"]
  include: ["src/content/**", "src/data/**"]
  branch_prefixes: ["bot/"]
  base_branch: main
  push: false
```

提交配置可省略；如果存在，必须禁用推送和 MR，有非空门禁，并且每个提交路径都须与写入白名单中的模式完全一致。工作区、基线分支及项目依赖由管理员准备。安装时不从市场接受工作区路径或权限。普通专家编辑接口不可改写私有专家配置。

会话启动、重载、每轮工具刷新及每个工具执行前重新检查当前账号的专家授权；无网络、已登出或被撤权时拒绝。会话期间本机配置或写入策略变化要求重新启动会话。私有专家目前不支持专家团。

专家或产物一旦下载到本机，具有本机访问权限的用户仍可复制，且正在运行的单个长耗时工具不会中途自动取消；要即时撤销官网的实际远端访问能力，应由受控执行端或 Git 服务端独立鉴权。专家在本机只允许本地提交，生产发布仍由人工按官网流程执行。
