# 私有专家市场

公共专家目录沿用匿名接口。`EA_EXPERT_MARKET_BASE_URL`（YAML：`expert_market_base_url`）可指定公共镜像，但不会授予它 EasyCode 登录凭据；自定义市场（包括 HTTPS 和本机回环地址）只支持公共模板的浏览与安装，不读取或刷新账号。

仅当市场为官方 `https://skills.deepvlab.ai`，且登录服务为默认的 `https://api-code.deepvlab.ai` 时，EasyAgent 才使用当前账号请求 `https://skills.deepvlab.ai/api/private-experts`。私有请求不跟随重定向；401 时只向官方登录服务刷新并重试一次。每次重新获取私有列表，不写入公共目录缓存；未登录或服务不可用不影响公共专家。联调使用注入的 HTTP 测试客户端和虚构 token，不通过更换市场地址转发现有登录。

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
