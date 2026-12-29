package cmd

var simplifiedChineseCommandMessages = map[string]string{
	"Manage safety policy and human-in-the-loop rules": "管理安全策略和人工确认规则",
	`Configure safety policy to deny or require confirmation for destructive operations.
Rules match service:action case-insensitively, with * as a wildcard; all spellings of a service, including versioned and underscore commands, share rules.
The first matching rule wins; unmatched commands are allowed.`: `配置安全策略，用于拒绝破坏性操作或要求人工确认。
规则按 service:action 匹配，不区分大小写，支持 * 通配符；同一服务的所有写法（含带版本号和带下划线的命令名）共用规则。
第一条匹配的规则生效；未匹配的命令允许执行。`,
	"Display the effective safety policy":                     "显示当前生效的安全策略",
	"Enable the safety policy":                                "启用安全策略",
	"Disable the safety policy":                               "禁用安全策略",
	"Add or update a safety policy rule":                      "添加或更新安全策略规则",
	"--pattern is required for add":                           "add 必须指定 --pattern",
	"action must be deny or confirm":                          "action 必须是 deny 或 confirm",
	"Case-insensitive service:action pattern with * wildcard": "不区分大小写的 service:action 匹配模式，支持 * 通配符",
	"Rule action: deny or confirm":                            "规则动作：deny 或 confirm",
	"Remove a safety policy rule by pattern":                  "按匹配模式删除安全策略规则",
	"--pattern is required for remove":                        "remove 必须指定 --pattern",
	"Rule pattern to remove (case-insensitive)":               "要删除的完整规则匹配模式（不区分大小写）",
	"List all effective safety policy rules":                  "列出当前生效的全部安全策略规则",
	"disabled":                                                "已禁用",
	"enabled":                                                 "已启用",
	"Safety policy":                                           "安全策略",
	"Config file":                                             "配置文件",
	"No rules configured.":                                    "未配置规则。",
	"Rules:":                                                  "规则：",
	"%s -> confirm cannot be placed safely: rule %d %s -> deny comes after rule %d %s -> %s, so a confirm rule ahead of that rule could override the deny; the policy was not changed. Move the deny rules to the top, or reapply a preset with --overwrite": "%s -> confirm 无法安全放置：第 %d 条 %s -> deny 排在第 %d 条 %s -> %s 之后，排在它前面的 confirm 规则可能覆盖这条 deny；策略未修改。请把 deny 规则移到最前面，或用 --overwrite 重新应用预设",
	"%s -> confirm would let approval unlock the default deny of the last rule *:* -> deny; the policy was not changed":                                                                                                                                      "%s -> confirm 会让批准解除末尾规则 *:* -> deny 的默认拒绝；策略未修改",
	"the policy has a *:* rule that is not the last rule (rule %d); remove it or reapply a preset with --overwrite before changing *:*":                                                                                                                      "策略中有一条不在末尾的 *:* 规则（第 %d 条）；请先删除它，或用 --overwrite 重新应用预设，再修改 *:*",
	"%s -> confirm cannot be placed safely: rule %d %s -> deny is not the last rule, so it decides every call that reaches it; the policy was not changed. Remove it, or reapply a preset with --overwrite":                                                  "%s -> confirm 无法安全放置：第 %d 条 %s -> deny 不在末尾，会先决定所有到达它的调用；策略未修改。请删除它，或用 --overwrite 重新应用预设",
	"%s -> confirm is placed after %d deny rules; calls those rules match stay denied\n":                                                                                                                                                                     "%s -> confirm 已放在 %d 条 deny 规则之后；这些规则命中的调用仍会被拒绝\n",
	"VOLCENGINE_SAFETY_POLICY_RULES is set, so the rules stored in the policy file are not used":                                                                                                                                                             "已设置 VOLCENGINE_SAFETY_POLICY_RULES，策略文件中的规则不会被使用",
	"VOLCENGINE_SAFETY_POLICY_ENABLED disables the safety policy, so its rules do not apply; unset it or set it to true":                                                                                                                                     "VOLCENGINE_SAFETY_POLICY_ENABLED 关闭了安全策略，规则不会生效；请取消该环境变量或将其设为 true",
	"The safety policy is disabled, so its rules do not apply yet; enable it with 've configure safety-policy enable'":                                                                                                                                       "安全策略未启用，规则暂不生效；请执行 've configure safety-policy enable' 启用",
	"Warning: %s was deny and is now confirm; approval can now unlock the calls it matches, except those an earlier deny rule matches first\n":                                                                                                               "警告：%s 原为 deny，现为 confirm；除了排在前面且命中的 deny 规则拒绝的调用，它命中的调用经批准即可放行\n",
	"Merged %d rules with the pattern %s into one\n":       "已将 %d 条模式为 %s 的规则合并为一条\n",
	"operation blocked by safety policy: %s %s (rule: %s)": "操作被安全策略拒绝：%s %s（规则：%s）",
	"operation blocked by safety policy: %[1]s %[2]s. Do not retry it or try another way to perform it; tell the user it was blocked.": "操作被安全策略拒绝：%[1]s %[2]s。不要重试，也不要尝试用其他方式执行；请告知用户该操作已被拒绝。",
	"safety policy requires confirmation for: %s %s\ncurrent environment is non-interactive.\nSTOP: Briefly explain the target and impact, ask to continue, then end this turn and wait for a NEW user reply.\nOnly after approval, internally %s ONCE with unchanged arguments; do not ask the user to handle this flag.\nDiscard approval after that attempt, even on failure. Start every new operation without --yes/yes=true; explain and ask only if blocked. Never reuse earlier approvals or weaken policy.": "安全策略要求确认以下操作：%s %s\n当前为非交互环境。\n停止：简要说明目标和影响，询问是否继续，结束当前轮次并等待用户的新回复。\n仅在确认后，由 Agent 内部按原参数%s，仅重试一次；无需向用户解释此参数。\n重试后即丢弃批准，即使失败。每次新操作先不带 --yes/yes=true，仅遇拦截才解释并询问。不得复用历史批准或放宽策略。",
	"Safety policy requires confirmation for: %s %s\nType 'yes' to proceed, anything else to cancel: ": "安全策略要求确认以下操作：%s %s\n输入 'yes' 继续，其他任意输入取消：",
	"operation cancelled: confirmation input is unavailable":                                           "操作已取消：无法读取确认输入",
	"operation cancelled: reading confirmation: %v":                                                    "操作已取消：读取确认输入失败：%v",
	"operation cancelled by user":                                                                      "操作已由用户取消",
	"re-run the same command with --yes":                                                               "使用 --yes 重新执行同一命令",
	"call the same MCP tool again with yes=true":                                                       "使用 yes=true 重新调用同一个 MCP 工具",

	"Validate a catalog before publication":                                       "发布前校验目录",
	"List the local proxy CLI catalog":                                            "列出本地代理 CLI 目录",
	"Show proxy CLI requirements and sources":                                     "查看代理 CLI 的安装条件与来源",
	"Validate and refresh the proxy CLI catalog":                                  "校验并刷新代理 CLI 目录",
	"Install a proxy CLI on demand":                                               "按需安装代理 CLI",
	"Run a proxy CLI by stable id":                                                "通过稳定标识运行代理 CLI",
	"Search and fetch Volcengine documentation":                                   "检索和获取火山引擎文档",
	"Search Volcengine documentation":                                             "检索火山引擎文档",
	"Fetch a Volcengine documentation article":                                    "获取火山引擎文档正文",
	"Ignored for public documentation requests":                                   "公开文档请求会忽略此参数",
	"Maximum number of documents to return (positive integer)":                    "最多返回的文档数量（正整数）",
	"Filter by service code; repeat for multiple codes":                           "按产品编码筛选；多个编码可重复指定",
	"Maximum Unicode characters per snippet (positive integer)":                   "每条摘要最多包含的 Unicode 字符数（正整数）",
	"Output format: json, text, yaml, or table":                                   "输出格式：json、text、yaml 或 table",
	"Output format: json, text, or yaml":                                          "输出格式：json、text 或 yaml",
	"JMESPath expression applied before formatting":                               "格式化前应用的 JMESPath 表达式",
	"Zero-based Unicode character index at which to start":                        "从零开始的 Unicode 字符起始位置",
	"Maximum Unicode characters to return (positive integer)":                     "最多返回的 Unicode 字符数（正整数）",
	"No documents found.":                                                         "未找到相关文档。",
	"Untitled":                                                                    "无标题",
	"This URL has no specific article content.":                                   "该链接没有具体文章正文。",
	"\n\n[Continue] %d characters remain. Run fetch again with --start-index %d.": "\n\n【续读】还有 %d 字。重新调用 fetch 并加参数 --start-index %d 继续读。",

	"Log in to Volcengine Console": "登录火山引擎控制台",
	`Authenticate with Volcengine Console and cache temporary STS credentials locally.

Login uses the OAuth 2.0 Device Authorization Grant: the CLI prints a
verification URL and a user code, then polls for the token until you finish
authorizing on any device.

Use --no-browser to skip opening the default browser.
Use --code-in-url to get a single URL that already carries the user code.`: `登录火山引擎控制台，并在本地缓存临时 STS 凭证。

登录统一使用 OAuth 2.0 设备码授权：CLI 会输出验证地址和用户码，
并在你于任意设备完成授权前持续轮询令牌。

可使用 --no-browser 禁止自动打开默认浏览器。
可使用 --code-in-url 让输出的地址直接带上用户码，只需打开这一个地址。`,
	"Configuration profile name":                                                                                  "配置档案名称",
	"Region (prompts when omitted; empty input defaults to cn-beijing)":                                           "地域（省略时交互输入，直接回车默认使用 cn-beijing）",
	"Deprecated: cross-device login is now the only mode":                                                         "已废弃：跨设备登录现已是唯一模式",
	"Warning: --remote is deprecated and ignored; 've login' always uses cross-device device code authorization.": "警告：--remote 已废弃且不再生效，'ve login' 统一使用跨设备的设备码授权。",
	"Please migrate to API %s using ve %s.":                                                                       "请迁移至 API %s，使用 ve %s。",
	"%s API %s has been retired and is no longer available.":                                                      "%s API %s 已下线，不再提供调用。",
	"Put the user code in the verification URL so the page opens with it filled in":                               "把用户码放进验证地址，打开页面时已自动填入",
	"Do not automatically open the browser during login":                                                          "登录期间不自动打开浏览器",
	"Override signin service endpoint URL":                                                                        "覆盖登录服务接入地址",
	"Log out of Volcengine Console and clear cached credentials":                                                  "退出火山引擎控制台登录并清除缓存凭证",
	`Remove locally cached login credentials for the specified profile or all profiles.

This is a purely local operation - no network requests are made to any server.
It deletes the cached STS token files from disk and clears the login_session
from the CLI configuration.

Modes:
  - Default: Logs out the specified profile (or "default" if not specified)
  - --all:   Logs out all configured console-login profiles with active sessions`: `删除指定配置档案或所有配置档案在本地缓存的登录凭证。

此操作仅修改本地数据，不会向任何服务器发送网络请求。
它会删除磁盘中的 STS 令牌缓存文件，并清除 CLI 配置中的 login_session。

模式：
  - 默认：退出指定配置档案（未指定时使用 "default"）
  - --all：退出所有具有有效会话的 console-login 配置档案`,
	`  # Log out the default profile
  ve logout

  # Log out a specific profile
  ve logout --profile my-profile

  # Log out all profiles and clear all cached login credentials
  ve logout --all`: `  # 退出默认配置档案
  ve logout

  # 退出指定配置档案
  ve logout --profile my-profile

  # 退出所有配置档案并清除全部缓存登录凭证
  ve logout --all`,
	"Log out all profiles and remove all cached login credentials":              "退出所有配置档案并删除全部缓存登录凭证",
	"Successfully logged in!":                                                   "登录成功！",
	"Credentials cached for profile: %s\n":                                      "凭证已缓存到配置档案：%s\n",
	"STS credentials expire at: %s\n":                                           "STS 凭证到期时间：%s\n",
	"Profile %q is currently using login_session %q.\n":                         "配置档案 %q 当前正在使用 login_session %q。\n",
	"The new login would replace it with %q.\n":                                 "新登录会将其替换为 %q。\n",
	"Replace the existing login_session? [y/N]: ":                               "是否替换现有 login_session？[y/N]：",
	"Please enter region [%s]: ":                                                "请输入地域 [%s]：",
	"Browser will not be automatically opened.":                                 "浏览器不会自动打开。",
	"Open the following URL to authorize this device:":                          "请打开以下地址授权此设备：",
	"Then enter the code:\n\n%s\n":                                              "然后输入以下用户码：\n\n%s\n",
	"The page opens with the code filled in. Check that it shows:\n\n%s\n":      "页面打开时已填入用户码，请核对页面显示的是：\n\n%s\n",
	"Alternatively, open the following URL to prefill the code:":                "也可以打开以下地址自动填入用户码：",
	"This device code expires in %d seconds.\n":                                 "此设备码将在 %d 秒后过期。\n",
	"Profile %q does not have an active login session. Nothing to do.\n":        "配置档案 %q 没有有效登录会话，无需操作。\n",
	"Successfully logged out of profile %q.\n":                                  "已成功退出配置档案 %q。\n",
	"No configuration found; nothing to log out.":                               "未找到配置，无需退出。",
	"Warning: failed to remove cache for profile %q: %v\n":                      "警告：删除配置档案 %q 的缓存失败：%v\n",
	"  Logged out profile %q\n":                                                 "  已退出配置档案 %q\n",
	"Warning: failed to update config after logout: %v\n":                       "警告：退出后更新配置失败：%v\n",
	"Successfully logged out %d console-login profile(s).\n":                    "已成功退出 %d 个 console-login 配置档案。\n",
	"No console-login profiles with active sessions found. Nothing to do.":      "未找到具有有效会话的 console-login 配置档案，无需操作。",
	"Note: Local cache has been removed for future CLI sessions.":               "注意：已删除本地缓存，后续 CLI 会话将不再使用它。",
	"Already-running tools that loaded temporary STS credentials before logout": "退出前已经加载临时 STS 凭证的运行中工具",
	"may continue to use them until those credentials expire.":                  "仍可能继续使用这些凭证，直到凭证过期。",
	"nil input reader":                                               "输入读取器为空",
	"resolving login region: %w":                                     "解析登录地域失败：%w",
	"parsing STS credentials: %w":                                    "解析 STS 凭证失败：%w",
	"extracting login session from id_token: %w":                     "从 id_token 提取登录会话失败：%w",
	"confirming login session replacement: %w":                       "确认替换登录会话失败：%w",
	"login canceled: existing login_session was not replaced":        "登录已取消：未替换现有 login_session",
	"writing login cache: %w":                                        "写入登录缓存失败：%w",
	"writing config: %w":                                             "写入配置失败：%w",
	"starting device authorization: %w":                              "启动设备授权失败：%w",
	"device authorization timed out; please run 've login' again":    "设备授权已超时；请重新运行 've login'",
	"waiting for device authorization: %w":                           "等待设备授权失败：%w",
	"polling device authorization token: %w":                         "轮询设备授权令牌失败：%w",
	"device authorization was denied":                                "设备授权已被拒绝",
	"device code is invalid or expired; please run 've login' again": "设备码无效或已过期；请重新运行 've login'",
	"no configuration found; nothing to log out":                     "未找到配置，无需退出",
	"profile %q not found in configuration":                          "配置中未找到配置档案 %q",
	"profile %q is using %q mode, not %q mode. Only console-login profiles can be logged out with this command": "配置档案 %q 当前使用 %q 模式，而不是 %q 模式。只有 console-login 配置档案可以使用此命令退出登录",
	"removing cached token for profile %q: %w": "删除配置档案 %q 的缓存令牌失败：%w",
	"updating config after logout: %w":         "退出后更新配置失败：%w",
	"resolving cache file path: %w":            "解析缓存文件路径失败：%w",
	"removing %s: %w":                          "删除 %s 失败：%w",
	"Manage CLI profiles and credentials":      "管理 CLI 配置档案和凭证",
	"show target profile's information":        "显示指定配置档案的信息",
	`Description:
  show target profile's information
  if no profile name specified, show default profile`: `说明：
  显示指定配置档案的信息
  未指定配置档案名称时，显示默认配置档案`,
	"target profile name": "目标配置档案名称",
	"display sensitive credential values without masking": "不脱敏显示敏感凭证值",
	"add new profile, or modify target profile":           "新增配置档案或修改指定配置档案",
	`Description:
  add new profile, or modify target profile:
      1. if profile not exist, add new;
      2. if profile exist, modify target field

  supported modes: ak, sso, console-login, iamrole, oidc, ecsrole

Examples:
  ve configure set --profile test --region cn-beijing --access-key ak --secret-key sk
  ve configure set --profile test-role --mode iamrole --region cn-beijing --access-key ak --secret-key sk --role-name YourRoleName --account-id 2100000000
  ve configure set --profile test-oidc --mode oidc --region cn-beijing --oidc-token-file /path/to/oidc/token --role-trn trn:iam::2100000000:role/YourRoleName
  ve configure set --profile test-ecs --mode ecsrole --region cn-beijing --role-name YourEcsRoleName`: `说明：
  新增配置档案或修改指定配置档案：
      1. 配置档案不存在时新增；
      2. 配置档案存在时修改指定字段

  支持的模式：ak、sso、console-login、iamrole、oidc、ecsrole

示例：
  ve configure set --profile test --region cn-beijing --access-key ak --secret-key sk
  ve configure set --profile test-role --mode iamrole --region cn-beijing --access-key ak --secret-key sk --role-name YourRoleName --account-id 2100000000
  ve configure set --profile test-oidc --mode oidc --region cn-beijing --oidc-token-file /path/to/oidc/token --role-trn trn:iam::2100000000:role/YourRoleName
  ve configure set --profile test-ecs --mode ecsrole --region cn-beijing --role-name YourEcsRoleName`,
	"credential mode (ak, sso, console-login, iamrole, oidc, ecsrole)": "凭证模式（ak、sso、console-login、iamrole、oidc、ecsrole）",
	"your access key(AK)":                                 "您的访问密钥（AK）",
	"your secret key(SK)":                                 "您的私密密钥（SK）",
	"your region":                                         "您的地域",
	"endpoint bind with region":                           "与地域绑定的接入地址",
	"endpoint resolver (auto-addressing)":                 "接入地址解析器（自动寻址）",
	"HTTP proxy URL used by the SDK when SSL is disabled": "SDK 禁用 SSL 时使用的 HTTP 代理地址",
	"HTTPS proxy URL used by the SDK":                     "SDK 使用的 HTTPS 代理地址",
	"your session token":                                  "您的会话令牌",
	"your sso session name":                               "您的 SSO 会话名称",
	"your account id (required for iamrole mode)":         "您的账号 ID（iamrole 模式必填）",
	"your role name (required for iamrole/ecsrole mode)":  "您的角色名称（iamrole/ecsrole 模式必填）",
	"path to OIDC token file (required for oidc mode)":    "OIDC 令牌文件路径（oidc 模式必填）",
	"role TRN (required for oidc mode)":                   "角色 TRN（oidc 模式必填）",
	"disable ssl":                                         "禁用 SSL",
	"use dual-stack endpoints":                            "使用双栈接入地址",
	"list all profiles":                                   "列出所有配置档案",
	"delete target profile":                               "删除指定配置档案",
	"change target profile":                               "切换到指定配置档案",
	`Description:
  list all profiles`: `说明：
  列出所有配置档案`,
	`Description:
  delete target profile`: `说明：
  删除指定配置档案`,
	`Description:
  change target profile`: `说明：
  切换到指定配置档案`,
	"SSO session [%s] configured successfully.\n": "SSO 会话 [%s] 配置成功。\n",
	"add or modify SSO session":                   "新增或修改 SSO 会话",
	`Description:
  add new SSO session, or modify target SSO session:
      1. if SSO session not exist, add new;
      2. if SSO session exist, modify target field

Examples:
  ve configure sso-session --name my-sso --start-url https://{custom}.volccloudidentity.com/userportal --region cn-beijing`: `说明：
  新增 SSO 会话或修改指定 SSO 会话：
      1. SSO 会话不存在时新增；
      2. SSO 会话存在时修改指定字段

示例：
  ve configure sso-session --name my-sso --start-url https://{custom}.volccloudidentity.com/userportal --region cn-beijing`,
	"SSO session name": "SSO 会话名称",
	"SSO start URL":    "SSO 起始地址",
	"SSO region":       "SSO 地域",
	"comma-separated SSO registration scopes (cloudidentity:account:access,offline_access)": "以逗号分隔的 SSO 注册权限范围（cloudidentity:account:access,offline_access）",
	"%s cannot be empty\n":        "%s 不能为空\n",
	"Please enter SSO Start URL:": "请输入 SSO 起始地址：",
	"SSO Start URL":               "SSO 起始地址",
	"Please enter SSO region:":    "请输入 SSO 地域：",
	"Please enter SSO registration scopes (comma-separated, allowed: %s) [%s]:":           "请输入 SSO 注册权限范围（逗号分隔，允许值：%s）[%s]：",
	"Please enter SSO registration scopes (comma-separated, allowed: %s) %s:":             "请输入 SSO 注册权限范围（逗号分隔，允许值：%s）%s：",
	"invalid SSO registration scope %q, allowed values: %s":                               "无效的 SSO 注册权限范围 %q，允许值：%s",
	"Enter profile name (press Enter to use default: {sso-role-name}-{sso-account-id}): ": "请输入配置档案名称（直接回车使用默认值：{sso-role-name}-{sso-account-id}）：",
	"SSO profile [%s] configured successfully.\n":                                         "SSO 配置档案 [%s] 配置成功。\n",
	"configure SSO type profile":                                                          "配置 SSO 类型的配置档案",
	`Description:
  configure SSO type profile with profile.mode=sso
  this command will guide you through the SSO authorization process
  and save the profile configuration to ~/.volcengine/config.json
  if the specified SSO session doesn't exist, it will be created automatically`: `说明：
  配置 profile.mode=sso 的 SSO 类型配置档案
  此命令将引导您完成 SSO 授权流程
  并将配置档案保存到 ~/.volcengine/config.json
  如果指定的 SSO 会话不存在，将自动创建`,
	"profile name": "配置档案名称",
	"Do not automatically open the browser during device authorization": "设备授权期间不自动打开浏览器",
	"SSO session already exists":                                        "SSO 会话已存在",
	"Please enter SSO session name:":                                    "请输入 SSO 会话名称：",
	"SSO session name cannot be empty":                                  "SSO 会话名称不能为空",
	"<Create new session>":                                              "<创建新会话>",
	"Select or create SSO session (type to filter, Enter to choose)":    "选择或创建 SSO 会话（输入内容筛选，按回车选择）",
	"Enter new SSO session name":                                        "请输入新的 SSO 会话名称",
	`
--------- SSO Session ----------
Name:   {{ .Name }}
Region: {{ sessionRegion .Session }}
URL:    {{ sessionStart .Session }}
Scopes: {{ sessionScopes .Session }}`: `
--------- SSO 会话 ----------
名称：  {{ .Name }}
地域：  {{ sessionRegion .Session }}
地址：  {{ sessionStart .Session }}
范围：  {{ sessionScopes .Session }}`,
	"Please enter SSO start URL:":                                                            "请输入 SSO 起始地址：",
	"SSO start URL cannot be empty":                                                          "SSO 起始地址不能为空",
	"Please enter SSO region [cn-beijing]:":                                                  "请输入 SSO 地域 [cn-beijing]：",
	"failed to save SSO session configuration: %v":                                           "保存 SSO 会话配置失败：%v",
	"Single sign-on (SSO) related operations":                                                "单点登录（SSO）相关操作",
	"Manage operations related to single sign-on (SSO), including login, configuration, etc": "管理单点登录（SSO）的登录、配置等操作",
	"Perform SSO login operations":                                                           "执行 SSO 登录操作",
	`Login via SSO, obtain the access token and store it in the cache.
This command requires specifying a configured profile, and this profile must be associated with a valid SS-session.
After a successful login, the system will automatically store the access token for subsequent operations.`: `通过 SSO 登录，获取访问令牌并将其存入缓存。
此命令需要指定已配置的配置档案，并且该配置档案必须关联有效的 SSO 会话。
登录成功后，系统会自动保存访问令牌供后续操作使用。`,
	`  # Login to SSO using the specified profile
  volcengine-cli sso login --profile my-sso-profile
  # Login to SSO using the specified sso-session
  volcengine-cli sso login --sso-session my-sso-session`: `  # 使用指定配置档案登录 SSO
  volcengine-cli sso login --profile my-sso-profile
  # 使用指定 SSO 会话登录
  volcengine-cli sso login --sso-session my-sso-session`,
	"the configuration file cannot be loaded":                                      "无法加载配置文件",
	"the specified profile was not found: %s":                                      "未找到指定配置档案：%s",
	"the specified profile is not of sso type":                                     "指定配置档案不是 SSO 类型",
	"the specified profile does not have sso-session configured":                   "指定配置档案未配置 SSO 会话",
	"the specified sso-session was not found: %s":                                  "未找到指定 SSO 会话：%s",
	"the specified sso-session is invalid: %s":                                     "指定 SSO 会话无效：%s",
	"no sso-session configured":                                                    "未配置 SSO 会话",
	"login failed for sso-session [%s]: %v\n":                                      "SSO 会话 [%s] 登录失败：%v\n",
	"login successfully for sso-session [%s]\n":                                    "SSO 会话 [%s] 登录成功\n",
	"login successfully":                                                           "登录成功",
	"Specify the name of the configuration file to be used":                        "指定要使用的配置档案名称",
	"Specify the SSO session to use when no profile is provided":                   "未提供配置档案时指定要使用的 SSO 会话",
	"Select SSO session (type to filter, Enter to choose)":                         "选择 SSO 会话（输入内容筛选，按回车选择）",
	"All SSO sessions":                                                             "所有 SSO 会话",
	"Select SSO session to logout (type to filter, Enter to choose)":               "选择要退出的 SSO 会话（输入内容筛选，按回车选择）",
	"failed to logout some sso sessions: %s":                                       "部分 SSO 会话退出失败：%s",
	"Perform SSO logout operations":                                                "执行 SSO 退出操作",
	"Logout from SSO by revoking the cached token and clearing local credentials.": "通过撤销缓存令牌并清除本地凭证退出 SSO。",
	`  # Logout SSO by profile
  volcengine-cli sso logout --profile my-sso-profile
  # Logout SSO by sso-session
  volcengine-cli sso logout --sso-session my-sso-session`: `  # 按配置档案退出 SSO
  volcengine-cli sso logout --profile my-sso-profile
  # 按 SSO 会话退出
  volcengine-cli sso logout --sso-session my-sso-session`,
	"logout successfully":                                           "退出成功",
	"Specify the SSO session to log out":                            "指定要退出的 SSO 会话",
	"To authorize, open the following URL in your browser:\n\n%s\n": "请在浏览器中打开以下地址完成授权：\n\n%s\n",
	"Attempting to open your default browser.":                      "正在尝试打开默认浏览器。",
	"If the browser does not open or you want to authorize from another device, open the following URL:\n\n%s\n": "如果浏览器未打开，或需要在其他设备上授权，请打开以下地址：\n\n%s\n",
	"Failed to open the browser automatically: %v\n":                                                             "自动打开浏览器失败：%v\n",
	"Please complete authorization promptly to avoid timeout. This device code expires in %d seconds.\n":         "请及时完成授权以免超时。此设备码将在 %d 秒后过期。\n",
	"SSO profile [%s] has been configured successfully\n":                                                        "SSO 配置档案 [%s] 配置成功\n",
	"Select account (type to filter, Enter to choose)":                                                           "选择账号（输入内容筛选，按回车选择）",
	"Select role (type to filter, Enter to choose)":                                                              "选择角色（输入内容筛选，按回车选择）",
	"Show help for %s":                                               "显示 %s 的帮助",
	"the SSO session must be specified":                              "必须指定 SSO 会话",
	"there is no SSO session named %s in the configuration file":     "配置文件中不存在名为 %s 的 SSO 会话",
	"failed to refresh stsToken: failed to obtain the config in ctx": "刷新 stsToken 失败：无法从上下文获取配置",
	"failed to refresh stsToken: profile is nil":                     "刷新 stsToken 失败：配置档案为空",
	"the start URL of SSO session %s is not configured":              "SSO 会话 %s 未配置起始地址",
	"failed to get role credentials: %w":                             "获取角色凭证失败：%w",
	"SSO access token cannot be refreshed because client credentials are missing; please log in using the `sso login` command":  "缺少客户端凭证，无法刷新 SSO 访问令牌；请使用 `sso login` 命令登录",
	"SSO access token cannot be refreshed because client registration has expired; please log in using the `sso login` command": "客户端注册已过期，无法刷新 SSO 访问令牌；请使用 `sso login` 命令登录",
	"failed to start device authorization: %w":                                                                           "启动设备授权失败：%w",
	"failed to start device authorization: verificationURI is empty":                                                     "启动设备授权失败：verificationURI 为空",
	"failed to poll access token: %w":                                                                                    "轮询访问令牌失败：%w",
	"authorization has timed out. Please try again":                                                                      "授权已超时，请重试",
	"no cached access token found; please log in using the `sso login` command":                                          "未找到缓存的访问令牌；请使用 `sso login` 命令登录",
	"SSO access token cannot be refreshed because refresh token is missing; please log in using the `sso login` command": "缺少刷新令牌，无法刷新 SSO 访问令牌；请使用 `sso login` 命令登录",
	"failed to refresh SSO access token; please log in using the `sso login` command: %w":                                "刷新 SSO 访问令牌失败；请使用 `sso login` 命令登录：%w",
	"currently, only device code authentication is supported":                                                            "当前仅支持设备码认证",
	"failed to obtain the access token: %v":                                                                              "获取访问令牌失败：%v",
	"failed to select the account and role: %v":                                                                          "选择账号和角色失败：%v",
	"access token is empty, please login again":                                                                          "访问令牌为空，请重新登录",
	"no available accounts found for the current user":                                                                   "当前用户没有可用账号",
	"no roles available under account %s":                                                                                "账号 %s 下没有可用角色",
	"failed to get access token: %w":                                                                                     "获取访问令牌失败：%w",
	"failed to list accounts: %w":                                                                                        "获取账号列表失败：%w",
	"failed to list roles for account %s: %w":                                                                            "获取账号 %s 的角色列表失败：%w",
	"failed to read access token cache: %w":                                                                              "读取访问令牌缓存失败：%w",
	"failed to parse access token expiry: %w":                                                                            "解析访问令牌到期时间失败：%w",
	"your access token has expired. Please log in again using the `sso login` command":                                   "访问令牌已过期，请使用 `sso login` 命令重新登录",
	"the SSO information is incomplete. Please configure the profile first":                                              "SSO 信息不完整，请先配置配置档案",
	"the sign-in URL of SSO session %s is not configured":                                                                "SSO 会话 %s 未配置登录地址",
	"token cache is empty":                                                                                               "令牌缓存为空",
	"client credentials are missing in the cache, please login first":                                                    "缓存中缺少客户端凭证，请先登录",
	"failed to remove token cache file: %v":                                                                              "删除令牌缓存文件失败：%v",
	`To load completions:

Bash:

  $ source <(%[1]s completion bash)

  # To load completions for each session, execute once:
  # Linux:
  $ %[1]s completion bash > /etc/bash_completion.d/%[1]s
  # macOS:
  $ %[1]s completion bash > $(brew --prefix)/etc/bash_completion.d/%[1]s

Zsh:

  # If shell completion is not already enabled in your environment,
  # you will need to enable it.  You can execute the following once:

  $ echo "autoload -U compinit; compinit" >> ~/.zshrc

  # To load completions for each session, execute once:
  $ %[1]s completion zsh > "${fpath[1]}/_%[1]s"

  # You will need to start a new shell for this setup to take effect.

fish:

  $ %[1]s completion fish | source

  # To load completions for each session, execute once:
  $ %[1]s completion fish > ~/.config/fish/completions/%[1]s.fish

PowerShell:

  PS> %[1]s completion powershell | Out-String | Invoke-Expression

  # To load completions for every new session, run:
  PS> %[1]s completion powershell > %[1]s.ps1
  # and source this file from your PowerShell profile.
`: `加载自动补全：

Bash：

  $ source <(%[1]s completion bash)

  # 为每个会话加载自动补全，只需执行一次：
  # Linux：
  $ %[1]s completion bash > /etc/bash_completion.d/%[1]s
  # macOS：
  $ %[1]s completion bash > $(brew --prefix)/etc/bash_completion.d/%[1]s

Zsh：

  # 如果当前环境尚未启用 Shell 自动补全，需要先启用。以下命令只需执行一次：

  $ echo "autoload -U compinit; compinit" >> ~/.zshrc

  # 为每个会话加载自动补全，只需执行一次：
  $ %[1]s completion zsh > "${fpath[1]}/_%[1]s"

  # 需要启动新的 Shell 才能使此设置生效。

fish：

  $ %[1]s completion fish | source

  # 为每个会话加载自动补全，只需执行一次：
  $ %[1]s completion fish > ~/.config/fish/completions/%[1]s.fish

PowerShell：

  PS> %[1]s completion powershell | Out-String | Invoke-Expression

  # 为每个新会话加载自动补全，请运行：
  PS> %[1]s completion powershell > %[1]s.ps1
  # 并在 PowerShell 配置文件中引入此文件。
`,
	"no profile created": "尚未创建配置档案",
	"no profile name specified, show current profile: [%v]\n":                              "未指定配置档案名称，显示当前配置档案：[%v]\n",
	"*** current profile: %v ***\n":                                                        "*** 当前配置档案：%v ***\n",
	"configuration profile %v not found":                                                   "未找到配置档案 %v",
	"delete current profile, set new current profile to [%v]\n":                            "已删除当前配置档案，新的当前配置档案为 [%v]\n",
	"mode %q requires --access-key":                                                        "模式 %q 需要 --access-key",
	"mode %q requires --secret-key":                                                        "模式 %q 需要 --secret-key",
	"mode %q requires login-session; run 've login' first":                                 "模式 %q 需要 login-session；请先运行 've login'",
	"mode %q requires --role-name":                                                         "模式 %q 需要 --role-name",
	"mode %q requires --account-id":                                                        "模式 %q 需要 --account-id",
	"mode %q requires --oidc-token-file":                                                   "模式 %q 需要 --oidc-token-file",
	"mode %q requires --role-trn":                                                          "模式 %q 需要 --role-trn",
	"unsupported mode %q, supported modes: ak, sso, console-login, iamrole, oidc, ecsrole": "不支持模式 %q，支持的模式：ak、sso、console-login、iamrole、oidc、ecsrole",
	`
--------- Account ----------
Name:   {{ .AccountName }}
ID:     {{ .AccountID }}`: `
--------- 账号 ----------
名称：{{ .AccountName }}
ID：  {{ .AccountID }}`,
	`
--------- Role ----------
Name:    {{ .RoleName }}
Account: {{ .AccountID }}`: `
--------- 角色 ----------
名称：{{ .RoleName }}
账号：{{ .AccountID }}`,
	"creating custom cache directory %s: %w":                         "创建自定义缓存目录 %s 失败：%w",
	"getting config directory: %w":                                   "获取配置目录失败：%w",
	"creating cache directory %s: %w":                                "创建缓存目录 %s 失败：%w",
	"marshalling login cache: %w":                                    "序列化登录缓存失败：%w",
	"creating temp file: %w":                                         "创建临时文件失败：%w",
	"writing temp cache file: %w":                                    "写入临时缓存文件失败：%w",
	"writing login cache %s: %w":                                     "写入登录缓存 %s 失败：%w",
	"closing temp cache file: %w":                                    "关闭临时缓存文件失败：%w",
	"setting cache file permissions: %w":                             "设置缓存文件权限失败：%w",
	"renaming temp cache file: %w":                                   "重命名临时缓存文件失败：%w",
	"reading cache file %s: %w":                                      "读取缓存文件 %s 失败：%w",
	"parsing cache file %s: %w":                                      "解析缓存文件 %s 失败：%w",
	"id_token is empty":                                              "id_token 为空",
	"id_token does not have a valid JWT structure":                   "id_token 不具有有效的 JWT 结构",
	"base64-decoding JWT payload: %w":                                "Base64 解码 JWT 载荷失败：%w",
	"parsing JWT payload JSON: %w":                                   "解析 JWT 载荷 JSON 失败：%w",
	`id_token JWT payload does not contain a "trn" claim`:            "id_token 的 JWT 载荷不包含 \"trn\" 声明",
	"no configuration loaded":                                        "未加载配置",
	"profile %q not found in config":                                 "配置中未找到配置档案 %q",
	"profile %q does not have a login_session; run 've login' first": "配置档案 %q 没有 login_session；请先运行 've login'",
	"no active session. Please run 've login' first":                 "没有有效会话，请先运行 've login'",
	"parsing cached STS credentials: %w":                             "解析缓存的 STS 凭证失败：%w",
	"parsing issued_at %q: %w":                                       "解析 issued_at %q 失败：%w",
	"no refresh token available. Session expired. Please run 've login' to re-authenticate": "没有可用的刷新令牌，会话已过期；请运行 've login' 重新认证",
	"failed to refresh session token. Please run 've login' to re-authenticate. %w":         "刷新会话令牌失败；请运行 've login' 重新认证。%w",
	"parsing refreshed STS credentials: %w":                                                 "解析刷新后的 STS 凭证失败：%w",
	"Warning: failed to update login cache: %v\n":                                           "警告：更新登录缓存失败：%v\n",
	"Warning: failed to update SSO token cache: %v\n":                                       "警告：更新 SSO token 缓存失败：%v\n",
	"console oauth request failed: %s %s":                                                   "控制台 OAuth 请求失败：%s %s",
	"request cannot be nil":                                                                 "请求不能为空",
	"grant_type is required":                                                                "必须提供 grant_type",
	"client_id is required":                                                                 "必须提供 client_id",
	"refresh_token is required for refresh_token grant":                                     "refresh_token 授权必须提供 refresh_token",
	"device_code is required for device code grant":                                         "设备码授权必须提供 device_code",
	"unsupported grant_type: %s":                                                            "不支持 grant_type：%s",
	"failed to build request: %w":                                                           "构建请求失败：%w",
	"request failed: %w":                                                                    "请求失败：%w",
	"failed to read response: %w":                                                           "读取响应失败：%w",
	"failed to decode oauth response (status %d, requestId: %s): %w":                        "解析 OAuth 响应失败（状态码 %d，requestId：%s）：%w",
	"ExchangeToken succeeded but response was empty":                                        "ExchangeToken 成功但响应为空",
	"device authorization response missing device_code":                                     "设备授权响应缺少 device_code",
	"device authorization response missing user_code":                                       "设备授权响应缺少 user_code",
	"device authorization response missing verification_uri":                                "设备授权响应缺少 verification_uri",
	"device authorization response has invalid expires_in":                                  "设备授权响应中的 expires_in 无效",
	"access_token is empty":                                                                 "access_token 为空",
	"failed to parse STS credentials from access_token: %w":                                 "从 access_token 解析 STS 凭证失败：%w",
	"parsed STS credentials missing access_key_id":                                          "解析后的 STS 凭证缺少 access_key_id",
	"parsed STS credentials missing secret_access_key":                                      "解析后的 STS 凭证缺少 secret_access_key",
	"parsed STS credentials missing session_token":                                          "解析后的 STS 凭证缺少 session_token",
	"failed to create temp file: %w":                                                        "创建临时文件失败：%w",
	"failed to set cache file permissions: %w":                                              "设置缓存文件权限失败：%w",
	"failed to write cache file: %w":                                                        "写入缓存文件失败：%w",
	"failed to close cache file: %w":                                                        "关闭缓存文件失败：%w",
	"failed to replace cache file: %w":                                                      "替换缓存文件失败：%w",
	"failed to open the cache file: %v":                                                     "打开缓存文件失败：%v",
	"failed to build registration cache key: %w":                                            "生成注册缓存键失败：%w",
	"failed to open client cache file: %v":                                                  "打开客户端缓存文件失败：%v",
	"failed to close the client cache file: %v":                                             "关闭客户端缓存文件失败：%v",
	"failed to read the client cache: %v":                                                   "读取客户端缓存失败：%v",
	"client registration is empty":                                                          "客户端注册信息为空",
	"failed to create the cache directory: %v":                                              "创建缓存目录失败：%v",
	"failed to encode the token cache: %v":                                                  "编码 token 缓存失败：%v",
	"failed to register client: %w":                                                         "注册客户端失败：%w",
	"failed to persist client registration: %w":                                             "持久化客户端注册信息失败：%w",
	"failed to cache client credentials: %w":                                                "缓存客户端凭证失败：%w",
	"client registration is required to store token":                                        "保存令牌需要客户端注册信息",
	"client registration is required to create token":                                       "创建令牌需要客户端注册信息",
	"client registration is required to refresh token":                                      "刷新令牌需要客户端注册信息",
	"client registration is required to start device authorization":                         "启动设备授权需要客户端注册信息",
	"failed to decode token response (status %d, requestId: %s): %w":                        "解析令牌响应失败（状态码 %d，requestId：%s）：%w",
	"--args must be valid JSON":                                                             "--args 必须是合法的 JSON",
	"--enable-run-script is only supported with the stdio transport; network transports would expose local code execution": "--enable-run-script 仅支持 stdio 传输；网络传输会暴露本机代码执行能力",
	"--manifest-sha256 requires --manifest":                                                                 "--manifest-sha256 需要同时指定 --manifest",
	"Absolute path of the CPython 3.9+ interpreter for run_script":                                          "run_script 使用的 CPython 3.9+ 解释器绝对路径",
	"Download, verify and activate the pinned CPython runtime for this platform":                            "下载、校验并启用当前平台固定版本的 CPython 运行时",
	"Enable run_script: trusted local Python execution with your OS privileges (stdio only, not a sandbox)": "启用 run_script：以当前系统用户权限执行受信任的本地 Python（仅 stdio，非沙箱）",
	"Expected SHA-256 of the runtime manifest":                                                              "运行时清单的预期 SHA-256",
	"Install and inspect the Python runtime used by run_script":                                             "安装和查看 run_script 使用的 Python 运行时",
	"Installing CPython %s for %s (%d bytes, SHA-256 %s) from %s\n":                                         "正在安装 CPython %s（%s，%d 字节，SHA-256 %s），来源：%s\n",
	"JSON value exposed to the script as args":                                                              "以 args 形式传给脚本的 JSON 值",
	"Limit for each API call":                                                                               "单次 API 调用的超时",
	"Maximum API calls for the run":                                                                         "本次运行的最大 API 调用次数",
	"Maximum API calls in flight at once":                                                                   "同时进行中的最大 API 调用数",
	"Python script file, or - to read standard input":                                                       "Python 脚本文件，或使用 - 从标准输入读取",
	"Run a Python script with the same contract as the MCP run_script tool: await call_api(service, version, api, parameters=None, region=None), the args global and the result global.\nThe script runs as trusted local code with your OS privileges; it is not a sandbox. Set VOLCENGINE_SCRIPT_RUN_ENABLED=true to enable this command.\nThe JSON report, including the call journal, is written to stdout.": "按与 MCP run_script 工具相同的约定运行 Python 脚本：await call_api(service, version, api, parameters=None, region=None)、全局变量 args 和全局变量 result。\n脚本作为受信任的本地代码以当前系统用户权限运行，不是沙箱。设置 VOLCENGINE_SCRIPT_RUN_ENABLED=true 后才能使用此命令。\nJSON 报告（含调用日志）输出到标准输出。",
	"Run a trusted local Python script that orchestrates API calls":                  "运行编排 API 调用的受信任本地 Python 脚本",
	"Run multi-API Python scripts and manage their Python runtime":                   "运行多 API 编排 Python 脚本并管理其 Python 运行时",
	"Runtime manifest HTTPS URL or local file (default: the manifest built into ve)": "运行时清单的 HTTPS 地址或本地文件（默认使用 ve 内置清单）",
	"safety policy requires confirmation for: %s %s. The call was not sent and the run was stopped; the script needs approval as a whole.\nSTOP: Briefly explain what the whole script does, including every operation it may change, ask to continue, then end this turn and wait for a NEW user reply. Do not perform the operations another way, such as one by one with call_api.\nOnly after approval, run the same script with unchanged code and args and yes=true (ve script run: --yes) ONCE. Calls in the journal with status ok or unknown, and failed calls with a server-side error such as InternalError or ServiceUnavailable, may already have changed resources; tell the user the approved run sends them again, and where possible check their real state with read-only APIs first. Discard approval after that run, even on failure.": "安全策略要求确认以下操作：%s %s。该调用未发送，运行已停止；脚本需要整体确认。\n停止：简要说明整个脚本做什么，包括它可能变更的每个操作，询问是否继续，结束当前轮次并等待用户的新回复。不要用其他方式执行这些操作，例如用 call_api 逐个执行。\n仅在确认后，用相同的代码和参数并设置 yes=true（ve script run 使用 --yes）重新运行该脚本，仅一次。调用记录中状态为 ok 或 unknown 的调用，以及以服务端错误（如 InternalError、ServiceUnavailable）失败的调用，可能已经变更了资源，请告知用户批准后的运行会再次发送这些调用，并尽量先用只读 API 确认它们的实际状态。该次运行后即丢弃批准，即使失败。",
	"Approve the whole script: calls that safety policy confirm rules protect are sent (deny rules still apply)": "整体批准脚本：发送受安全策略 confirm 规则保护的调用（deny 规则仍然生效）",
	"script run ended with status %s":                   "脚本运行结束，状态为 %s",
	"Show the Python runtime that run_script would use": "显示 run_script 将使用的 Python 运行时",
	"the credential identity changed during the run (profile, credential source or identity); the run was stopped and no further API calls were sent": "运行期间凭证身份发生变化（profile、凭证来源或身份）；运行已停止，未再发送任何 API 调用",
	"the script exceeds %d bytes": "脚本超过 %d 字节",
	"unsupported API %s.%s; use search_api to find supported service codes and actions":                                                                  "不支持的 API %s.%s；请使用 search_api 查找支持的 service code 和 action",
	"ve script run executes trusted local Python code with your OS privileges and is not a sandbox; set VOLCENGINE_SCRIPT_RUN_ENABLED=true to enable it": "ve script run 以当前系统用户权限执行受信任的本地 Python 代码，不是沙箱；设置 VOLCENGINE_SCRIPT_RUN_ENABLED=true 后启用",
	"Wall-clock limit for the whole run":                "整个运行的总时长上限",
	"no Python interpreter was selected for run_script": "run_script 尚未选定 Python 解释器",
	"the selected Python interpreter %s is no longer available; restart the MCP server or rerun the command to select an interpreter again":                                                                                                     "已选定的 Python 解释器 %s 已不可用；请重启 MCP 服务或重新执行命令以重新选择解释器",
	"the run_script Python runtime is not prepared: no usable CPython 3.9+ (python3 or python) was found on PATH and no ve-managed runtime is installed; install Python 3.9+, run 've script runtime install', or set VOLCENGINE_SCRIPT_PYTHON": "run_script 的 Python 运行时尚未准备：PATH 中未找到可用的 CPython 3.9+（python3 或 python），也未安装 ve 管理的运行时；请安装 Python 3.9+、执行 've script runtime install'，或设置 VOLCENGINE_SCRIPT_PYTHON",
	"--args and --args-file cannot be used together":                                                                    "--args 和 --args-file 不能同时使用",
	"--args-file must contain valid JSON":                                                                               "--args-file 的内容必须是合法 JSON",
	"File holding the JSON value exposed to the script as args":                                                         "包含脚本 args 全局变量 JSON 值的文件",
	"OAuth authorization server identifier for metadata discovery, when the metadata is not served under the issuer":    "用于发现元数据的 OAuth 授权服务器标识，适用于元数据不在 issuer 下提供的情况",
	"Authorize URL of the upstream OAuth application the MCP server proxies logins to":                                  "MCP 服务代理登录时使用的上游 OAuth 应用授权地址",
	"Token URL of the upstream OAuth application":                                                                       "上游 OAuth 应用的 Token 地址",
	"Userinfo URL that validates upstream access tokens":                                                                "用于校验上游 Access Token 的 Userinfo 地址",
	"Client ID of the upstream OAuth application":                                                                       "上游 OAuth 应用的 Client ID",
	"File holding the upstream client secret (or set VOLCENGINE_MCP_OAUTH_UPSTREAM_CLIENT_SECRET)":                      "保存上游 Client Secret 的文件（也可设置 VOLCENGINE_MCP_OAUTH_UPSTREAM_CLIENT_SECRET）",
	"Scopes requested from the upstream OAuth application":                                                              "向上游 OAuth 应用申请的 scope",
	"Client authentication at the upstream token URL: client_secret_post (default) or client_secret_basic":              "上游 Token 地址的客户端认证方式：client_secret_post（默认）或 client_secret_basic",
	"Client redirect URIs the OAuth proxy allows besides loopback ones":                                                 "OAuth 代理除回环地址外允许的客户端回调地址",
	"Development only: allow a plain HTTP --base-url on a non-loopback host with OAuth; tokens then travel unencrypted": "仅用于开发：OAuth 模式下允许非回环地址使用 HTTP 的 --base-url；Token 将以明文传输",
	"Apply an official safety policy preset":                                                                            "应用官方安全策略预设",
	"Apply an official safety policy preset and enable the policy.\nconfirm-writes allows read APIs (Describe, List, Get, Query and other read verbs) and requires confirmation for everything else, including reads that issue credentials, reveal secrets, open consoles or return upload URLs.\nconfirm-deletes requires confirmation for destructive or irreversible operations (Delete, Remove, Terminate, Release, Restore, Reset and similar) and allows everything else.\ndeny-writes is confirm-writes with every confirmation turned into a denial: only read APIs run, and no approval unlocks anything else.\nWhen rules already exist, choose --overwrite to replace them or --append to add the preset after them; an interactive terminal asks when neither is given.": "应用官方安全策略预设并启用安全策略。\nconfirm-writes 放行读接口（Describe、List、Get、Query 等读类动词），其他操作都需要确认，包括签发凭证、读取密钥、打开控制台或返回上传地址的读接口。\nconfirm-deletes 对破坏性或不可逆操作（Delete、Remove、Terminate、Release、Restore、Reset 等）要求确认，其他操作放行。\ndeny-writes 与 confirm-writes 名单相同，但把所有需要确认的操作改为拒绝：只能调用只读 API，任何确认都无法放行其他操作。\n已有规则时，使用 --overwrite 替换，或使用 --append 追加到现有规则之后；两者都未指定时，交互式终端会询问。",
	"unknown safety policy preset %q; available presets: %s":                                                                  "未知的安全策略预设 %q；可用的预设：%s",
	"--overwrite and --append cannot be used together":                                                                        "--overwrite 和 --append 不能同时使用",
	"Cancelled; the safety policy was not changed.":                                                                           "已取消，安全策略未修改。",
	"Applied the %s safety policy preset: %d rules, policy enabled.\n":                                                        "已应用 %s 安全策略预设：共 %d 条规则，安全策略已启用。\n",
	"Replace existing rules with the preset":                                                                                  "用预设替换现有规则",
	"Keep existing rules and add the preset after them":                                                                       "保留现有规则，并把预设追加在其后",
	"the safety policy already has %d rules; rerun with --overwrite to replace them or --append to keep them":                 "安全策略已有 %d 条规则；请使用 --overwrite 替换，或使用 --append 保留现有规则",
	"The safety policy already has %d rules. [o]verwrite, [a]ppend or [c]ancel? ":                                             "安全策略已有 %d 条规则。[o] 覆盖，[a] 追加，[c] 取消？",
	"Warning: the existing rule %s=%s matches every operation before the preset; remove it for the preset to take effect.\n":  "警告：现有规则 %s=%s 会先于预设匹配所有操作；删除它后预设才会生效。\n",
	"OAuth settings are configured but --oauth (VOLCENGINE_MCP_OAUTH) is not enabled; enable it or remove the OAuth settings": "已配置 OAuth 相关参数但未启用 --oauth（VOLCENGINE_MCP_OAUTH）；请启用 OAuth 或删除这些参数",
}
