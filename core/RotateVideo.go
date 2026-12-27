// Package core 提供视频旋转功能。
//
// 本文件不引用 archive 包的任何符号,可以整份复制到其它项目直接使用。
// 视频查找依赖 github.com/zhangyiming748/finder;实际转码只要求系统安装 ffmpeg,
// 不依赖 mediainfo、ffprobe,也不需要预先读取视频总帧数。
package core

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/zhangyiming748/finder"
)

// 可用的旋转方向
const (
	ToRight = "ClockWise90"  // 顺时针旋转 90 度
	ToLeft  = "ClockWise270" // 逆时针旋转 90 度
)

// 硬件编码器名称,NVENC / QSV / AMF 三者取第一个可用的,都不可用时回退 libx264
const (
	encoderNVENC = "h264_nvenc"
	encoderQSV   = "h264_qsv"
	encoderAMF   = "h264_amf"
)

// opusStereoDownmix libopus 只支持有限的声道布局(如 5.1(side) 等非标布局会报 Invalid channel layout),
// 通过 pan 滤镜显式降级为立体声,表达式中不存在的声道自动按 0 处理,不影响原有的立体声/单声道输入
const opusStereoDownmix = "pan=stereo|c0=FL+0.5*FC+0.5*BL+0.5*SL|c1=FR+0.5*FC+0.5*BR+0.5*SR"

// rotateTempSuffix 是转码中间文件的固定后缀。扫描批量任务时必须跳过这些文件,
// 否则上次失败留下的中间成品会被当成新视频再次旋转。
const rotateTempSuffix = "_rotate.mp4"

// ffmpegEncoders 缓存 ffmpeg -encoders 的输出,避免每个编码器判断都重新启动一次进程
var (
	ffmpegEncodersOnce sync.Once
	ffmpegEncoders     string
)

