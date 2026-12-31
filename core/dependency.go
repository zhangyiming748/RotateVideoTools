package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
)

// 本程序依赖的外部命令行工具名
const (
	ToolFFmpeg    = "ffmpeg"    // 负责解码与编码视频
	ToolMediaInfo = "mediainfo" // 读取总帧数,只用于显示进度
)

// DepProblem 描述一个外部工具的检查结果
type DepProblem struct {
	Tool    string // 工具名,取值见 ToolFFmpeg / ToolMediaInfo
	NeedIt  bool   // true 表示缺了它程序无法工作,false 表示只是功能打折
	Problem string // 问题说明,含缺了之后的影响
}

// PrependExeDir 把本程序所在目录放到 PATH 最前面。
// 这样 ffmpeg.exe / mediainfo.exe 只要和本程序放在同一个文件夹里就能被找到,
// 用户不需要改系统环境变量;stand、FastMediaInfo 内部按名字查找的命令同样能命中。
func PrependExeDir() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// CheckDependencies 检查 ffmpeg 与 mediainfo 是否可用,返回全部问题;没有问题返回空切片。
func CheckDependencies() []DepProblem {
	var problems []DepProblem
	if p := checkFFmpeg(); p != nil {
		problems = append(problems, *p)
	}
	if p := checkMediaInfo(); p != nil {
		problems = append(problems, *p)
	}
	return problems
}

// checkFFmpeg 确认 ffmpeg 存在,并且带有本程序要用到的编码器
func checkFFmpeg() *DepProblem {
	if _, err := exec.LookPath(ToolFFmpeg); err != nil {
		return &DepProblem{Tool: ToolFFmpeg, NeedIt: true, Problem: "没有找到,视频无法旋转"}
	}
	if !hasEncoder("libopus") {
		return &DepProblem{Tool: ToolFFmpeg, NeedIt: true, Problem: "找到的版本不完整,缺少 libopus 音频编码器,视频无法旋转"}
	}
	if !hasAnyVideoEncoder() {
		return &DepProblem{Tool: ToolFFmpeg, NeedIt: true, Problem: "找到的版本不完整,里面没有任何可用的视频编码器,视频无法旋转"}
	}
	return nil
}

// checkMediaInfo 确认 mediainfo 存在;它只负责取总帧数,缺了不影响旋转本身
func checkMediaInfo() *DepProblem {
	if _, err := exec.LookPath(ToolMediaInfo); err != nil {
		return &DepProblem{Tool: ToolMediaInfo, NeedIt: false, Problem: "没有找到,进度条不会显示"}
	}
	return nil
}

// hasAnyVideoEncoder 判断 ffmpeg 至少带一种本程序会用的视频编码器
func hasAnyVideoEncoder() bool {
	names := []string{encoderNVENC, encoderQSV, encoderAMF, "libx264"}
	return slices.ContainsFunc(names, hasEncoder)
}
