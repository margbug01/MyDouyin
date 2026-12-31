package app

// enTextDownloadFloat: the floating download dock (download_float.go).
var enTextDownloadFloat = map[string]string{
	"下载任务":         "Download tasks",
	"%d 个下载中":      "%d downloading",
	"取消下载":         "Cancel download",
	"%d%% · 剩余 %s": "%d%% · %s left",
}

func init() { enText = mergeEnText(enText, enTextDownloadFloat) }
