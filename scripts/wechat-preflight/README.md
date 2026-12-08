# 微信文章定位与草稿写入：本地 Node 原型

提供两个独立入口：已发表文章定位，以及新建测试草稿并重新打开核对。不接 Go，不发表文章，不需要先加载 Wechatsync 插件；这是网页自动化验证，尚未证明插件联动。

## 草稿写入验证

```powershell
cd D:\desktop\blogs\scripts\wechat-preflight
node draft-cli.mjs --channel chrome --account "公众号名称"
```

通过正常后台页面进入草稿箱、打开空白文章编辑器，填写带 `【同步验证】` 标记的中文标题、正文和程序生成的测试图片，然后只点击一次“保存为草稿”。必须与 `--account` 指定账号一致。可用 `--text-only` 省略图片。不要将该命令当作无副作用检查：每次成功运行会留下一个新测试稿，不会自动删除。

微信返回草稿 ID 后，程序在新页面重新打开草稿核对标题、正文和图片，全部符合才报告 `draft_verified`。上传图片会进入本人微信素材存储。保存结果为 `unknown` 或 `saved_unverified` 时，先根据 `.local/reports/draft-*.json` 中的测试标题核对草稿箱，**不要直接重跑**；程序不会自动重试不确定的写入。保存前后的状态持续记录，不记录 Cookie、后台 token 或完整编辑链接。

遇到登录失效、页面变化或微信额外确认时停止并报告。2026-10-18 已在本人公众号 bba70 实测：草稿 `100000010` 的中文标题、正文和 1 张图片保存后回读一致，并在草稿箱列表确认存在。当前只证明测试文章的网页写入路径；博客内容转换、复杂排版与插件联动尚未实现。

## 运行

需要 Node.js 20+。PowerShell：

```powershell
cd D:\desktop\blogs\scripts\wechat-preflight
npm ci
npm run browser:install
npm start
```

也可以使用已安装的 Chrome，省去下载 Chromium：

```powershell
node cli.mjs --channel chrome
```

程序会弹出一个使用**独立配置目录**的浏览器。在该窗口中正常扫码、确认并选择公众号。程序尝试读取“已发表／发表记录”；如果入口无法自动识别，请在此浏览器里点击该入口，程序会继续捕获真实页面响应。没有猜测或直接调用 private API 的备用路径。

找到文章后终端显示序号，输入序号核对。后台公众号名称无法自动识别时，程序会要求输入名称用于核对，也可以用 `--account` 指定。按完整标题查找：

```powershell
node cli.mjs --channel chrome --title "完整文章标题" --account "公众号名称" --max-pages 5
node cli.mjs --channel chrome --title "完整文章标题" --date 2026-10-18 --account "公众号名称"
```

标题必须精确匹配；同名文章不会取第一篇，需增加日期或手动选择明确的列表项。`--max-pages` 默认 3、上限 20；未找到只表示**本次扫描范围**未找到，不表示全部历史不存在。分页结构无法识别时报告 `pagination_not_identified`，不会声称历史列表扫描完整。

仅核对已有公开链接（A 层验证，不代表从列表发现）：

```powershell
node cli.mjs --channel chrome --url "https://mp.weixin.qq.com/s/真实文章路径" --title "完整文章标题" --account "公众号名称"
```

## 成功证据

程序读取已发表响应中的单篇标题、地址及可识别的时间，支持多篇图文；也可读取列表上的公开文章链接。目标页必须有预期标题、可识别的公众号和非空正文/媒体，才继续用第二个专用标签页重新打开核对。不会读取碰巧处于活动状态的其他标签页。

报告记录候选来源、扫描页数、覆盖边界、实际文章 URL、标题、公众号、正文长度以及重新打开的结果。来源中的 `update_time` 不会被当作发表日期。页面/API 结构与真实账号的覆盖仍需实际验证。

## 登录诊断与持续性观察（只读）

`session-cli.mjs` 只判断登录状态，不注销、不清除 Cookie、不创建草稿，也不刷新登录二维码；用于总方案 T01/T02 的会话诊断与持续性实验。

```powershell
# 单次只读检查（B 组语义：正常访问后台再判断）
node session-cli.mjs --channel chrome

# A 组：建立基线后空闲不刷新，按检查点读取当前页面信号，最后一轮做一次正常只读访问
node session-cli.mjs --channel chrome --group A --observe-hours 8

# B 组：同一进程内按检查点做正常只读访问
node session-cli.mjs --channel chrome --account "公众号名称" --observe-hours 8

# C 组：在指定检查点正常关闭并重启，记录重启前后状态
node session-cli.mjs --channel chrome --group C --observe-hours 8 --restart-at-minutes 120
```

检查点默认 `0,15,30,60,120,240,480` 分钟；`--probe published` 会把只读访问刷新到已发表列表。状态取值：`ready`（已识别后台账号）、`waiting_scan`（登录页或提示重新登录）、`qr_expired`（二维码过期）、`needs_attention`（平台验证或未完成公众号选择）、`account_mismatch`、`network_error`、`timeout`（加载过慢）、`cancelled`。网络失败和加载过慢单独分类，不会被当成登录过期。

报告写入 `.local/reports/session-<id>.json`，只包含检查时间、状态、页面类型、账号核对结果、Cookie 数量/会话属性/过期时间、进程实例 ID、浏览器与 Node 版本、profile 路径摘要，不写 Cookie 值、token、完整后台 URL 或异常堆栈。未运行的检查点不出现在报告里，`--observe-minutes 0`（默认）只做一次检查；单次检查需要等待本人扫码时加 `--wait-for-login`，观察模式自动等待基线登录。HTTP 错误不会被误判为登录失效，账号尚未识别时返回 `needs_attention/account_unverified`；只有每个检查点都 `ready` 且观察按计划结束时进程才以 0 退出。真实持续性结论必须来自实际运行，不能由离线测试代替。

## 本地数据与退出

- `.local/browser-profile/`：专用登录会话。不要提交、打包分享或同步到公共目录；需要重新登录时先退出程序，再自行移除这个专用目录。
- `.local/reports/`：脱敏 JSON 验证报告。只记录允许的公开文章 URL，不输出 Cookie、后台 token、后台 URL、原始响应或 Playwright 异常堆栈。
- 两者都由本目录 `.gitignore` 忽略。不会使用用户日常浏览器配置，不会关闭用户原有窗口。
- `Ctrl+C` 退出，成功或失败后程序自动关闭自己创建的浏览器，保留专用登录状态。
- 公众号登录默认等待 10 分钟；可通过 `--login-timeout 900` 调整。二维码过期、额外验证和账号选择由本人在正常页面处理，不绕过登录验证。

这是本地 CLI，尚不支持服务器部署、远程二维码页面、定时扫描、插件提取联动或博客写入。

## 检查

```powershell
npm run check
npm test
```

测试包括真实响应结构的离线夹具、公开链接过滤、同名歧义、分页、多标签页/公众号身份核对，以及登录状态分类（登录页、二维码过期、未完成账号选择、平台验证、账号不匹配、网络失败、加载过慢）与报告脱敏检查。浏览器测试使用本地拦截页面，不访问真实微信账号；不能替代本人扫码实测。

如果未安装 Playwright Chromium，可显式用 Chrome 跑浏览器测试：

```powershell
$env:PREFLIGHT_TEST_CHANNEL = 'chrome'
npm test
```
