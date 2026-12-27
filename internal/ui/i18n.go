package ui

import (
	"github.com/jeandeaual/go-locale"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

type lang = language.Tag

var (
	langEN = language.English
	langZH = language.Chinese
)

func init() {
	for k, v := range zhMessages {
		_ = message.SetString(langZH, k, v)
	}
}

func detectLang() lang {
	locales, err := locale.GetLocales()
	if err != nil {
		return langEN
	}
	var tags []language.Tag
	for _, s := range locales {
		if tag, err := language.Parse(s); err == nil {
			tags = append(tags, tag)
		}
	}
	_, idx, _ := language.NewMatcher([]language.Tag{langEN, langZH}).Match(tags...)
	if idx == 1 {
		return langZH
	}
	return langEN
}

func (a *App) t(en string, args ...any) string {
	return message.NewPrinter(a.snap().Lang).Sprintf(en, args...)
}

func (a *App) toggleLang() {
	next := langZH
	if a.snap().Lang == langZH {
		next = langEN
	}
	a.update(func(d *uiData) { d.Lang = next })
	if a.lang != nil {
		a.lang.Set(next)
	}
}

var zhMessages = map[string]string{
	// Titlebar & account
	"Toggle sidebar":                  "切换侧栏",
	"Switch language":                 "切换语言",
	"Cloudflare account":              "Cloudflare 账号",
	"Switch account":                  "切换账号",
	"Log out":                         "退出登录",
	"Connecting":                      "连接中",
	"Connecting...":                   "正在连接...",
	"Connected":                       "已连接",
	"Sign in":                         "登录",
	"Sign in to Cloudflare":           "登录 Cloudflare",
	"Sign in with Cloudflare":         "使用 Cloudflare 登录",
	"folder not found":                "文件夹不存在",
	"sign in is not complete":         "登录尚未完成",
	"Sign in timed out":               "登录超时",
	"No Cloudflare accounts found":    "未找到 Cloudflare 账号",
	"Session expired. Sign in again.": "会话已过期，请重新登录。",

	// Sidebar
	"Deploy new instance":      "部署新实例",
	"Toggle theme":             "切换主题",
	"1 mount":                  "1 个挂载",
	"%d mounts":                "%d 个挂载",
	"Mounts":                   "挂载",
	"Domains & mTLS":           "域名与 mTLS",
	"Access Info":              "访问信息",
	"Update instance":          "更新实例",
	"Destroy instance":         "销毁实例",
	"Max concurrent transfers": "最大并发传输数",
	"Max transfers":            "最大并发",

	// Files & toolbar
	"No instances yet":   "暂无实例",
	"Deploy Instance":    "部署实例",
	"Parent folder":      "上级目录",
	"New folder":         "新建文件夹",
	"New Folder":         "新建文件夹",
	"Upload":             "上传",
	"Multiple files":     "上传文件",
	"Folders":            "上传文件夹",
	"Download selected":  "下载所选",
	"Copy selected":      "复制所选",
	"Move selected":      "移动所选",
	"Share selected":     "分享所选",
	"Delete selected":    "删除所选",
	"Active shares":      "活跃分享",
	"Sort files":         "排序方式",
	"Name":               "名称",
	"Size":               "大小",
	"Modified":           "修改时间",
	"Refresh files":      "刷新列表",
	"NAME":               "名称",
	"SIZE":               "大小",
	"MODIFIED":           "修改时间",
	"Select":             "选择",
	"Select %s":          "选择 %s",
	"Download":           "下载",
	"Share":              "分享",
	"Rename":             "重命名",
	"Copy":               "复制",
	"Move":               "移动",
	"Delete":             "删除",
	"Jan 2, 2006":        "2006-01-02",
	"No storage mounted": "尚未挂载存储",
	"Mount an R2 or S3 bucket to start storing files.": "挂载 R2 或 S3 存储桶以开始存放文件。",
	"Add Mount":            "添加挂载",
	"This folder is empty": "此文件夹为空",
	"Add a folder or upload a file to get started.": "新建文件夹或上传文件以开始使用。",
	"Confirm":        "确认",
	"Upload files":   "上传文件",
	"Upload folders": "上传文件夹",
	"Save file":      "保存文件",
	"Save to folder": "选择保存目录",

	// Transfers
	"Transfers":            "传输列表",
	"Transfer in progress": "正在传输",
	"Clear completed":      "清除已完成",
	"Queued":               "排队中",
	"Complete":             "已完成",
	"Paused":               "已暂停",
	"Cancelled":            "已取消",
	"Error":                "出错",
	"Pause":                "暂停",
	"Resume":               "继续",
	"Cancel":               "取消",

	// Modals
	"Optional":   "可选",
	"Close":      "关闭",
	"Move Items": "移动项目",
	"Copy Items": "复制项目",
	"Select a destination folder for %d item(s).": "为 %d 个项目选择目标文件夹。",
	"Select Account":                      "选择账号",
	"Choose a Cloudflare account to use.": "选择要使用的 Cloudflare 账号。",
	"Deploy New Instance":                 "部署新实例",
	"Deploy":                              "部署",
	"Update Instance":                     "更新实例",
	"Update":                              "更新",
	"Version %s (up to date)":             "版本 %s（已是最新）",
	"Version %s -> %s":                    "版本 %s -> %s",
	"TAG":                                 "标签",
	"USERNAME":                            "用户名",
	"PASSWORD":                            "密码",
	"Enter both username and password":    "请同时填写用户名和密码",
	"Tag is required":                     "请填写标签",
	"Connect R2 or S3 storage to this instance.": "为此实例挂载 R2 或 S3 存储。",
	"CONNECTED STORAGE":                          "已连接存储",
	"No mounts yet":                              "暂无挂载",
	"Unmount":                                    "卸载",
	"ADD MOUNT":                                  "添加挂载",
	"MOUNT PATH":                                 "挂载路径",
	"BUCKET NAME":                                "存储桶名称",
	"ENDPOINT":                                   "端点地址",
	"BUCKET":                                     "存储桶",
	"REGION":                                     "区域",
	"Mount path is required":                     "请填写挂载路径",
	"Enter endpoint and bucket":                  "请填写端点地址和存储桶",
	"Mount %s":                                   "挂载 %s",
	"Custom domains and client certificates.": "自定义域名与客户端证书。",
	"ATTACH DOMAIN":              "绑定域名",
	"Attach":                     "绑定",
	"ATTACHED DOMAINS":           "已绑定域名",
	"No custom domains attached": "暂未绑定自定义域名",
	"Issue .pfx":                 "签发 .pfx",
	"Save certificate":           "保存证书",
	"PFX certificate":            "PFX 证书",
	"Detach":                     "解绑",
	"Expires %s":                 "过期时间 %s",
	"Revoke":                     "吊销",
	"The URL below can also be used directly as a WebDAV address.": "以下地址也可直接作为 WebDAV 挂载地址使用。",
	"WORKER URL":    "Worker 地址",
	"CUSTOM DOMAIN": "自定义域名",
	"Active Shares": "活跃分享",
	"Read-only share links expire automatically.": "只读分享链接到期后自动失效。",
	"Loading...":       "加载中...",
	"No active shares": "暂无活跃分享",
	"Destroy Instance": "销毁实例",
	"This permanently removes the instance and its files.": "此操作将永久删除该实例及其文件。",
	"Destroy “%s”?":     "确定要销毁“%s”吗？",
	"Destroy":           "销毁",
	"No files selected": "未选择文件",
	"%d items":          "%d 个项目",
	"Read-only link. Cannot be revoked before expiration; deleting a file removes it from the share.": "只读链接，到期前无法吊销；删除文件后对应内容将从分享中消失。",
	"EXPIRES":                       "有效期",
	"Custom":                        "自定义",
	"SHARE LINK":                    "分享链接",
	"Copied":                        "已复制",
	"Copy link":                     "复制链接",
	"Enter a positive duration":     "请输入大于 0 的时长",
	"Maximum expiration is 30 days": "最长有效期为 30 天",
	"Create link":                   "生成链接",
}
