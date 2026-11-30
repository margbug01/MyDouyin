<div align="center">

<p>
  <img src="docs/douyin-icon.png" width="80" height="80" alt="MyDouyin 抖音原生桌面客户端图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/hongguo-icon.png" width="80" height="80" alt="MyHongguo 红果短剧桌面模式图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/tiktok-icon.png" width="80" height="80" alt="MyTikTok 桌面模式图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/bilibili-icon.png" width="80" height="80" alt="MyBili 哔哩哔哩桌面模式图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/youtube-icon.png" width="80" height="80" alt="MyYouTube 桌面模式图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/renren-icon.png" width="80" height="80" alt="MyRenren 人人视频桌面模式图标">
</p>

# MyDouyin · MyHongguo · MyTikTok · MyBili · MyYouTube · MyRenren

**开源原生六合一视频桌面客户端（macOS / Windows）**

**MyDouyin** 是基于 Go 与 [MyGo](https://github.com/egoist/mygo) 构建的轻量原生桌面软件，在一个窗口内集成 **抖音（MyDouyin）**、**红果短剧（MyHongguo）**、**TikTok（MyTikTok）**、**哔哩哔哩（MyBili）**、**YouTube（MyYouTube）** 与 **人人视频（MyRenren）** 六种模式，原生支持 **macOS（Apple Silicon）** 与 **Windows 10/11（x64）**。无需 Electron、无需安卓模拟器、无需额外安装 FFmpeg、Node/Deno、yt-dlp 或 HEVC 商店扩展，打开即可通过系统硬件解码观看六大平台内容，国内四端直连与海外两端代理自动隔离。

**简体中文** · [English](README.en.md)

[![最新版本](https://img.shields.io/github/v/release/margbug01/MyDouyin?style=flat-square&label=%E6%9C%80%E6%96%B0%E7%89%88%E6%9C%AC&color=fe2c55)](https://github.com/margbug01/MyDouyin/releases/latest) ![macOS Apple Silicon](https://img.shields.io/badge/macOS-Apple%20Silicon-111111?style=flat-square&logo=apple&logoColor=white) ![Windows 10/11 x64](https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-0078d4?style=flat-square) ![Go + MyGo](https://img.shields.io/badge/Go-MyGo%20Native-00add8?style=flat-square&logo=go&logoColor=white) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/mydouyin)

**[下载最新版](https://github.com/margbug01/MyDouyin/releases/latest)** · [产品定义](#mydouyin-六模式桌面客户端是什么) · [对比传统方案](#为什么用-mydouyin-替代网页版electron-客户端或安卓模拟器) · [抖音](#抖音模式mydouyin引力场原生播放直播与评论) · [红果短剧](#红果短剧模式myhongguo电脑端免登录看免费短剧与漫剧) · [TikTok](#tiktok-模式mytiktokfor-you多语言字幕翻译直播与海外代理) · [哔哩哔哩](#哔哩哔哩模式mybili视频番剧分段弹幕直播与扫码登录) · [YouTube](#youtube-模式myyoutube纯-go-sabr-播放中英双语字幕与一键授权) · [人人视频](#人人视频模式myrenren美剧韩剧电影弹幕与原生续播) · [性能实测](#实测性能与资源占用数据) · [安装指南](#如何在-macos-与-windows-上安装与更新) · [常见问题](#常见问题faq)

<br>

<img src="docs/screenshots/hero.webp" width="880" alt="MyDouyin 抖音桌面客户端引力场首页截图，展示极净瓷白浅色与纯黑黑洞深色双主题及左侧悬浮导航栏">

</div>

> [!IMPORTANT]
> MyDouyin 是个人开源项目，与抖音（Douyin）、红果短剧（Hongguo）、TikTok、字节跳动、哔哩哔哩（bilibili）、YouTube / Google 及人人视频没有任何官方关联。应用所有数据仅在本地运行和存储，不收集任何遥测或统计信息。请仅使用个人账号合理浏览，并遵守对应平台的服务条款。

## MyDouyin 六模式桌面客户端是什么

**MyDouyin** 是一款运行在 macOS（Apple Silicon）与 Windows 10/11（x64）上的开源原生桌面客户端，把 **抖音**、**红果短剧**、**TikTok**、**哔哩哔哩**、**YouTube** 与 **人人视频** 收拢进同一个轻量化窗口。界面由 Go 与原生图形框架 [MyGo](https://github.com/egoist/mygo) 直接绘制，视频统一走系统原生硬件解码管线，不常驻 Chromium / Electron，也不需要安卓模拟器或外部脚本工具链。

| 属性 | 说明 |
| --- | --- |
| **六模式一体** | `MyDouyin`（`⌘1`）、`MyHongguo`（`⌘2`）、`MyTikTok`（`⌘3`）、`MyBili`（`⌘4`）、`MyYouTube`（`⌘5`）、`MyRenren`（`⌘6`），单窗秒切且状态互不干扰 |
| **支持系统** | macOS（Apple Silicon / arm64）、Windows 10 / 11（x64） |
| **视频解码与流媒体** | macOS 原生 AVFoundation（零写盘硬解）；Windows 原生 Media Foundation + D3D11 GPU 纹理（无需 FFmpeg）；内置红果流式 CENC 解密、B 站 DASH→HLS 本地桥接、YouTube 纯 Go SABR 自适应流解析（无需 Node/Deno/yt-dlp）与人人视频阿里云 CDN 优先自动容灾 |
| **字幕与弹幕** | TikTok WebVTT 多语言字幕自动译中、YouTube 中英双语字幕与章节跳转、B 站长视频分段弹幕与 AI 字幕、抖音/红果实时弹幕，以及人人视频全部/精选弹幕列表与时间点跳转 |
| **网络代理隔离** | 海外网络代理仅给 TikTok 与 YouTube 共用（留空自动跟随系统代理，也可手动填 `http://` / `socks5://`）；抖音、红果短剧、B 站与人人视频保持直连，互不冲突 |
| **账号与隐私** | 红果全程免登录；抖音、B 站、YouTube 与人人视频支持免登录看公开内容，六端登录会话分别存本机且互相独立；支持跨平台全局观看历史与签名增量热更新（Delta Update） |

## 为什么用 MyDouyin 替代网页版、Electron 客户端或安卓模拟器

在桌面端同时追国内外多个视频平台，常见痛点是浏览器多标签内存持续飙升、套壳客户端后台进程臃肿、红果短剧缺少电脑版被迫装安卓模拟器，以及国内外平台来回切代理互相打架。MyDouyin 用一套统一原生客户端把这些场景一次打通。

| 对比维度 | MyDouyin 六模式原生桌面端 | 浏览器网页版 | Electron 客户端 / 安卓模拟器 |
| --- | --- | --- | --- |
| **多平台覆盖** | 单窗口集成抖音、红果短剧、TikTok、B 站、YouTube 与人人视频，快捷键一键切换且支持全来源搜索与全局历史 | 需常开多组标签页；红果短剧缺少完整桌面网页端 | 通常只覆盖单一平台，看红果需开整套安卓虚拟机 |
| **打开首屏体验** | 抖音与红果默认进入「引力场」画布，配合本地快照秒开；未进入的模式懒加载零请求 | 打开即自动播放推荐流，后台多标签持续消耗资源 | 启动慢，后台常驻多个高内存进程 |
| **视频解码与依赖** | macOS 走 AVFoundation 零写盘硬解，Windows 走 Media Foundation；无需 FFmpeg / yt-dlp / Node | 浏览器持续写入媒体缓存，多开标签内存上涨 | 虚拟化或 Chromium 包装开销高，风扇与硬盘写入明显 |
| **国内外网络隔离** | TikTok 与 YouTube 共用海外代理（自动识别系统代理或手动配置），抖音、红果、B 站与人人视频默认直连 | 依赖浏览器全局代理或第三方分流插件 | 往往全局走同一代理，国内与海外平台容易互相影响 |
| **内存占用** | macOS 1080p 原生解码约 **65 MB**；抖音/YouTube 按需轻量签名页闲置后自动销毁 | 长时间看视频易涨至数百 MB 至数 GB | 常驻内存普遍在 500 MB 至 2 GB 以上 |
| **桌面更新体验** | 应用内签名增量更新，顶部胶囊一键重启升级 | 无独立桌面更新 | 多需重新下载完整安装包 |

## 如何在六种模式之间一键切换

点击窗口左上角的品牌切换胶囊，或按下 `⌘1` 至 `⌘6`（Windows 为 `Ctrl+1` 至 `Ctrl+6`），即可在 **MyDouyin**、**MyHongguo**、**MyTikTok**、**MyBili**、**MyYouTube** 与 **MyRenren** 之间自由切换。

- 六种模式共用「极净瓷白」浅色主题与「纯黑黑洞」深色主题，各自保留独立品牌图标、强调色与顶栏标题，macOS 与 Windows 顶栏品牌位置统一对齐。
- 左侧悬浮栏顶部提供跨平台**历史**入口，统一汇总六端本地观看记录（`hub.json`）并支持一键切回对应模式续播；任意模式搜索下拉均共享「最近搜索」（支持单条删除或清空）与「在所有来源中搜索」。
- 顶栏右上角提供全局**窗口置顶**图钉按钮（六种模式通用），开启后以当前模式强调色高亮；置顶仅在当前会话生效，网页全屏下也可按 `⌘⇧T`（macOS） / `Ctrl+Shift+T`（Windows/Linux）随时切换。
- 网页全屏时支持缩窄窗口：当窗口收窄到不足以并排显示侧栏时，评论、选集与相关推荐自动转为右侧浮层不挤压画面；抖音、红果与 B 站均提供「贴合视频 / 去黑边」按钮一键贴合视频比例。
- 切换模式时自动保存观看进度并释放退出模式的播放器，避免后台音频残留或双播放器占内存；六端账号会话与页面栈各自独立保留。
- 红果、TikTok、B 站、YouTube 与人人视频服务均采用懒初始化策略，仅在首次切入对应模式时才初始化，日常只用单一模式不会触发其他平台的网络请求。

## 抖音模式（MyDouyin）：引力场、原生播放、直播与评论

MyDouyin 的抖音模式为桌面端提供完整的刷视频、看直播、逛主页与评论区互动体验，同时通过引力场首页、原生硬解和按需签名控制内存与磁盘占用。

<div align="center">

<img src="docs/screenshots/player.webp" width="880" alt="MyDouyin 抖音原生视频播放页截图，展示 1080p 原生视频画面、右侧关注点赞评论收藏互动栏与底部实时弹幕控制条">

</div>

| 功能模块 | 具体能力 |
| --- | --- |
| **引力场首页（Orbit）** | 启动进入居中搜索框与 8 张错落视频卡片，支持一键切换「精选 / 关注 / 稍后 / 历史」、鼠标滚轮或触控板无重复换批、纯静搜索、抖音热搜，以及本地未看环快照秒开首屏。 |
| **原生点播与跳过直播** | 支持上下平滑切视频、`W/A/S/D` 与方向键播控、按住 `→` / `D` 2 倍速、清晰度与倍速切换、连播、清屏、听抖音、小窗播放、网页全屏「贴合视频」与系统全屏；可在「设置 → 播放 → 跳过直播」自动过滤视频流中的直播间。macOS 与 Windows 均支持播放时预热下一条视频。 |
| **直播间观看与互动** | 覆盖直播频道与直播间，支持多档位 H.264 清晰度（原画 / 蓝光 / 超清 / 高清 / 标清 / 智能）、主备 CDN 线路自动容灾切换，以及实时弹幕、直播评论和常规礼物送出。 |
| **评论区、带图与链内直达** | 虚拟化滚动评论列表与楼中楼展开回复、抖音官方表情面板、文件选图/粘贴截图/拖拽上传带图评论、高清原图查看器（缩放、切换、复制与保存）；评论及简介中的抖音视频、笔记、用户主页、`@` 提及与 `v.douyin.com` 短链均可直接在应用内打开。 |
| **完整频道与观看历史** | 覆盖精选分区、推荐、关注、朋友、直播、短剧、合集、作者主页、我的作品/喜欢/收藏/观看历史/稍后再看、私信（只读）与通知；侧栏按窗口宽度自适应（340 / 380 / 420），视频观看满 2 秒自动攒批上报观看历史。 |
| **按需轻量签名与单实例** | 仅在点赞、收藏、关注、发评论、发弹幕等写操作时拉起约 80 MB 的轻量签名页，闲置 10 秒自动释放；单实例运行防止多开互踢登录态。 |

## 红果短剧模式（MyHongguo）：电脑端免登录看免费短剧与漫剧

MyHongguo 是内置在 MyDouyin 中的红果短剧电脑端模式（`⌘2` / `Ctrl+2` 进入），支持在 Mac 与 Windows 上免登录、免安卓模拟器直接浏览和播放红果免费短剧与漫剧，包含双星引力场首页、榜单分类、流式加密解密、弹幕评论与本地追剧续播。

<div align="center">

<img src="docs/screenshots/hongguo-orbit.webp" width="880" alt="MyHongguo 红果短剧双星引力场首页截图，左侧真人剧浅色主题翼与右侧漫剧深色主题翼环绕居中搜索栏">

<br>

<table>
  <tr>
    <td align="center" width="50%">
      <img src="docs/screenshots/hongguo-detail.webp" alt="MyHongguo 红果短剧详情页截图，展示竖版海报、热度与分类标签、主演列表、分组选集和剧评">
      <br><sub>红果剧集详情 · 分组选集 · 剧评</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/screenshots/hongguo-player.webp" alt="MyHongguo 红果短剧原生播放页截图，展示实时 CENC 解密画面、播放控制栏与右侧选集评论弹幕抽屉">
      <br><sub>原生短剧播放 · 选集 / 评论 / 弹幕抽屉</sub>
    </td>
  </tr>
</table>

</div>

| 功能模块 | 具体能力 |
| --- | --- |
| **红果双星引力场** | 围绕 3:4 竖版海报构建左右双翼首页（左翼真人剧暖红氛围光、右翼漫剧靛紫氛围光），支持 `双星 / 真人剧 / 漫剧 / 追剧` 四种视图、点击翼头聚焦单频道、滚轮翻批、搜索联想与短剧热搜，并缓存首屏快照。 |
| **全频道找剧与排行** | 侧边悬浮导航涵盖「引力场 / 发现 / 榜单 / 分类 / 上新 / 追剧」。发现页提供推荐、真人剧、漫剧；榜单涵盖剧集榜与演员榜；分类页支持多维条件筛选；搜索页支持按真人剧、漫剧、AI剧、影视剧过滤并直达演员主页。追剧页无收藏时默认打开「最近观看」。 |
| **详情页缓存与首集预热** | 展示评分、热度、状态标签、主演跳转、简介、多季切换、分组选集、剧评与楼中楼回复及相关推荐。内置近期 16 部剧集的 5 分钟内存缓存，选集加载后后台预解析并预热目标集，点「开始播放」跳过解析等待。 |
| **流式解密与连播体验** | 匿名解析播放地址并内置纯 Go 流式 ISO-BMFF CENC（AES-128-CTR）回环解密。首轮 512 KiB 单次探测拉齐 `moov` 与开篇关键帧，75% 进度预解析并预热下一集、播完自动连播；支持网页全屏「贴合视频」与窄窗浮层抽屉。 |
| **弹幕、评论与本地追剧** | 播放页右侧抽屉集成选集、本集评论、剧评与弹幕列表（点击弹幕跳转对应时间点），画面实时渲染避让弹幕。本地持久化「我的追剧」与「最近观看」，每 2 秒后台落盘断点并支持一键续播。 |
| **跨平台 HEIC 封面与直连** | macOS 通过系统 ImageIO、Windows 通过内置纯 Go `h265/heic` 解码红果签名 HEIC 封面并转存紧凑 JPEG 缓存。默认「绕过系统代理直连」，支持自定义远端签名服务与一键重置匿名设备。 |

## TikTok 模式（MyTikTok）：For You、多语言字幕翻译、直播与海外代理

MyTikTok 是品牌切换菜单中的第三个模式（`⌘3` / `Ctrl+3` 进入），复用 MyDouyin 原生短视频界面与硬解播放器，同时提供 WebVTT 多语言字幕自动译中文、文案翻译以及与 YouTube 共用的海外代理链路。

| 功能模块 | 具体能力 |
| --- | --- |
| **For You 与频道浏览** | 支持刷 For You 推荐流、关注、搜索、作者主页与 TikTok 直播，复用 MyDouyin 的引力场、跳过直播与原生播控体验；切回 MyDouyin 时两边的页面栈与账号状态各自独立保留。 |
| **多语言字幕与文案翻译** | 自动加载并原生叠加渲染视频自带的 WebVTT 多语言字幕，非中文字幕默认自动译成中文；外语视频文案下方提供「查看翻译 / 查看原文」。可在「设置 → 播放 → 字幕」分别开关。 |
| **评论与社交互动** | 支持浏览评论区与展开楼中楼回复、点赞、收藏、关注与发表评论，内置 X-Bogus 签名支持。 |
| **海外代理与区域设置** | 留空时自动识别系统代理（macOS 读取网络代理设置、Windows 读取 Internet 选项，代理开关 5 秒内自动跟进），也可在设置中手动填写 `http://` / `socks5://` 海外代理（与 MyYouTube 共用）并指定 TikTok 区域。代理**仅作用于海外模式**，不影响抖音、红果、B 站与人人视频。 |
| **多种登录方式与会话隔离** | 支持应用内网页、扫码或邮箱登录，也支持外部浏览器完成通行密钥登录后从剪贴板导入 cURL 或 Cookie-Editor JSON。TikTok 会话独立持久化，与抖音登录互不干扰。 |

## 哔哩哔哩模式（MyBili）：视频、番剧、分段弹幕、直播与扫码登录

MyBili 是品牌切换菜单中的第四个模式（`⌘4` / `Ctrl+4` 进入），以同一套原生界面与系统硬件解码观看 B 站，左侧悬浮导航轨提供 **首页、动态、热门、排行榜、番剧、直播、我的** 七个入口。

| 功能模块 | 具体能力 |
| --- | --- |
| **浏览、宽卡与搜索** | 首页推荐与分区、热门、排行榜、番剧影视索引；排行榜、观看历史与稍后再看采用双栏宽卡片布局。搜索支持联想词、热搜，也可直接粘贴 BV 号直达播放。 |
| **原生播放与网页全屏** | B 站 DASH 音视频分轨经本地代理桥接为 HLS，macOS 走 AVFoundation、Windows 走 Media Foundation 硬解；支持清晰度、倍速、多 P 与番剧选集、AI 字幕（需登录）、播放进度回传 B 站；播放条按窗口宽度自适应收起次要按钮，网页全屏支持「去黑边 / 贴合视频」与窄窗浮层侧栏。 |
| **长视频分段弹幕** | 弹幕按每 6 分钟一段（每段 3000 条、最多 60 段）加载，长视频后半段弹幕不断档；支持悬停暂停阅读并在松开后自然续飞避撞，侧栏提供独立「弹幕」列表标签与实时弹幕发送。 |
| **评论区与链内直达** | 支持点赞、投币、一键三连、收藏夹与关注 UP 主；评论区完整展示表情、`@`、等级、大会员、置顶与带图评论（应用内高清看图器直开）；评论与简介中的 B 站视频、UP 主空间、番剧、直播间、`b23.tv` 短链、纯 BV 号与蓝色搜索词均在应用内直接打开。 |
| **直播与 UP 主空间** | 直播推荐与搜索，WebSocket 实时弹幕与醒目留言，画质切换与直播间发言；点击头像或昵称进入 UP 主空间，返回后继续播放原视频。 |
| **独立扫码登录** | 应用内扫码登录，会话保存在本机 `bilibili-session.json`；登录后解锁动态、观看历史、收藏夹与完整账号互动，与其他模式互相独立。 |

## YouTube 模式（MyYouTube）：纯 Go SABR 播放、中英双语字幕与一键授权

MyYouTube 是品牌切换菜单中的第五个模式（`⌘5` / `Ctrl+5` 进入），提供原生 16:9 播放页、纯 Go SABR 自适应流解析、中英双语字幕与零门槛 OAuth2 授权登录，左侧悬浮导航轨提供 **首页、探索、订阅、直播、我的** 五个入口。

| 功能模块 | 具体能力 |
| --- | --- |
| **首页、探索、频道与直达搜索** | 首页推荐、探索分区（音乐、新闻、课程、体育、直播）、订阅动态、直播墙以及「我的」（观看历史、稍后观看、赞过）；搜索支持联想词，也可以直接粘贴 YouTube 视频链接或视频 ID 打开播放；支持进入频道主页浏览视频并订阅。 |
| **纯 Go SABR 原生硬解** | 内置纯 Go YouTube SABR（Server ABR）自适应流解析，macOS 走 AVFoundation、Windows 走 Media Foundation 硬件解码（自动匹配设备支持的 AV1 / H.264 硬解），**无需安装 Node、Deno、yt-dlp 或 FFmpeg**；仅在需要铸造 BotGuard PoToken 与计算签名时按需拉起轻量隐藏 WebView，闲置 3 分钟自动销毁。支持画质切换、倍速、网页全屏与系统全屏。 |
| **中英双语字幕与右侧抽屉** | 自动拉取视频多语言字幕并支持外语字幕翻译，播放菜单可一键切换「中英双语字幕 / 仅显示译文 / 关闭字幕」；右侧抽屉整合评论（含楼中楼回复展开）、视频章节跳转与相关推荐。 |
| **零门槛登录与账号互动** | 采用 YouTube TV OAuth2 设备授权：点击「一键前往浏览器登录」（自动复制授权码并打开预填授权页）或手机扫码确认即可完成登录，会话存于本机 `youtube-session.json`。登录后同步个性化首页、订阅更新、历史、稍后观看与赞过，支持点赞、订阅频道与加入稍后观看。 |
| **海外代理与直播说明** | 与 MyTikTok 共用海外网络代理（留空自动识别系统代理，也可手动配置 `http://` / `socks5://`），不影响国内四端直连。macOS 支持观看 YouTube 直播；Windows 因 SABR 直播时间轴切分差异暂不支持直播，会提示改用浏览器打开。 |

## 人人视频模式（MyRenren）：美剧韩剧电影、弹幕与原生续播

MyRenren 是品牌切换菜单中的第六个模式（`⌘6` / `Ctrl+6` 进入），以纯 Go 协议直连与原生硬件解码在桌面端追美剧、韩剧、日剧、电影与动漫，左侧悬浮导航轨提供跨平台**历史**以及 **首页、分类、榜单、我的** 入口。

| 功能模块 | 具体能力 |
| --- | --- |
| **首页频道与海报书架** | 顶部横向频道导航覆盖精选、美剧、韩剧、日剧、电影、动漫等分区，搭配横幅轮播与 2:3 竖版影视海报书架，完整呈现评分、角标与更新状态标签。 |
| **多维分类筛选与双层榜单** | 「分类」提供剧集类型、地区、年份、题材与排序多行筛选胶囊并支持一键重置；「榜单」支持总榜与子榜双层切换，采用双栏宽卡片展示排名奖牌、评分与简介。 |
| **跨源搜索与人人热搜** | 顶部搜索框接入六端共享的「最近搜索」（支持单条删除与清空）和「在所有来源中搜索」，同时提供防抖搜索联想与人人视频热搜（点击直接开播或搜索）。 |
| **原生播放与自动容灾** | 纯 Go 人人视频客户端直连拉流，macOS 走 AVFoundation、Windows 走 Media Foundation 硬件解码，优先阿里云 CDN 直连并自动切换备用线路；支持多季与分组选集、播完自动连播、清晰度档位（SD / HD / 4K）、VIP 片头广告自动跳过、网页受限剧集自动回退预告片、0.5x–2x 倍速、网页全屏、系统全屏与 `Space` / `↑↓` / `←→` 播控快捷键。 |
| **选集、评论、弹幕与推荐抽屉** | 播放页右侧抽屉集成 **选集**、**评论**（热门/最新排序与楼中楼展开回复）、**弹幕**（全部/精选切换，点击弹幕跳转对应时间点）与 **推荐** 四个标签，配合实时画面弹幕叠加。 |
| **免登录观看与零复制登录** | 公开剧集免登录即可浏览和播放；需要高清画质或云端同步时，可在应用内通过 **手机号短信验证码（内置数美滑块验证）**、**安卓 App 扫码登录** 或 **应用内网页自动登录** 完成登录，无需手动复制 Token。会话以 `0600` 权限存于本机 `renren-session.json`（与其他五端独立），登录后在「我的」同步云端观看历史与我的收藏，同时写入本机跨平台全局历史。国内直连，不受海外代理影响。 |

## 实测性能与资源占用数据

以下关键指标均来自本仓库实测记录，完整测试方法见 [PERFORMANCE.md](PERFORMANCE.md) 与 [CHANGELOG.md](CHANGELOG.md)：

- **macOS 1080p 解码内存约 65 MB**：改用 `AVPlayerLayer` 原生视频层后，系统解码进程 `VTDecoderXPCService` 物理内存由约 180 MB 降至约 65 MB。
- **macOS 刷视频零写盘**：通过 `AVURLAssetUsesNoPersistentCacheKey` 禁用系统持久媒体磁盘缓存，消除此前连看 8 条视频向 `$TMPDIR/MediaCache` 写入约 300 MB 的问题。
- **按需轻量签名页自动释放**：抖音写操作签名页约 80 MB（闲置 10 秒自动销毁）；YouTube 隐藏 WebView 仅在铸造 PoToken / 解析播放签名时按需拉起，闲置 3 分钟自动销毁。
- **长列表与高并发封面可控占用**：网格与评论采用虚拟化按需渲染，封面支持 12 路并发下载与 4 路并发解码，按显示尺寸缩放并在上传 GPU 后立即释放 CPU 像素内存。
- **起播与切集延迟优化**：红果 CENC 首轮探测 512 KiB 一次覆盖实测 252 KiB 的 `moov` 盒；Windows 代理点播预检缓存前 256 KiB 头部字节；HTTP 传输连接池提升至 `MaxIdleConnsPerHost=16`，减少并发封面与分段拉流的重复 TLS 握手。

## 如何在 macOS 与 Windows 上安装与更新

### macOS（Apple Silicon）安装步骤

1. 直接下载最新安装包（Cloudflare 加速源 `https://dl.imclawd.tech/mydouyin/`，或前往 [GitHub Releases](https://github.com/margbug01/MyDouyin/releases/latest)），获取 `mydouyin-<版本>-arm64.dmg`。
2. 双击打开 `.dmg`，将 **MyDouyin.app** 拖入「应用程序（Applications）」目录。
3. 首次打开若因应用未做 Apple 官方公证被系统拦截，在「系统设置 › 隐私与安全性」底部点击「仍要打开」，或在终端执行：

```sh
xattr -dr com.apple.quarantine /Applications/MyDouyin.app
```

4. 后续有新版本发布时，应用自动检查 Cloudflare R2 更新源，窗口右上角出现更新胶囊后点击即可查看更新日志、下载签名增量包并自动重启完成升级。

### Windows 10 / 11（x64）安装步骤

1. 直接下载安装程序 `mydouyin-setup-<版本>-amd64.exe` 或免安装压缩包 `mydouyin-<版本>-windows-amd64.tar.gz`（Cloudflare 加速源 `https://dl.imclawd.tech/mydouyin/`，或前往 [GitHub Releases](https://github.com/margbug01/MyDouyin/releases/latest)）。
2. 直接运行即可播放六端视频并显示 HEIC 封面，**无需安装 FFmpeg、yt-dlp 或微软商店 HEIF/HEVC 扩展**。若使用 Windows N / KN 精简版，请先在「设置 › 应用 › 可选功能」中安装 Media Feature Pack。
3. 首次运行若触发 Windows SmartScreen 拦截，点击「更多信息 › 仍要运行」；如需校验文件完整性，可比对附带的 `SHA256SUMS`。

### 常用快捷键一览

| 操作 | 快捷键 |
| --- | --- |
| 切换到抖音模式（MyDouyin） | `⌘1`（macOS） / `Ctrl+1`（Windows） |
| 切换到红果短剧模式（MyHongguo） | `⌘2`（macOS） / `Ctrl+2`（Windows） |
| 切换到 TikTok 模式（MyTikTok） | `⌘3`（macOS） / `Ctrl+3`（Windows） |
| 切换到哔哩哔哩模式（MyBili） | `⌘4`（macOS） / `Ctrl+4`（Windows） |
| 切换到 YouTube 模式（MyYouTube） | `⌘5`（macOS） / `Ctrl+5`（Windows） |
| 切换到人人视频模式（MyRenren） | `⌘6`（macOS） / `Ctrl+6`（Windows） |
| 切换窗口置顶（支持网页全屏） | `⌘⇧T`（macOS） / `Ctrl+Shift+T`（Windows/Linux） |
| 播放 / 暂停当前视频或短剧 | `Space`（空格） |
| 切换上一条 / 下一条视频，或上一集 / 下一集 | `↑` / `↓` 或 `W` / `S` |
| 后退 / 前进 5 秒（按住 `→` 或 `D` 2 倍速播放） | `←` / `→` 或 `A` / `D` |
| 点赞 / 评论 / 收藏 / 作者主页 / 关注 / 稍后再看（抖音、TikTok） | `Z` / `X` / `C` / `F` / `G` / `L` |
| 连播 / 弹幕 / 清屏 / 全屏 / 网页全屏 | `K` / `B` / `J` / `H` / `Y` |
| 调大 / 调小音量 | `Shift` + `+` / `Shift` + `-` |
| 查看全部快捷键 | `?` |
| 关闭弹窗 / 退出大图预览或全屏 / 返回上一页 | `Esc` |
| 评论原图查看器切换上一张 / 下一张 | `←` / `→` |
| 评论原图放大 / 缩小 / 还原比例 | `+` / `-` / `0` |

## 从源码运行与构建

构建 MyDouyin 需要 **Go 1.27.3** 或更新版本，仓库通过 `go tool mygo` 调用内置 MyGo 工具链。

```sh
# 开发模式直接运行与跑全量测试
go run .
go test ./...
```

- **macOS 构建跨平台发布包（默认同时输出 `darwin/arm64` 与 `windows/amd64`）**：运行 `./scripts/build-release.sh`。脚本从干净 Git 快照构建，`build.noindex/release-*` 默认仅保留最新 1 份，上传后可执行 `./scripts/build-release.sh --prune-only --keep 0` 释放磁盘空间。
- **一键双发到 Cloudflare R2 更新源与 GitHub Releases**：运行 `./scripts/publish-release.sh`（复用本机 `wrangler` 与 `gh`，自动先传大文件再传 `no-cache` 清单；如需只发 R2 可加 `--r2-only`）。
- **Windows 本地构建（PowerShell 7）**：运行 `./scripts/build-windows.ps1`，默认同样自动清理旧产物并仅保留最新 1 份。

## 常见问题（FAQ）

### 红果短剧有电脑版吗？如何在 Mac 和 Windows 上不用安卓模拟器看红果短剧？

MyDouyin 内置了完整的 **MyHongguo 红果短剧模式**，原生运行在 macOS（Apple Silicon）和 Windows 10/11（x64）上，不需要安装安卓模拟器或手机投屏。打开软件后点击左上角品牌胶囊或按 `⌘2` / `Ctrl+2` 即可进入红果短剧模式，支持双星引力场、发现、榜单、分类、上新、搜索、剧集详情、弹幕、评论与断点续播。

### 如何让所有视频默认以 2 倍速播放？

打开「设置 → 播放 → 全局倍速」，选择 `2x`，切换视频、切集、切换模式及重启应用后都会保留；播放器下方的倍速菜单也会同步修改这一设置。直播保持原速。选择 `1x` 可恢复正常速度。

### 不登录账号可以直接使用吗？

可以。**MyHongguo** 全程免登录匿名运行，追剧收藏和断点进度保存在本机；**MyDouyin**、**MyBili**、**MyYouTube** 与 **MyRenren** 均支持免登录直接浏览公开推荐、分区、搜索、作者/频道主页并播放公开剧集或视频；仅在同步个人推荐、订阅动态、评论互动、点赞收藏、B 站 AI 字幕或人人视频高清画质与云端历史收藏时需要分别登录。

### Windows 上使用需要额外安装 FFmpeg、yt-dlp 或微软商店 HEIC/HEVC 扩展吗？

不需要。Windows 版视频直接由系统自带的 Media Foundation 硬件解码，不附带 FFmpeg，YouTube 采用内置纯 Go SABR 解析也无需 Node/Deno/yt-dlp；红果短剧的签名 HEIC 封面由内置纯 Go `h265/heic` 解码器直接解码并转为本地 JPEG 缓存。仅 Windows N / KN 精简版需要先安装系统可选功能 Media Feature Pack。

### Mac 长时间刷视频会把缓存写满硬盘吗？

不会。MyDouyin 在 macOS 上对 AVFoundation 显式启用 `AVURLAssetUsesNoPersistentCacheKey`，只保留少量内存预读，不会把整段 MP4 写入 `$TMPDIR/MediaCache`；本地封面缓存也带自动数量上限与清理策略。

### 红果短剧遇到地区限制、代理异常或风控加载不出来怎么办？

点击右上角齿轮打开「设置」，在「红果短剧 (MyHongguo)」分区确认「绕过系统代理直连」处于开启状态（默认开启）。如果匿名设备触发限流，点击「重置匿名设备」即可重新生成匿名身份；进阶用户也可以在该分区填写自定义的远端签名服务地址与 Token。

### MyTikTok 和 MyYouTube 如何配置代理？会影响抖音、红果、B 站或人人视频吗？

不会影响。进入 **MyTikTok**（`⌘3` / `Ctrl+3`）或 **MyYouTube**（`⌘5` / `Ctrl+5`）后，海外请求、媒体拉流与字幕翻译默认自动识别系统代理（macOS 读网络代理设置、Windows 读 Internet 选项，代理开关会在 5 秒内自动跟进）。如需单独指定，可在「设置 → 海外网络代理（TikTok / YouTube 共用）」填写 `http://` 或 `socks5://` 代理地址。该代理**仅给 TikTok 与 YouTube 使用**，抖音、红果短剧、B 站与人人视频仍按直连链路访问。

### macOS 首次打开提示“无法验证开发者”或“已损坏”怎么办？

MyDouyin 尚未进行 Apple 官方公证，macOS Gatekeeper 会默认拦截首次运行。将应用拖入 `/Applications` 后，前往「系统设置 › 隐私与安全性」点击「仍要打开」，或在终端运行 `xattr -dr com.apple.quarantine /Applications/MyDouyin.app` 即可启动。

### 六种模式的登录凭证、追剧记录和个人设置保存在哪里？

所有个人数据只保存在本机标准应用配置目录中（macOS 位于 `~/Library/Application Support/Douyin`、`~/Library/Application Support/TikTok` 与 `~/Library/Application Support/mydouyin`，Windows 位于 `%APPDATA%` 对应目录）。其中 B 站登录会话存于 `bilibili-session.json`，YouTube OAuth 会话存于 `youtube-session.json`，人人视频会话存于 `renren-session.json`（`0600` 权限），跨平台历史存于 `hub.json`。覆盖安装或应用内热更新均会保留登录态、偏好设置与追剧进度。

## 致谢

MyDouyin 的实现借鉴并受益于以下优秀开源项目与社区贡献者的工作，特此致谢：

- **[MyGo](https://github.com/egoist/mygo)**：提供轻量原生的 Go 跨平台 GUI、系统原生视频播放与签名增量更新框架，构成了本项目的基础底座。
- **[openhongguo](https://github.com/beilunyang/openhongguo)**（及上游修复贡献者 **[J3n5en/openhongguo](https://github.com/J3n5en/openhongguo)**）：开源红果短剧协议分析与 Go SDK，为 MyHongguo 红果短剧模式提供了核心支持。
- **[purego](https://github.com/ebitengine/purego)**：让 Go 程序无需 CGo 即可直接调用系统原生动态库。
- **[gen2brain/h265](https://github.com/gen2brain/h265)**：纯 Go HEVC / HEIC 图像解码实现，使 Windows 端无需微软商店扩展即可直接显示红果短剧封面。

## 友链

- **[LINUX DO](https://linux.do)**：真诚、友善、团结、专业的开源与技术交流社区（新的理想型社区）。

## 开源许可

本项目基于 [Apache License 2.0](LICENSE) 开源。