// newFFmpegCommand 构造 ffmpeg 命令;HideWindow 保证在无控制台的 GUI 程序里
// 启动 ffmpeg 时不会弹出一个空的黑色终端窗口
func newFFmpegCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("ffmpeg", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

// RotateVideos 处理文件夹中的全部视频。
func RotateVideos(src string, direction string) {
	RotateVideosWithStop(src, direction, nil)
}

// RotateVideosWithStop 在开始处理下一个视频前检查 shouldStop。
// 终止请求不会中断正在执行的 ffmpeg,当前视频完成转换和文件替换后才会停止。
// 返回值表示是否因终止请求跳过了尚未处理的视频。
func RotateVideosWithStop(src string, direction string, shouldStop func() bool) bool {
	found := finder.FindAllVideos(src)
	videos := make([]string, 0, len(found))
	for _, video := range found {
		if strings.HasSuffix(strings.ToLower(video), rotateTempSuffix) {
			log.Printf("跳过未完成替换的临时文件:%s\n", video)
			continue
		}
		videos = append(videos, video)
	}
	log.Printf("共找到 %d 个视频\n", len(videos))
	stopped := false
	succeeded := 0
	failed := 0
	remaining := 0
	for i, video := range videos {
		if shouldStop != nil && shouldStop() {
			remaining = len(videos) - i
			log.Printf("收到终止请求,跳过剩余 %d 个视频\n", remaining)
			stopped = true
			break
		}
		log.Printf("开始旋转第 %d/%d 个视频:%s\n", i+1, len(videos), video)
		if rotateVideo(video, direction) {
			succeeded++
		} else {
			failed++
		}
	}
	if stopped {
		log.Printf("已停止:成功替换 %d 个,失败或跳过 %d 个,未开始 %d 个\n", succeeded, failed, remaining)
	} else {
		log.Printf("全部处理结束:成功替换 %d 个,失败或跳过 %d 个\n", succeeded, failed)
	}
	return stopped
}

// rotateVideo 把视频顺时针或逆时针旋转 90 度后替换原文件。
// direction 取 ToRight 或 ToLeft;视频优先使用可用的硬件编码器,全部不可用时回退 libx264。
func rotateVideo(src string, direction string) bool {
	var args []string
	switch direction {
	case ToRight:
		args = append(args, "-vf", "transpose=1")
	case ToLeft:
		args = append(args, "-vf", "transpose=2")
	default:
		log.Printf("请输入正确的旋转方向:%s\n", direction)
		return false
	}

	ext := filepath.Ext(src)
	base := strings.TrimSuffix(src, ext)
	tmpName := base + rotateTempSuffix
	outputName := base + ".mp4"
	if strings.EqualFold(ext, ".mp4") {
		// 保留源路径的实际大小写,替换完成后不能再把它当作其他格式的旧文件删除。
		outputName = src
	} else if _, err := os.Stat(outputName); err == nil {
		log.Printf("目标文件已存在,为避免覆盖而跳过:%s\n", outputName)
		return false
	} else if !os.IsNotExist(err) {
		log.Printf("检查目标文件失败:%s (%v)\n", outputName, err)
		return false
	}

	// -nostdin 防止 ffmpeg 等待键盘输入;-y 允许覆盖上次失败留下的临时文件。
	// 日志只保留警告和错误,不输出实时 frame= 进度,因此无需读取视频总帧数。
	args = append([]string{"-nostdin", "-y", "-hide_banner", "-loglevel", "warning", "-i", src}, args...)
	if hasEncoder(encoderNVENC) {
		// NVIDIA NVENC: 使用高质量预设,CRF模式保持画质
		args = append(args, "-c:v", "h264_nvenc")
		args = append(args, "-preset", "p5") // slow预设,质量与速度平衡
		args = append(args, "-rc", "vbr")    // 可变比特率
		args = append(args, "-cq", "18")     // 恒定质量等级,18为高质量
		args = append(args, "-b:v", "0")     // 不限制最大比特率
	} else if hasEncoder(encoderQSV) {
		// Intel QSV: 使用ICQ模式获得最佳质量
		args = append(args, "-c:v", "h264_qsv")
		args = append(args, "-global_quality", "18")   // ICQ质量等级,18为高质量
		args = append(args, "-look_ahead", "1")        // 启用前瞻分析
		args = append(args, "-look_ahead_depth", "40") // 前瞻深度
	} else if hasEncoder(encoderAMF) {
		// AMD AMF: 使用质量优先预设
		args = append(args, "-c:v", "h264_amf")
		args = append(args, "-quality", "quality") // 质量优先模式
		args = append(args, "-qp_i", "18")         // I帧量化参数
		args = append(args, "-qp_p", "20")         // P帧量化参数
		args = append(args, "-qp_b", "22")         // B帧量化参数
	} else {
		// CPU软件编码 libx264: 使用slow预设和CRF 18
		args = append(args, "-c:v", "libx264")
		args = append(args, "-preset", "slow")     // slow预设,质量与压缩率平衡
		args = append(args, "-crf", "18")          // CRF 18,视觉无损级别
		args = append(args, "-pix_fmt", "yuv420p") // 标准像素格式
	}
	args = append(args, "-tag:v", "avc1")
	args = append(args, "-c:a", "libopus")
	args = append(args, "-b:a", "160k")
	args = append(args, "-application", "audio")
	args = append(args, "-af", opusStereoDownmix)
	args = append(args, "-map_chapters", "-1")
	args = append(args, tmpName)
	cmd := newFFmpegCommand(args...)
	cmd.Stdout = safeLogWriter{}
	cmd.Stderr = safeLogWriter{}
	log.Printf("开始执行命令:%s\n", cmd.String())
	if err := cmd.Run(); err != nil {
		log.Printf("旋转失败:%s (%v)\n", src, err)
		return false
	}
	// 即使进程返回成功,也要确认临时文件存在且非空,失败时保留源文件。
	if err := checkOutputFileValid(tmpName); err != nil {
		log.Printf("旋转失败:%s (%v)\n", src, err)
		return false
	}
	// 转码完成后立刻替换当前文件,不等待整批任务结束。
	// Windows 的 os.Rename 使用替换语义,对同名 .mp4 可直接替换;
	// 其他格式则在改名成功后再删除旧容器文件。
	if err := os.Rename(tmpName, outputName); err != nil {
		log.Printf("恢复文件名失败:%s -> %s (%v)\n", tmpName, outputName, err)
		return false
	}
	if !strings.EqualFold(src, outputName) {
		if err := os.Remove(src); err != nil {
			log.Printf("新文件已恢复为 %s,但删除旧格式源文件失败:%s (%v)\n", outputName, src, err)
			return false
		}
	}
	if info, err := os.Stat(outputName); err != nil || info.Size() == 0 {
		log.Printf("文件替换后校验失败:%s (%v)\n", outputName, err)
		return false
	}
	log.Printf("本文件处理完成并已恢复文件名:%s\n", outputName)
	return true
}

// safeLogWriter 把 FFmpeg 输出写入日志,但始终向 os/exec 报告写入成功。
// 日志只是辅助信息;日志管道或 GUI writer 出错不能影响转码结果判定。
type safeLogWriter struct{}

func (safeLogWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(p), "\r\n"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			log.Print(line)
		}
	}
	return len(p), nil
}

// hasEncoder 判断当前 FFmpeg 构建是否包含指定编码器
func hasEncoder(name string) bool {
	ffmpegEncodersOnce.Do(func() {
		output, err := newFFmpegCommand("-encoders").CombinedOutput()
		if err != nil {
			log.Printf("读取 ffmpeg 编码器列表失败:%v\n", err)
			return
		}
		ffmpegEncoders = string(output)
	})
	return strings.Contains(ffmpegEncoders, name)
}

// checkOutputFileValid 检查输出文件是否存在且非空。
// 即使 FFmpeg 返回 0,缺失或 0 字节的输出也不能用于替换源文件。
func checkOutputFileValid(dst string) error {
	dstInfo, err := os.Stat(dst)
	if err != nil {
		return err
	}
	if dstInfo.Size() == 0 {
		return fmt.Errorf("输出文件为 0 字节:%s", dst)
	}
	return nil
}
