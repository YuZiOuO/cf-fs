package ui

import (
	"github.com/jeandeaual/go-locale"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

type lang = language.Tag

var (
	langEN      = language.English
	langZH      = language.Chinese
	defaultLang = langEN
)

func init() {
	for k, v := range zhMessages {
		_ = message.SetString(langZH, k, v)
	}
	if locales, err := locale.GetLocales(); err == nil {
		var tags []language.Tag
		for _, s := range locales {
			if tag, err := language.Parse(s); err == nil {
				tags = append(tags, tag)
			}
		}
		if _, idx, _ := language.NewMatcher([]language.Tag{langEN, langZH}).Match(tags...); idx == 1 {
			defaultLang = langZH
		}
	}
}

func (a *App) t(en string, args ...any) string {
	return message.NewPrinter(a.lang.Peek()).Sprintf(en, args...)
}

func (a *App) toggleLang() {
	if a.lang.Peek() == langZH {
		a.lang.Set(langEN)
	} else {
		a.lang.Set(langZH)
	}
}

var zhMessages = map[string]string{
	// Titlebar & account
	"Toggle sidebar":                  "收起/展开侧边栏",
	"Switch language":                 "切换语言",
	"Update available: %s":            "发现新版本 %s",
	"Cloudflare account":              "Cloudflare 账号",
	"Switch account":                  "切换账号",
	"Log out":                         "退出登录",
	"Connecting":                      "连接中",
	"Connecting...":                   "正在连接...",
	"Connected":                       "已连接",
	"Sign in":                         "登录",
	"Sign in to Cloudflare":           "登录 Cloudflare",
	"Sign in with Cloudflare":         "登录 Cloudflare",
	"sign in is not complete":         "登录尚未完成",
	"Sign in timed out":               "登录超时，请重试",
	"No Cloudflare accounts found":    "未找到可用的 Cloudflare 账号",
	"Session expired. Sign in again.": "登录已过期，请重新登录。",

	// Sidebar
	"Deploy new instance":      "新建实例",
	"Toggle theme":             "切换明暗主题",
	"1 mount":                  "1 个挂载",
	"%d mounts":                "%d 个挂载",
	"Mounts":                   "存储挂载",
	"Domains & mTLS":           "域名与 mTLS",
	"Access Info":              "访问信息",
	"Update instance":          "更新实例",
	"Destroy instance":         "销毁实例",
	"Max concurrent transfers": "同时传输上限",
	"Max transfers":            "同时传输",
	"Preferences":              "偏好设置",
	"Download folder":          "下载目录",

	// Files & toolbar
	"No instances yet":   "还没有实例",
	"Deploy Instance":    "新建实例",
	"Parent folder":      "返回上级",
	"New folder":         "新建文件夹",
	"New Folder":         "新建文件夹",
	"Upload":             "上传",
	"Drop to upload":     "松手即可上传",
	"Multiple files":     "上传文件",
	"Folders":            "上传文件夹",
	"Download selected":  "下载所选",
	"Copy selected":      "复制所选",
	"Move selected":      "移动所选",
	"Share selected":     "分享所选",
	"Delete selected":    "删除所选",
	"Active shares":      "有效分享",
	"Sort files":         "排序",
	"Name":               "名称",
	"Size":               "大小",
	"Modified":           "修改时间",
	"Refresh files":      "刷新",
	"NAME":               "名称",
	"SIZE":               "大小",
	"MODIFIED":           "修改时间",
	"Select":             "选择",
	"Select all":         "全选",
	"Select %s":          "选择 %s",
	"Download":           "下载",
	"Open folder":        "打开所在文件夹",
	"Save as...":         "另存为...",
	"Preview":            "预览",
	"Share":              "分享",
	"Rename":             "重命名",
	"Copy":               "复制",
	"Move":               "移动",
	"Delete":             "删除",
	"Jan 2, 2006":        "2006-01-02",
	"No storage mounted": "尚未挂载存储",
	"Mount an R2 or S3 bucket to start storing files.": "先挂载一个 R2 或 S3 存储桶，即可开始存放文件。",
	"Add Mount":            "添加挂载",
	"This folder is empty": "这里还没有文件",
	"Add a folder or upload a file to get started.": "新建文件夹，或直接将文件拖进来。",
	"Confirm":        "确定",
	"Upload files":   "选择要上传的文件",
	"Upload folders": "选择要上传的文件夹",
	"Save file":      "保存文件",
	"Save to folder": "选择保存位置",

	// Transfers
	"Transfers":            "传输列表",
	"Transfer in progress": "传输中",
	"Clear completed":      "清空已完成",
	"Queued":               "排队中",
	"Complete":             "已完成",
	"Paused":               "已暂停",
	"Cancelled":            "已取消",
	"Error":                "失败",
	"Pause":                "暂停",
	"Resume":               "继续",
	"Retry":                "重试",
	"Cancel":               "取消",

	// Modals
	"Optional":   "选填",
	"Close":      "关闭",
	"Move Items": "移动到",
	"Copy Items": "复制到",
	"Select a destination folder for %d item(s).": "选择目标文件夹（共 %d 项）",
	"Select Account":                      "选择账号",
	"Choose a Cloudflare account to use.": "请选择一个 Cloudflare 账号。",
	"Deploy New Instance":                 "新建实例",
	"Deploy":                              "部署",
	"Update Instance":                     "更新实例",
	"Update “%s”":                         "更新 “%s”",
	"Update":                              "更新",
	"Upgrade":                             "升级",
	"Redeploy":                            "重新部署",
	"Version %s (up to date)":             "当前版本 %s（已是最新）",
	"Version %s -> %s":                    "版本 %s → %s",
	"TAG":                                 "名称标签",
	"USERNAME":                            "用户名",
	"PASSWORD":                            "密码",
	"Enter both username and password":    "请填写用户名和密码",
	"Tag is required":                     "请填写名称标签",
	"Connect R2 or S3 storage to this instance.": "为当前实例挂载 R2 或 S3 存储。",
	"CONNECTED STORAGE":                          "已挂载存储",
	"No mounts yet":                              "暂无挂载",
	"Unmount":                                    "卸载",
	"ADD MOUNT":                                  "添加挂载",
	"MOUNT PATH":                                 "挂载路径",
	"BUCKET NAME":                                "Bucket 名称",
	"ENDPOINT":                                   "Endpoint",
	"BUCKET":                                     "Bucket",
	"REGION":                                     "Region",
	"Mount path is required":                     "请填写挂载路径",
	"Enter endpoint and bucket":                  "请填写 Endpoint 和 Bucket",
	"Mount":                                      "挂载",
	"Custom domains and client certificates.": "管理自定义域名与 mTLS 客户端证书。",
	"ATTACH DOMAIN":              "绑定域名",
	"Attach":                     "绑定",
	"ATTACHED DOMAINS":           "已绑定域名",
	"No custom domains attached": "暂未绑定自定义域名",
	"Issue .pfx":                 "签发 .pfx",
	"Save certificate":           "保存证书",
	"PFX certificate":            "PFX 证书",
	"Detach":                     "解绑",
	"Expires %s":                 "%s 到期",
	"Revoke":                     "吊销",
	"The URL below can also be used directly as a WebDAV address.": "以下地址可直接作为 WebDAV 地址挂载。",
	"WORKER URL":         "Worker 地址",
	"CUSTOM DOMAIN":      "自定义域名",
	"UPDATE CREDENTIALS": "更新访问凭据",
	"Save":               "保存",
	"Active Shares":      "有效分享",
	"Read-only share links expire automatically.": "只读分享链接到期后会自动失效。",
	"Loading...":       "加载中...",
	"No active shares": "暂无有效分享",
	"Destroy Instance": "销毁实例",
	"This permanently removes the instance and its files.": "该实例及其中所有文件将被永久删除，无法恢复。",
	"Destroy “%s”?":     "输入 “%s” 以确认销毁：",
	"Destroy":           "确认销毁",
	"No files selected": "未选择文件",
	"%d items":          "共 %d 项",
	"Read-only link. Cannot be revoked before expiration; deleting a file removes it from the share.": "只读链接到期前无法撤回；若删除原文件，分享中也会同步失效。",
	"EXPIRES":                       "有效期",
	"Custom":                        "自定义",
	"SHARE LINK":                    "分享链接",
	"Copied":                        "已复制",
	"Copy link":                     "复制链接",
	"Enter a positive duration":     "请输入大于 0 的时长",
	"Maximum expiration is 30 days": "有效期最长为 30 天",
	"Create link":                   "生成链接",
}
